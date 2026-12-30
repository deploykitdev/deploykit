package deploykit_test

import (
	"context"
	"crypto/rand"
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
		joined := f.latest().Peers[0].Since
		time.Sleep(time.Hour)
		f.mustHaveTried()
		f.mustBe("2 connected at " + privateB)
		if since := f.latest().Peers[0].Since; !since.Equal(joined) {
			t.Errorf("since=%s after an idle hour, want %s", since, joined)
		}
	})
}

func TestNetworkKeeper_UsesThePortItIsGiven(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1), Port: 52002, Peers: []deploykit.NetworkPeer{f.peer(2, publicB)}}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f.set(func() {
			if f.config.Port != 52002 {
				t.Errorf("the tunnel has port %d", f.config.Port)
			}
		})
		if r := f.latest(); r.Port != 52002 || !slices.Equal(r.Endpoints, endpointsAt("192.0.2.1:52002")) {
			t.Errorf("port=%d endpoints=%v", r.Port, r.Endpoints)
		}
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
		time.Sleep(f.keeper.SilentAfter - f.keeper.CheckInterval)
		f.mustBe("2 connected at " + publicB)
		time.Sleep(2 * f.keeper.CheckInterval)
		f.mustBe("2 unreachable")
		if since := f.latest().Peers[0].Since; !since.After(joined) {
			t.Errorf("since=%s, want later than %s", since, joined)
		}
		f.answer(publicB)
		time.Sleep(2 * f.keeper.CheckInterval)
		f.mustBe("2 connected at " + publicB)
	})
}

func TestNetworkKeeper_FollowsAPeerToItsNewAddress(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const movedB = "192.0.2.99:51830"
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB, privateB))
		time.Sleep(f.keeper.ConnectInterval)
		f.mustHaveTried(publicB)

		f.answer(movedB)
		f.apply(f.peer(2, movedB, privateB))
		time.Sleep(f.keeper.SilentAfter + f.keeper.CheckInterval + f.keeper.ConnectInterval)
		f.mustBe("2 connected at " + movedB)
		f.mustHaveTried(movedB)
	})
}

func TestNetworkKeeper_LeavesATunnelAloneWhenTheClockJumps(t *testing.T) {
	t.Parallel()
	for name, jump := range map[string]time.Duration{"Ahead": -24 * time.Hour, "Back": 24 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newNetworkFixture(t)
				f.answer(publicB)
				f.apply(f.peer(2, privateB, publicB))
				time.Sleep(f.keeper.TryEndpointFor + f.keeper.ConnectInterval)
				f.mustBe("2 connected at " + publicB)
				f.mustHaveTried(privateB, publicB)

				f.set(func() { f.clock = jump })
				time.Sleep(time.Hour)
				f.mustBe("2 connected at " + publicB)
				f.mustHaveTried()
			})
		})
	}
}

func TestNetworkKeeper_GoesByHandshakesWhenItCannotAsk(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.set(func() { f.cannotAsk = true })
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(time.Hour)
		f.mustBe("2 connected at " + publicB)
		f.mustHaveTried(publicB)

		f.answer()
		time.Sleep(f.keeper.HandshakeExpires + f.keeper.CheckInterval)
		f.mustBe("2 unreachable")
	})
}

func TestNetworkKeeper_NoticesAPeerThatHearsNothingButIsHeard(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		f.answer()
		f.set(func() { f.onlyHeard = true })
		time.Sleep(f.keeper.HandshakeExpires + f.keeper.CheckInterval)
		f.mustBe("2 unreachable")
	})
}

func TestNetworkKeeper_GivesARunningTunnelAMinuteToAnswerWhenTheAgentRestarts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(privateB)
		f.apply(f.peer(2, publicB, privateB))
		time.Sleep(f.keeper.TryEndpointFor + f.keeper.ConnectInterval)
		f.mustHaveTried(publicB, privateB)
		f.keeper.Close()
		f.answer()
		f.open()
		time.Sleep(f.keeper.SilentAfter - time.Second)
		f.mustHaveTried()
		time.Sleep(2 * time.Second)
		f.mustBe("2 unreachable")
		f.mustHaveTried(publicB)
	})
}

func TestNetworkKeeper_AFailedReadChangesNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(f.keeper.ConnectInterval)
		endpoints := f.latest().Endpoints

		f.set(func() { f.readErr = errors.New("cannot allocate memory") })
		time.Sleep(f.keeper.CheckInterval)
		f.mustBe("2 connected at " + publicB)
		if r := f.latest(); r.Problem != deploykit.NetworkNotSet || !slices.Equal(r.Endpoints, endpoints) {
			t.Errorf("problem=%q endpoints=%v, want %s and %v", r.Problem, r.Endpoints, deploykit.NetworkNotSet, endpoints)
		}
		f.mustHaveTried(publicB)
	})
}

