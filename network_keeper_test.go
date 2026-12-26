package deploykit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

const (
	publicB   = "192.0.2.2:51830"
	observedB = "198.51.100.7:40001"
	privateB  = "10.0.0.2:51830"
)

func TestNetworkKeeper_JoinsAPeer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		f.mustBe("2 connected at " + publicB)
		if got, want := f.latest().Endpoints, []netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:51830")}; !slices.Equal(got, want) {
			t.Errorf("endpoints=%v, want %v", got, want)
		}
	})
}

func TestNetworkKeeper_TriesEachEndpointUntilOneAnswers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(privateB)
		f.apply(f.peer(2, publicB, observedB, privateB))
		f.mustBe("2 connecting")
		f.mustHaveTried(publicB)
		time.Sleep(f.keeper.TryEndpointFor)
		f.mustHaveTried(observedB)
		time.Sleep(f.keeper.TryEndpointFor + f.keeper.ConnectInterval)
		f.mustHaveTried(privateB)
		f.mustBe("2 connected at " + privateB)
		time.Sleep(time.Hour)
		f.mustHaveTried()
		f.mustBe("2 connected at " + privateB)
	})
}

func TestNetworkKeeper_GoesRoundWhileNothingAnswers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.apply(f.peer(2, publicB, observedB))
		time.Sleep(f.keeper.ConnectTimeout - time.Second)
		f.mustBe("2 connecting")
		time.Sleep(f.keeper.ConnectInterval)
		f.mustBe("2 unreachable")
		f.mustHaveTried(publicB, observedB, publicB, observedB, publicB, observedB, publicB)

		f.answer(publicB)
		time.Sleep(3 * f.keeper.CheckInterval)
		f.mustBe("2 connected at " + publicB)
	})
}

func TestNetworkKeeper_SaysWhenAPeerIsGoneAndBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		joined := f.latest().Peers[0].Since

		f.answer()
		time.Sleep(f.keeper.HandshakeExpires + f.keeper.CheckInterval)
		f.mustBe("2 unreachable")
		if since := f.latest().Peers[0].Since; !since.After(joined) {
			t.Errorf("since=%s, want later than %s", since, joined)
		}
		f.answer(publicB)
		time.Sleep(2 * f.keeper.CheckInterval)
		f.mustBe("2 connected at " + publicB)
	})
}

func TestNetworkKeeper_AloneItReportsItsKeyWithoutATunnel(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.apply()
		f.mustBe("")
		if key := f.latest().Key; !key.Valid() {
			t.Errorf("key=%q", key)
		}
		f.mustHaveNoTunnel()

		f.apply(f.peer(2, publicB))
		f.mustBe("2 connecting")
		f.apply()
		f.mustBe("")
		f.mustHaveNoTunnel()
	})
}

func TestNetworkKeeper_ShowsItselfToTheObserverAlsoAfterAReboot(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		observer := deploykit.NetworkObserver{Key: newNetworkKey(t), Address: "deploykit.example.com:51831"}
		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1), Peers: []deploykit.NetworkPeer{f.peer(2, publicB)}, Observer: &observer}); err != nil {
			t.Fatal(err)
		}
		mustShowItself := func() {
			t.Helper()
			f.mustBe("2 connecting")
			f.set(func() {
				if f.config == nil || f.config.Observer == nil || *f.config.Observer != observer {
					t.Errorf("tunnel=%+v, want it to have the observer", f.config)
				}
			})
		}
		mustShowItself()
		f.reboot()
		mustShowItself()
	})
}

func TestNetworkKeeper_AnIdleTunnelStaysConnected(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const oldestHandshakeTheKernelAllows = 190 * time.Second
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		f.mustBe("2 connected at " + publicB)
		f.answer()
		time.Sleep(oldestHandshakeTheKernelAllows + f.keeper.CheckInterval)
		f.mustBe("2 connected at " + publicB)
	})
}

func TestNetworkKeeper_NoticesAPeerIsGoneWhenTheClockWasSetBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		f.mustBe("2 connected at " + publicB)
		f.answer()
		f.set(func() {
			for key, at := range f.handshakes {
				f.handshakes[key] = at.Add(24 * time.Hour)
			}
		})
		time.Sleep(f.keeper.CheckInterval)
		f.mustBe("2 unreachable")
	})
}

