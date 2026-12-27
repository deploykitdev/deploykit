package deploykit

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"time"
)

type NetworkKeeper struct {
	CheckInterval    time.Duration
	ConnectInterval  time.Duration
	TryEndpointFor   time.Duration
	ConnectTimeout   time.Duration
	HandshakeExpires time.Duration
	AskAfter         time.Duration
	SilentAfter      time.Duration

	Logger *slog.Logger

	tunnel Tunnel
	store  NetworkStore

	ctx     context.Context
	cancel  context.CancelFunc
	task    sync.WaitGroup
	changed chan struct{}

	peers map[NetworkKey]*keptPeer

	mu     sync.Mutex
	record NetworkRecord
	report *NetworkReport
	news   chan struct{}
}

type keptPeer struct {
	state          PeerState
	monotonicSince time.Time
	endpoint       netip.AddrPort

	handshake   time.Time
	handshakeAt time.Time
	received    int64
	heardAt     time.Time

	tried     int
	triedAt   time.Time
	renewedAt time.Time
}

func (p *keptPeer) lookAt(found TunnelPeer, now time.Time) {
	if found.LastHandshake.IsZero() {
		p.handshakeAt = time.Time{}
	} else if !found.LastHandshake.Equal(p.handshake) {
		p.handshakeAt, p.heardAt = now, now
	}
	if found.Received > p.received {
		p.heardAt = now
	}
	p.handshake, p.received = found.LastHandshake, found.Received
}

var _ NetworkRunner = (*NetworkKeeper)(nil)

func NewNetworkKeeper(tunnel Tunnel, store NetworkStore) *NetworkKeeper {
	return &NetworkKeeper{
		CheckInterval:   15 * time.Second,
		ConnectInterval: 2 * time.Second,
		TryEndpointFor:  10 * time.Second,
		ConnectTimeout:  time.Minute,
		// The kernel can let an idle tunnel's handshake get 190 seconds old: it renews it with the first packet after
		// REJECT_AFTER_TIME - KEEPALIVE_TIMEOUT - REKEY_TIMEOUT (165), and they come 25 apart (drivers/net/wireguard/receive.c).
		HandshakeExpires: 4 * time.Minute,
		// A packet with data is answered within KEEPALIVE_TIMEOUT (10 seconds), and without an answer the kernel
		// starts a new handshake after 15 and again every 5 (wg_timers_data_received in drivers/net/wireguard/timers.c).
		AskAfter:    10 * time.Second,
		SilentAfter: time.Minute,
		Logger:      slog.New(slog.DiscardHandler),
		tunnel:      tunnel,
		store:       store,
		changed:     make(chan struct{}, 1),
		peers:       map[NetworkKey]*keptPeer{},
		news:        make(chan struct{}),
	}
}

func (k *NetworkKeeper) Open() error {
	if k.cancel != nil {
		return errors.New("network keeper: already opened")
	}
	record, err := k.store.LoadNetwork()
	if err != nil {
		k.Logger.Error("saved network not read", "err", err)
	}
	if record != nil {
		k.record = *record
	}
	k.ctx, k.cancel = context.WithCancel(context.Background())
	k.task.Go(k.run)
	return nil
}

func (k *NetworkKeeper) Close() error {
	if k.cancel == nil {
		return nil
	}
	k.cancel()
	k.task.Wait()
	return nil
}

func (k *NetworkKeeper) ApplyNetwork(spec *NetworkSpec) error {
	if err := spec.Validate(); err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if reflect.DeepEqual(k.record.Spec, spec) {
		return nil
	}
	next := NetworkRecord{Secret: k.record.Secret, Spec: spec}
	if next.Secret == nil {
		next.Secret = newNetworkSecret()
	}
	if err := k.store.SaveNetwork(&next); err != nil {
		return fmt.Errorf("save the network: %w", err)
	}
	k.record = next
	select {
	case k.changed <- struct{}{}:
	default:
	}
	return nil
}