func TestNetworkKeeper_AnAnsweringPeerStaysConnectedHoweverLongSomethingFails(t *testing.T) {
	t.Parallel()
	fails := errors.New("cannot allocate memory")
	for name, set := range map[string]func(f *networkFixture, err error){
		"Reading": func(f *networkFixture, err error) { f.readErr = err },
		"Setting": func(f *networkFixture, err error) { f.setErr = err },
	} {
		for _, long := range []time.Duration{45 * time.Second, 59 * time.Second, time.Hour} {
			t.Run(name+"/"+long.String(), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					f := newNetworkFixture(t)
					f.answer(publicB)
					f.apply(f.peer(2, publicB, privateB))
					time.Sleep(f.keeper.ConnectInterval)
					joined := f.latest().Peers[0].Since

					f.set(func() { set(f, fails) })
					time.Sleep(long)
					f.set(func() { set(f, nil) })
					time.Sleep(2 * f.keeper.CheckInterval)
					f.mustBe("2 connected at " + publicB)
					if since := f.latest().Peers[0].Since; !since.Equal(joined) {
						t.Errorf("since=%s, want %s", since, joined)
					}
					f.mustHaveTried(publicB)
				})
			})
		}
	}
}

func TestNetworkKeeper_RenewsAPeerThatStaysUnreachable(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newNetworkFixture(t)
		f.answer(publicB)
		f.apply(f.peer(2, publicB))
		time.Sleep(time.Hour)
		synctest.Wait()
		if f.renewed != 0 {
			t.Errorf("renewed %d times while it was connected", f.renewed)
		}
		f.answer()
		time.Sleep(time.Hour)
		synctest.Wait()
		if f.renewed < 50 || f.renewed > 60 {
			t.Errorf("renewed %d times in an hour, want about once a minute", f.renewed)
		}
	})
}

func TestNetworkKeeper_TwoServersThatOnlyLetAnswersInMeet(t *testing.T) {
	t.Parallel()
	const kernelTriesEvery, firewallRemembers = 5 * time.Second, 30 * time.Second
	wrong := []string{"192.0.2.10:1", "192.0.2.11:1", "192.0.2.12:1", "192.0.2.13:1", "192.0.2.14:1", "192.0.2.15:1", "192.0.2.16:1"}
	for apart := time.Duration(0); apart < 2*time.Minute; apart += 5 * time.Second {
		t.Run(apart.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				a, b := newNetworkFixture(t), newNetworkFixture(t)
				a.apply()
				b.apply()
				openedAt := map[*networkFixture]time.Time{}
				aKey, bKey := a.key(), b.key()
				send := func(from, to *networkFixture, toKey deploykit.NetworkKey) {
					var sent bool
					from.set(func() { sent = from.endpoints[toKey] == netip.MustParseAddrPort(publicB) })
					if !sent {
						return
					}
					openedAt[from] = time.Now()
					if letIn := time.Since(openedAt[to]) < firewallRemembers; letIn {
						a.answer(publicB)
						b.answer(publicB)
					}
				}
				pass := func(d time.Duration) {
					for range d / kernelTriesEvery {
						time.Sleep(kernelTriesEvery)
						synctest.Wait()
						send(a, b, bKey)
						send(b, a, aKey)
					}
				}
				endpoints := endpointsAt(append([]string{publicB}, wrong...)...)
				a.apply(deploykit.NetworkPeer{ServerID: deploykit.ServerID{2}, Address: serverAddress(2), Key: bKey, Endpoints: endpoints})
				pass(2*time.Minute + apart)
				b.apply(deploykit.NetworkPeer{ServerID: deploykit.ServerID{1}, Address: serverAddress(2), Key: aKey, Endpoints: endpoints})
				connected := func(f *networkFixture) bool { return f.latest().Peers[0].State == deploykit.PeerConnected }
				for waited := time.Duration(0); waited < 10*time.Minute && !(connected(a) && connected(b)); waited += 15 * time.Second {
					pass(15 * time.Second)
				}
				pass(3 * a.keeper.SilentAfter)
				a.mustBe("2 connected at " + publicB)
				b.mustBe("1 connected at " + publicB)
			})
		})
	}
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
		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: []deploykit.NetworkPeer{f.peer(2, publicB)}, Observer: &observer}); err != nil {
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

func TestNetworkKeeper_MakesAKeyOfItsOwnAndKeepsIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		newServer := func() *networkFixture {
			f := newNetworkFixture(t)
			f.keeper.Close()
			f.saved = nil
			f.open()
			f.apply()
			return f
		}
		a, b := newServer(), newServer()
		key := a.latest().Key
		if other := b.latest().Key; !key.Valid() || !other.Valid() || key == other {
			t.Fatalf("keys %q and %q, want one each", key, other)
		}
		a.apply(a.peer(2, publicB))
		if got := a.latest().Key; got != key {
			t.Errorf("key=%s once it has a peer, want %s", got, key)
		}
		a.reboot()
		if got := a.latest().Key; got != key {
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

		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: netip.MustParseAddr("192.168.1.1"), Port: deploykit.NetworkPort}); err == nil {
			t.Error("an address outside the range was accepted")
		}
		full := errors.New("no space left on device")
		f.set(func() { f.saveErr = full })
		if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1), Port: deploykit.NetworkPort}); !errors.Is(err, full) {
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
	answered   map[deploykit.NetworkKey]bool
	received   map[deploykit.NetworkKey]int64
	asked      map[netip.Addr]bool
	cannotAsk  bool
	onlyHeard  bool
	readErr    error
	clock      time.Duration
	renewed    int
}