func TestNetworkKeeper_UntilToldItOnlyDeletesTheTunnelOfTheServerItWasBefore(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.set(func() { f.config = &deploykit.TunnelConfig{} })
		time.Sleep(time.Hour)
		if r := f.latest(); r != nil {
			t.Errorf("reported %+v", r)
		}
		f.mustHaveNoTunnel()
	})
}

func TestNetworkKeeper_GoesOnFromWhatItSaved(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		key := f.latest().Key

		f.reboot()
		time.Sleep(f.keeper.ConnectInterval)
		f.mustBe("2 connected at " + publicB)
		if got := f.latest().Key; got != key {
			t.Errorf("key=%s after a reboot, want %s", got, key)
		}
	})
}

func TestNetworkKeeper_LeavesARunningTunnelAloneWhenTheAgentRestarts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(privateB)
		f.apply(f.peer(2, publicB, privateB))
		time.Sleep(f.keeper.TryEndpointFor + f.keeper.ConnectInterval)
		f.mustBe("2 connected at " + privateB)
		f.mustHaveTried(publicB, privateB)

		f.keeper.Close()
		f.open()
		f.mustBe("2 connected at " + privateB)
		f.mustHaveTried()
	})
}

func TestNetworkKeeper_SetsTheTunnelAgainAndAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		f.set(func() { f.config = nil })
		time.Sleep(f.keeper.CheckInterval)
		synctest.Wait()
		f.set(func() {
			if f.config == nil {
				t.Error("a tunnel deleted by hand wasn't made again")
			}
		})
	})
}

func TestNetworkKeeper_Problems(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		err  error
		want deploykit.NetworkProblem

		wantOutput string
	}{
		{"Known", fmt.Errorf("set: %w", &deploykit.NetworkError{Problem: deploykit.NetworkPortTaken, Err: errors.New("address already in use")}), deploykit.NetworkPortTaken, "address already in use"},
		{"Unknown", errors.New("operation not permitted"), deploykit.NetworkNotSet, "operation not permitted"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newNetworkFixture(t)
				f.answer(publicB)
				f.set(func() { f.setErr = tt.err })
				f.apply(f.peer(2, publicB))
				synctest.Wait()
				if r := f.latest(); r.Problem != tt.want || r.Output != tt.wantOutput || !r.Key.Valid() {
					t.Fatalf("report=%+v, want %s with its key", r, tt.want)
				}
				f.set(func() { f.setErr = nil })
				time.Sleep(2*f.keeper.CheckInterval + f.keeper.ConnectInterval)
				if r := f.latest(); r.Problem != "" || r.Output != "" {
					t.Fatalf("report=%+v, want it to be over", r)
				}
				f.mustBe("2 connected at " + publicB)
			})
		})
	}
}

func TestNetworkKeeper_KeepsTheLastNetworkWhenANewOneIsRefused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)

		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: netip.MustParseAddr("192.168.1.1")}); err == nil {
			t.Error("an address outside the range was accepted")
		}
		full := errors.New("no space left on device")
		f.set(func() { f.saveErr = full })
		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1)}); !errors.Is(err, full) {
			t.Errorf("err=%v, want %v", err, full)
		}
		time.Sleep(time.Minute)
		f.mustBe("2 connected at " + publicB)
	})
}

func TestNetworkKeeper_ReportsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(time.Minute)
		var reports int
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go f.keeper.WatchNetwork(ctx, func(*deploykit.NetworkReport) error { reports++; return nil })
		time.Sleep(time.Hour)
		synctest.Wait()
		if reports != 1 {
			t.Errorf("reported %d times, want once", reports)
		}
	})
}

type networkFixture struct {
	t      *testing.T
	keeper *deploykit.NetworkKeeper
	keys   map[int]deploykit.NetworkKey

	mu         sync.Mutex
	answering  []netip.AddrPort
	config     *deploykit.TunnelConfig
	endpoints  map[deploykit.NetworkKey]netip.AddrPort
	handshakes map[deploykit.NetworkKey]time.Time
	tried      []string
	setErr     error
	saved      []byte
	saveErr    error
}

func newNetworkFixture(t *testing.T) *networkFixture {
	f := &networkFixture{t: t, keys: map[int]deploykit.NetworkKey{}}
	f.forgetTunnel()
	f.open()
	t.Cleanup(func() { f.keeper.Close() })
	return f
}

