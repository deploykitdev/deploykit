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
	state    PeerState
	since    time.Time
	endpoint netip.AddrPort

	tried   int
	triedAt time.Time
}

var _ NetworkRunner = (*NetworkKeeper)(nil)

func NewNetworkKeeper(tunnel Tunnel, store NetworkStore) *NetworkKeeper {
	return &NetworkKeeper{
		CheckInterval:    15 * time.Second,
		ConnectInterval:  2 * time.Second,
		TryEndpointFor:   10 * time.Second,
		ConnectTimeout:   time.Minute,
		HandshakeExpires: 3 * time.Minute,
		Logger:           slog.New(slog.DiscardHandler),
		tunnel:           tunnel,
		store:            store,
		changed:          make(chan struct{}, 1),
		peers:            map[NetworkKey]*keptPeer{},
		news:             make(chan struct{}),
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
		if _, err := record.Secret.Key(); err != nil {
			k.Logger.Error("saved network not used", "err", err)
		} else {
			k.record = *record
		}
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
	if k.ctx.Err() != nil || record.Spec == nil {
		return k.CheckInterval
	}
	key, keyErr := record.Secret.Key()
	addresses, addressesErr := k.tunnel.FindLocalAddresses(k.ctx)
	report := &NetworkReport{Key: key}
	for _, a := range addresses {
		report.Endpoints = append(report.Endpoints, netip.AddrPortFrom(a, NetworkPort))
	}
	slices.SortFunc(report.Endpoints, netip.AddrPort.Compare)
	wait = k.CheckInterval
	for _, p := range record.Spec.Peers {
		kept := k.peers[p.Key]
		report.Peers = append(report.Peers, PeerReport{ServerID: p.ServerID, State: kept.state, Since: kept.since, Endpoint: kept.endpoint})
		if kept.state == PeerConnecting {
			wait = k.ConnectInterval
		}
	}
	if err := errors.Join(err, keyErr, addressesErr); err != nil && k.ctx.Err() == nil {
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
	k.forgetPeersNotIn(record.Spec)
	if record.Spec == nil || len(record.Spec.Peers) == 0 {
		return k.tunnel.DeleteTunnel(k.ctx)
	}
	found, err := k.tunnel.FindTunnelPeers(k.ctx)
	if err != nil {
		k.lookAt(record.Spec.Peers, nil)
		return err
	}
	k.lookAt(record.Spec.Peers, found)
	config := &TunnelConfig{Secret: record.Secret, Address: record.Spec.Address}
	for _, p := range record.Spec.Peers {
		config.Peers = append(config.Peers, TunnelPeerConfig{Key: p.Key, Address: p.Address, TryAt: k.endpointToTry(p)})
	}
	return k.tunnel.SetTunnel(k.ctx, config)
}

func (k *NetworkKeeper) forgetPeersNotIn(spec *NetworkSpec) {
	for key := range k.peers {
		if spec == nil || !slices.ContainsFunc(spec.Peers, func(p NetworkPeer) bool { return p.Key == key }) {
			delete(k.peers, key)
		}
	}
}

func (k *NetworkKeeper) lookAt(peers []NetworkPeer, found []TunnelPeer) {
	now := time.Now().UTC()
	for _, p := range peers {
		kept := k.peers[p.Key]
		if kept == nil {
			kept = &keptPeer{state: PeerConnecting, since: now}
			k.peers[p.Key] = kept
		}
		state := kept.state
		i := slices.IndexFunc(found, func(x TunnelPeer) bool { return x.Key == p.Key })
		switch {
		case i >= 0 && now.Sub(found[i].LastHandshake) < k.HandshakeExpires:
			state, kept.endpoint = PeerConnected, found[i].Endpoint
		case kept.state == PeerConnected, now.Sub(kept.since) >= k.ConnectTimeout:
			state, kept.endpoint = PeerUnreachable, netip.AddrPort{}
		}
		if state != kept.state {
			kept.state, kept.since = state, now
		}
	}
}

func (k *NetworkKeeper) endpointToTry(p NetworkPeer) netip.AddrPort {
	kept := k.peers[p.Key]
	if kept.state == PeerConnected || len(p.Endpoints) == 0 {
		return netip.AddrPort{}
	}
	if kept.triedAt.IsZero() {
		kept.triedAt = time.Now()
	} else if time.Since(kept.triedAt) >= k.TryEndpointFor {
		kept.tried++
		kept.triedAt = time.Now()
	}
	return p.Endpoints[kept.tried%len(p.Endpoints)]
}