const oldestHandshakeTheKernelAllows = 190 * time.Second

func newNetworkFixture(t *testing.T) *networkFixture {
	f := &networkFixture{t: t, keys: map[int]deploykit.NetworkKey{}}
	f.forgetTunnel()
	secret := make(deploykit.NetworkSecret, 32)
	rand.Read(secret)
	if err := f.SaveNetwork(&deploykit.NetworkRecord{Secret: secret}); err != nil {
		t.Fatal(err)
	}
	f.open()
	t.Cleanup(func() { f.keeper.Close() })
	return f
}

func (f *networkFixture) forgetTunnel() {
	f.config, f.endpoints, f.handshakes = nil, map[deploykit.NetworkKey]netip.AddrPort{}, map[deploykit.NetworkKey]time.Time{}
	f.answered, f.received, f.asked = map[deploykit.NetworkKey]bool{}, map[deploykit.NetworkKey]int64{}, map[netip.Addr]bool{}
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
		if p.Renew {
			f.renewed++
			delete(f.handshakes, p.Key)
			delete(f.received, p.Key)
		}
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
	if f.readErr != nil {
		return nil, f.readErr
	}
	if f.config == nil {
		return nil, nil
	}
	var peers []deploykit.TunnelPeer
	for _, p := range f.config.Peers {
		answers := slices.Contains(f.answering, f.endpoints[p.Key])
		if answers && (!f.answered[p.Key] || time.Since(f.handshakes[p.Key]) >= oldestHandshakeTheKernelAllows) {
			f.handshakes[p.Key] = time.Now()
			f.received[p.Key]++
		}
		f.answered[p.Key] = answers
		if answers && f.asked[p.Address] || f.onlyHeard {
			f.received[p.Key]++
		}
		found := deploykit.TunnelPeer{Key: p.Key, Endpoint: f.endpoints[p.Key], Received: f.received[p.Key]}
		if at := f.handshakes[p.Key]; !at.IsZero() {
			found.LastHandshake = at.Add(f.clock)
		}
		peers = append(peers, found)
	}
	clear(f.asked)
	return peers, nil
}

func (f *networkFixture) AskPeers(_ context.Context, _ netip.Addr, peers []netip.Addr) []netip.Addr {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cannotAsk {
		return nil
	}
	for _, a := range peers {
		f.asked[a] = true
	}
	return peers
}

func (f *networkFixture) FindLocalAddresses(context.Context) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return nil, f.readErr
	}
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
	if err := f.keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: peers}); err != nil {
		f.t.Fatal(err)
	}
	synctest.Wait()
}

func (f *networkFixture) peer(n int, endpoints ...string) deploykit.NetworkPeer {
	for f.keys[n] == "" {
		if key := newNetworkKey(f.t); key > f.key() {
			f.keys[n] = key
		}
	}
	return deploykit.NetworkPeer{ServerID: deploykit.ServerID{byte(n)}, Address: serverAddress(n), Key: f.keys[n], Endpoints: endpointsAt(endpoints...)}
}

func (f *networkFixture) key() deploykit.NetworkKey {
	f.t.Helper()
	record, err := f.LoadNetwork()
	if err != nil {
		f.t.Fatal(err)
	}
	key, err := record.Secret.Key()
	if err != nil {
		f.t.Fatal(err)
	}
	return key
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