func newNetworkSecret() NetworkSecret {
	secret := make(NetworkSecret, networkKeyLen)
	rand.Read(secret)
	return secret
}

func (k *NetworkKeeper) WatchNetwork(ctx context.Context, report func(*NetworkReport) error) error {
	for {
		k.mu.Lock()
		latest, news := k.report, k.news
		k.mu.Unlock()
		if latest != nil {
			if err := report(latest); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-news:
		}
	}
}

func (k *NetworkKeeper) run() {
	for k.ctx.Err() == nil {
		k.mu.Lock()
		record := k.record
		k.mu.Unlock()
		wait := k.keep(&record)
		select {
		case <-k.ctx.Done():
		case <-k.changed:
		case <-time.After(wait):
		}
	}
}

func (k *NetworkKeeper) keep(record *NetworkRecord) (wait time.Duration) {
	err := k.keepTunnel(record)
	if record.Spec == nil {
		return k.CheckInterval
	}
	key, keyErr := record.Secret.Key()
	addresses, addressesErr := k.tunnel.FindLocalAddresses(k.ctx)
	report := &NetworkReport{Key: key, Port: record.Spec.Port}
	for _, a := range addresses {
		report.Endpoints = append(report.Endpoints, netip.AddrPortFrom(a, record.Spec.Port))
	}
	slices.SortFunc(report.Endpoints, netip.AddrPort.Compare)
	if addressesErr != nil && k.report != nil {
		report.Endpoints = k.report.Endpoints
	}
	wait = k.CheckInterval
	for _, p := range record.Spec.Peers {
		kept := k.peers[p.Key]
		report.Peers = append(report.Peers, PeerReport{ServerID: p.ServerID, State: kept.state, Since: kept.monotonicSince.UTC(), Endpoint: kept.endpoint})
		wait = min(wait, k.nextLookAt(kept, k.dwell(key, p.Key)))
	}
	if err := errors.Join(err, keyErr, addressesErr); err != nil {
		report.Problem, report.Output = NetworkNotSet, err.Error()
		var known *NetworkError
		if errors.As(err, &known) {
			report.Problem, report.Output = known.Problem, known.Err.Error()
		}
		wait = k.CheckInterval
	}
	k.publish(report)
	return wait
}

func (k *NetworkKeeper) publish(report *NetworkReport) {
	k.mu.Lock()
	defer k.mu.Unlock()
	last := k.report
	if reflect.DeepEqual(last, report) || k.ctx.Err() != nil {
		return
	}
	if report.Problem != "" && (last == nil || last.Problem != report.Problem) {
		k.Logger.Warn("private network not kept", "problem", report.Problem, "err", report.Output)
	}
	k.report = report
	close(k.news)
	k.news = make(chan struct{})
}

func (k *NetworkKeeper) keepTunnel(record *NetworkRecord) error {
	if record.Spec == nil || len(record.Spec.Peers) == 0 {
		clear(k.peers)
		return k.tunnel.DeleteTunnel(k.ctx)
	}
	k.keepPeers(record.Spec.Peers)
	defer k.askTheSilent(record.Spec)
	found, err := k.tunnel.FindTunnelPeers(k.ctx)
	if err != nil {
		return err
	}
	key, err := record.Secret.Key()
	if err != nil {
		return err
	}
	k.lookAt(record.Spec.Peers, found)
	config := &TunnelConfig{Secret: record.Secret, Address: record.Spec.Address, Port: record.Spec.Port, Observer: record.Spec.Observer}
	for _, p := range record.Spec.Peers {
		config.Peers = append(config.Peers, TunnelPeerConfig{
			Key:     p.Key,
			Address: p.Address,
			TryAt:   k.endpointToTry(p, k.dwell(key, p.Key)),
			Renew:   k.isToRenew(p),
		})
	}
	return k.tunnel.SetTunnel(k.ctx, config)
}