func (f *networkFixture) forgetTunnel() {
	f.config, f.endpoints, f.handshakes = nil, map[deploykit.NetworkKey]netip.AddrPort{}, map[deploykit.NetworkKey]time.Time{}
}

func (f *networkFixture) open() {
	f.t.Helper()
	f.keeper = deploykit.NewNetworkKeeper(f, f)
	if err := f.keeper.Open(); err != nil {
		f.t.Fatal(err)
	}
}

func (f *networkFixture) reboot() {
	f.t.Helper()
	f.keeper.Close()
	f.forgetTunnel()
	f.open()
}

func (f *networkFixture) SetTunnel(_ context.Context, want *deploykit.TunnelConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return f.setErr
	}
	f.config = want
	for _, p := range want.Peers {
		if p.TryAt.IsValid() && f.endpoints[p.Key] != p.TryAt {
			f.endpoints[p.Key] = p.TryAt
			f.tried = append(f.tried, p.TryAt.String())
		}
	}
	return nil
}

func (f *networkFixture) DeleteTunnel(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgetTunnel()
	return nil
}

func (f *networkFixture) FindTunnelPeers(context.Context) ([]deploykit.TunnelPeer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.config == nil {
		return nil, nil
	}
	var peers []deploykit.TunnelPeer
	for _, p := range f.config.Peers {
		if slices.Contains(f.answering, f.endpoints[p.Key]) {
			f.handshakes[p.Key] = time.Now()
		}
		peers = append(peers, deploykit.TunnelPeer{Key: p.Key, Endpoint: f.endpoints[p.Key], LastHandshake: f.handshakes[p.Key]})
	}
	return peers, nil
}

func (f *networkFixture) FindLocalAddresses(context.Context) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
}

func (f *networkFixture) LoadNetwork() (*deploykit.NetworkRecord, error) {
	if f.saved == nil {
		return nil, nil
	}
	var record deploykit.NetworkRecord
	return &record, json.Unmarshal(f.saved, &record)
}

func (f *networkFixture) SaveNetwork(record *deploykit.NetworkRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	b, err := json.Marshal(record)
	f.saved = b
	return err
}

func (f *networkFixture) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *networkFixture) answer(endpoints ...string) {
	f.set(func() { f.answering = endpointsAt(endpoints...) })
}

func (f *networkFixture) apply(peers ...deploykit.NetworkPeer) {
	f.t.Helper()
	if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1), Peers: peers}); err != nil {
		f.t.Fatal(err)
	}
	synctest.Wait()
}

func (f *networkFixture) peer(n int, endpoints ...string) deploykit.NetworkPeer {
	if f.keys[n] == "" {
		f.keys[n] = newNetworkKey(f.t)
	}
	return deploykit.NetworkPeer{ServerID: deploykit.ServerID{byte(n)}, Address: serverAddress(n), Key: f.keys[n], Endpoints: endpointsAt(endpoints...)}
}

func (f *networkFixture) latest() (latest *deploykit.NetworkReport) {
	synctest.Wait()
	ctx, cancel := context.WithCancel(f.t.Context())
	cancel()
	f.keeper.WatchNetwork(ctx, func(r *deploykit.NetworkReport) error {
		latest = r
		return nil
	})
	return latest
}

func (f *networkFixture) mustBe(want string) {
	f.t.Helper()
	report := f.latest()
	if report == nil {
		f.t.Fatalf("nothing reported, want %q", want)
	}
	var got []string
	for _, p := range report.Peers {
		s := fmt.Sprintf("%d %s", p.ServerID[0], p.State)
		if p.Endpoint.IsValid() {
			s += " at " + p.Endpoint.String()
		}
		got = append(got, s)
	}
	if s := strings.Join(got, ", "); s != want {
		f.t.Fatalf("peers: %q, want %q (problem %s %s)", s, want, report.Problem, report.Output)
	}
}

func (f *networkFixture) mustHaveTried(want ...string) {
	f.t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.tried, want) {
		f.t.Fatalf("tried %q, want %q", f.tried, want)
	}
	f.tried = nil
}

func (f *networkFixture) mustHaveNoTunnel() {
	f.t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.config != nil {
		f.t.Fatalf("there is a tunnel: %+v", f.config)
	}
}