func (k *NetworkKeeper) keepPeers(peers []NetworkPeer) {
	before := k.peers
	k.peers = map[NetworkKey]*keptPeer{}
	for _, p := range peers {
		kept := before[p.Key]
		if kept == nil {
			kept = &keptPeer{state: PeerConnecting, monotonicSince: time.Now()}
		}
		k.peers[p.Key] = kept
	}
}

func (k *NetworkKeeper) lookAt(peers []NetworkPeer, found []TunnelPeer) {
	now := time.Now()
	inKernel := map[NetworkKey]TunnelPeer{}
	for _, p := range found {
		inKernel[p.Key] = p
	}
	for _, p := range peers {
		kept := k.peers[p.Key]
		kept.lookAt(inKernel[p.Key], now)
		answers := !kept.handshakeAt.IsZero() && now.Sub(kept.handshakeAt) < k.HandshakeExpires && now.Sub(kept.heardAt) < k.SilentAfter
		state := kept.state
		switch {
		case answers:
			state, kept.endpoint = PeerConnected, inKernel[p.Key].Endpoint
		case kept.state == PeerConnected, now.Sub(kept.monotonicSince) >= k.ConnectTimeout:
			state, kept.endpoint = PeerUnreachable, netip.AddrPort{}
		}
		if state == kept.state {
			continue
		}
		if kept.state == PeerConnected {
			kept.tried, kept.triedAt, kept.renewedAt = 0, time.Time{}, now
		}
		kept.state, kept.monotonicSince = state, now
	}
}

func (k *NetworkKeeper) endpointToTry(p NetworkPeer, dwell time.Duration) netip.AddrPort {
	kept := k.peers[p.Key]
	if kept.state == PeerConnected || len(p.Endpoints) == 0 {
		return netip.AddrPort{}
	}
	if kept.triedAt.IsZero() {
		kept.triedAt = time.Now()
	} else if time.Since(kept.triedAt) >= dwell {
		kept.tried++
		kept.triedAt = time.Now()
	}
	return p.Endpoints[kept.tried%len(p.Endpoints)]
}

func (k *NetworkKeeper) dwell(own, peer NetworkKey) time.Duration {
	soTwoServersNeverTakeTurnsInStep := own > peer
	if soTwoServersNeverTakeTurnsInStep {
		return k.TryEndpointFor * 3 / 2
	}
	return k.TryEndpointFor
}

func (k *NetworkKeeper) nextLookAt(kept *keptPeer, dwell time.Duration) time.Duration {
	if kept.state == PeerConnected {
		return k.CheckInterval
	}
	if time.Since(kept.monotonicSince) < k.ConnectTimeout {
		return k.ConnectInterval
	}
	return max(k.ConnectInterval, dwell-time.Since(kept.triedAt))
}

// The kernel refuses a handshake whose time isn't later than the last one's, so a server whose clock was once ahead is
// refused until that time comes, unless the peer is made anew (wg_noise_handshake_consume_initiation in drivers/net/wireguard/noise.c).
func (k *NetworkKeeper) isToRenew(p NetworkPeer) bool {
	kept := k.peers[p.Key]
	if kept.state != PeerUnreachable || time.Since(kept.renewedAt) < k.ConnectTimeout {
		return false
	}
	kept.renewedAt = time.Now()
	return true
}

func (k *NetworkKeeper) askTheSilent(spec *NetworkSpec) {
	var silent []netip.Addr
	for _, p := range spec.Peers {
		if kept := k.peers[p.Key]; kept.state == PeerConnected && time.Since(kept.heardAt) >= k.AskAfter {
			silent = append(silent, p.Address)
		}
	}
	if len(silent) == 0 {
		return
	}
	asked := k.tunnel.AskPeers(k.ctx, spec.Address, silent)
	for _, p := range spec.Peers {
		couldNotBeAsked := slices.Contains(silent, p.Address) && !slices.Contains(asked, p.Address)
		if couldNotBeAsked {
			k.peers[p.Key].heardAt = time.Now()
		}
	}
}
