package deploykit_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/mock"
)

func TestServerSender_Sends(t *testing.T) {
	t.Parallel()

	t.Run("OnConnectOnChangeAndOnceInAWhile", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.want("shop:1")
			f.connect()
			f.mustSend("shop:1")

			f.want("shop:2")
			f.sender.Wake(f.server)
			f.mustSend("shop:2")

			f.want("shop:3")
			f.sender.Wake(newServerID())
			f.mustSend()
			time.Sleep(f.sender.ResendInterval)
			f.mustSend("shop:3")
		})
	})

	t.Run("OnlyItsBaselineToAServerWithoutApps", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.connect()
			f.mustSend("no apps, docker on")
			f.mustBeWatched(0)
			f.want("shop:1")
			f.sender.Wake(f.server)
			f.mustSend("shop:1")
			f.mustBeWatched(1)
		})
	})

	t.Run("WhatChangedWhileSending", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.applying = func() {
				f.want("shop:2")
				f.sender.Wake(f.server)
			}
			f.want("shop:1")
			f.connect()
			f.mustSend("shop:1", "shop:2")
		})
	})

	t.Run("AgainAfterAFailureWithLongerAndLongerWaits", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.applyErr = errors.New("no space left on device")
			f.want("shop:1")
			f.connect()
			f.mustSend("shop:1")
			for _, wait := range []time.Duration{5, 10, 20, 40, 80, 160, 300, 300} {
				time.Sleep(wait*time.Second - time.Millisecond)
				f.mustSend()
				time.Sleep(time.Millisecond)
				f.mustSend("shop:1")
			}

			f.sender.Wake(f.server)
			f.mustSend("shop:1")
			time.Sleep(5 * time.Second)
			f.mustSend("shop:1")
		})
	})

	t.Run("OnceStorageAnswersAgain", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.want("shop:1")
			f.findErr = errors.New("disk on fire")
			f.connect()
			f.mustSend()
			f.set(func() { f.findErr = nil })
			time.Sleep(5 * time.Second)
			f.mustSend("shop:1")
		})
	})

	t.Run("WhatIsLeftWhenAnAppCannotBeRead", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.want("shop:1")
			f.findErr = errors.New("app app_1: sealed under a key that is gone")
			f.findsRest = true
			f.connect()
			f.mustSend("shop:1")
			if f.sender.Problem(f.server) == nil {
				t.Error("nobody is told about the app that is missing")
			}
			time.Sleep(5 * time.Second)
			f.mustSend("shop:1")
		})
	})

	t.Run("NothingOnceDisconnected", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.want("shop:1")
			disconnect := f.connect()
			f.mustSend("shop:1")
			disconnect()
			f.sender.Wake(f.server)
			time.Sleep(time.Hour)
			f.mustSend()
			f.connect()
			f.mustSend("shop:1")
		})
	})

	t.Run("OneSessionAtATime", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			old := make(chan struct{})
			f.applying = func() { <-old }
			f.want("shop:1")
			endOld := f.connect()
			synctest.Wait()
			f.connect()
			f.want("shop:2")
			f.mustSend()

			go endOld()
			f.mustSend()
			close(old)
			f.mustSend("shop:1", "shop:2")
		})
	})
}

func TestServerSender_Records(t *testing.T) {
	t.Parallel()

	t.Run("WhatTheServerReports", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.want("shop:1")
			f.connect()
			f.report(deploykit.AppPulling)
			f.report(deploykit.AppRunning)
			f.mustRecord(deploykit.AppPulling, deploykit.AppRunning)
		})
	})

	t.Run("GoesOnAfterAnAppNobodyKnows", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.recordErr = deploykit.Errorf(deploykit.ENOTFOUND, "App not found.")
			f.want("shop:1")
			f.connect()
			f.report(deploykit.AppRemoved)
			f.set(func() { f.recordErr = nil })
			f.report(deploykit.AppRunning)
			f.mustRecord(deploykit.AppRunning)
			f.mustBeWatched(1)
		})
	})

	t.Run("AgainWhenItCouldNotBeStored", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newSenderFixture(t)
			f.recordErr = errors.New("disk on fire")
			f.want("shop:1")
			f.connect()
			f.report(deploykit.AppRunning)
			f.mustRecord()
			f.set(func() { f.recordErr = nil })
			time.Sleep(5 * time.Second)
			f.mustRecord(deploykit.AppRunning)
		})
	})
}

func TestServerSender_RecordsTheBaseline(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		since := time.Now().UTC()
		f.recordBaselineErr = errors.New("disk on fire")
		f.latestBaseline = []*deploykit.BaselineReport{
			{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineFailed, Since: since, Problem: "gremlins", Output: "a\nb"},
			{Item: deploykit.BaselineTimeSync, Want: deploykit.BaselineOn, State: deploykit.BaselineOK, Since: since},
			{Item: "firewall", Want: deploykit.BaselineOn, State: deploykit.BaselineOK},
			{Item: deploykit.BaselineSecurityUpdates, Want: deploykit.BaselineOn, State: "exploded"},
			{Item: deploykit.BaselineSecurityUpdates, Want: "maybe", State: deploykit.BaselineOK},
			nil,
		}
		f.connect()
		synctest.Wait()
		f.set(func() { f.recordBaselineErr = nil })
		time.Sleep(f.sender.RetryDelay)
		synctest.Wait()
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.baseline) != 2 {
			t.Fatalf("recorded %+v, want only what deploykit understands, once storage answers again", f.baseline)
		}
		if f.baseline[0].Item != deploykit.BaselineDocker || f.baseline[1].Item != deploykit.BaselineTimeSync {
			t.Errorf("recorded %+v", f.baseline)
		}
	})
}

func TestServerSender_RecordsTheNetwork(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		f.recordNetworkErr = errors.New("disk on fire")
		f.latestNetwork = &deploykit.NetworkReport{Key: newNetworkKey(t)}
		f.connect()
		synctest.Wait()
		f.set(func() { f.recordNetworkErr = nil })
		time.Sleep(f.sender.RetryDelay)
		synctest.Wait()
		f.set(func() {
			if f.network != f.latestNetwork {
				t.Errorf("recorded %+v once storage answered again, want %+v", f.network, f.latestNetwork)
			}
		})
	})
}

func TestServerSender_CutsWhatAServerSaysWentWrongWithItsNetwork(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		f.latestNetwork = &deploykit.NetworkReport{Key: newNetworkKey(t), Problem: deploykit.NetworkNotSet, Output: strings.Repeat("ü", 1<<19)}
		f.connect()
		synctest.Wait()
		f.set(func() {
			if n := len(f.network.Output); n > 4<<10 || n < 4000 || !utf8.ValidString(f.network.Output) {
				t.Errorf("%d bytes kept, want about 4 KB of whole characters", n)
			}
		})
	})
}

func TestServerSender_HoldsBackAServerThatFloodsIt(t *testing.T) {
	t.Parallel()
	for _, othersMustKnow := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			org, flooding, other := newOrgID(), newServerID(), newServerID()
			const sessions, reportsEach = 20, 50
			var told, recorded atomic.Int64
			sender := deploykit.NewServerSender(&mock.AgentService{
				AppsFn: func(_ deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
					return &mock.AppRunner{ApplyFn: func(context.Context, *deploykit.ServerSpec) error {
						if id == other {
							told.Add(1)
						}
						return nil
					}}
				},
				WatchBaselineFn: func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ func([]*deploykit.BaselineReport) error) error {
					<-ctx.Done()
					return ctx.Err()
				},
				WatchNetworkFn: func(ctx context.Context, _ deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error {
					for i := 0; id == flooding && i < reportsEach; i++ {
						if err := report(&deploykit.NetworkReport{Key: newNetworkKey(t)}); err != nil {
							return err
						}
					}
					<-ctx.Done()
					return ctx.Err()
				},
			}, &mock.ServerAppService{
				FindServerSpecFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.ServerSpec, error) {
					return &deploykit.ServerSpec{}, nil
				},
				RecordNetworkFn: func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ *deploykit.NetworkReport) (bool, error) {
					if err := ctx.Err(); err != nil {
						return false, err
					}
					recorded.Add(1)
					return othersMustKnow, nil
				},
			})
			go sender.ServeSession(t.Context(), org, other)
			synctest.Wait()
			atConnect := told.Load()
			for range sessions {
				ctx, disconnect := context.WithCancel(t.Context())
				go sender.ServeSession(ctx, org, flooding)
				time.Sleep(time.Second)
				disconnect()
				synctest.Wait()
			}
			wait, wantsTold := sender.RecordWait, int64(0)
			if othersMustKnow {
				wait, wantsTold = sender.TellOthersWait, 1
			}
			most := int64(sessions*time.Second/wait) + 1
			if n := recorded.Load(); n < 1 || n > most {
				t.Errorf("othersMustKnow=%v: %d reports recorded in %d s, want 1 to %d", othersMustKnow, n, sessions, most)
			}
			if n := told.Load() - atConnect; n < wantsTold || n > most*wantsTold {
				t.Errorf("othersMustKnow=%v: told the other %d times in %d s, want %d to %d", othersMustKnow, n, sessions, wantsTold, most*wantsTold)
			}
		})
	}
}

func TestServerSender_RecordsNoNetworkItDoesNotUnderstand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		f.latestNetwork = &deploykit.NetworkReport{Key: "not a key"}
		f.connect()
		time.Sleep(time.Minute)
		synctest.Wait()
		f.set(func() {
			if f.network != nil {
				t.Errorf("recorded %+v", f.network)
			}
		})
	})
}

func TestServerSender_WakesTheOrganizationsOtherServers(t *testing.T) {
	t.Parallel()
	for _, othersMustKnow := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			org, otherOrg := newOrgID(), newOrgID()
			web, db, stranger := newServerID(), newServerID(), newServerID()
			reports := make(chan *deploykit.NetworkReport)
			var mu sync.Mutex
			sent := map[deploykit.ServerID]int{}
			sender := deploykit.NewServerSender(&mock.AgentService{
				AppsFn: func(_ deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
					return &mock.AppRunner{ApplyFn: func(context.Context, *deploykit.ServerSpec) error {
						mu.Lock()
						defer mu.Unlock()
						sent[id]++
						return nil
					}}
				},
				WatchBaselineFn: func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ func([]*deploykit.BaselineReport) error) error {
					<-ctx.Done()
					return ctx.Err()
				},
				WatchNetworkFn: func(ctx context.Context, _ deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error {
					if id == web {
						if err := report(<-reports); err != nil {
							return err
						}
					}
					<-ctx.Done()
					return ctx.Err()
				},
			}, &mock.ServerAppService{
				FindServerSpecFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.ServerSpec, error) {
					return &deploykit.ServerSpec{}, nil
				},
				RecordNetworkFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID, *deploykit.NetworkReport) (bool, error) {
					return othersMustKnow, nil
				},
			})
			go sender.ServeSession(t.Context(), org, web)
			go sender.ServeSession(t.Context(), org, db)
			go sender.ServeSession(t.Context(), otherOrg, stranger)
			synctest.Wait()
			reports <- &deploykit.NetworkReport{Key: newNetworkKey(t)}
			synctest.Wait()

			want := map[deploykit.ServerID]int{web: 1, db: 1, stranger: 1}
			if othersMustKnow {
				want[db] = 2
			}
			mu.Lock()
			defer mu.Unlock()
			if !maps.Equal(sent, want) {
				t.Errorf("othersMustKnow=%v: sent=%v, want %v", othersMustKnow, sent, want)
			}
		})
	}
}

func TestServerSender_RecordSighting(t *testing.T) {
	t.Parallel()
	key := newNetworkKey(t)
	first, moved := netip.MustParseAddrPort(observedB), netip.MustParseAddrPort("203.0.113.9:1")
	type sightings struct {
		*deploykit.ServerSender
		recorded []netip.AddrPort
		asked    int
		err      error

		mayReport chan struct{}
		restart   func()
		see       func(from netip.AddrPort, sentAt time.Time)
	}
	for _, tt := range []struct {
		name string
		do   func(s *sightings)
		want []netip.AddrPort
	}{
		{"Once", func(s *sightings) {
			for range 100 {
				s.see(first, time.Now())
				time.Sleep(5 * time.Second)
			}
		}, []netip.AddrPort{first}},
		{"Moved", func(s *sightings) {
			s.see(first, time.Now())
			time.Sleep(s.TellOthersWait)
			s.see(moved, time.Now())
		}, []netip.AddrPort{first, moved}},
		{"MovesTooOften", func(s *sightings) {
			for i := range 20 {
				s.see([]netip.AddrPort{first, moved}[i%2], time.Now())
				time.Sleep(s.TellOthersWait / 5)
			}
		}, []netip.AddrPort{first, moved, first, moved}},
		{"Replayed", func(s *sightings) {
			old := time.Now()
			s.see(first, old)
			for range 10 {
				time.Sleep(s.TellOthersWait)
				s.see(first, time.Now())
				s.see(moved, old)
			}
		}, []netip.AddrPort{first}},
		{"ClockSetBack", func(s *sightings) {
			s.see(first, time.Now())
			for range 13 {
				time.Sleep(s.TellOthersWait)
				s.see(moved, time.Now().Add(-24*time.Hour))
			}
		}, []netip.AddrPort{first, moved}},
		{"NotRecordedAtFirst", func(s *sightings) {
			s.err = errors.New("disk full")
			s.see(first, time.Now())
			s.err = nil
			time.Sleep(s.TellOthersWait)
			s.see(first, time.Now())
		}, []netip.AddrPort{first}},
		{"DeletedMeanwhile", func(s *sightings) {
			s.err = deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			for i := range 10 {
				s.see([]netip.AddrPort{first, moved}[i%2], time.Now())
				time.Sleep(s.TellOthersWait)
			}
			if s.asked != 1 {
				t.Errorf("asked storage %d times about a server it doesn't have, want once", s.asked)
			}
		}, nil},
		{"AgainInANewSession", func(s *sightings) {
			s.see(first, time.Now())
			s.restart()
			time.Sleep(s.TellOthersWait)
			s.see(first, time.Now())
		}, []netip.AddrPort{first, first}},
		{"BeforeANewSessionReportsItsKey", func(s *sightings) {
			s.see(first, time.Now())
			s.mayReport = make(chan struct{})
			s.restart()
			time.Sleep(s.TellOthersWait)
			s.see(first, time.Now())
			if len(s.recorded) != 1 {
				t.Errorf("recorded %v for a session that hasn't given its key", s.recorded)
			}
			close(s.mayReport)
			synctest.Wait()
			time.Sleep(s.TellOthersWait)
			s.see(first, time.Now())
		}, []netip.AddrPort{first, first}},
		{"OfAnotherKey", func(s *sightings) {
			s.RecordSighting(t.Context(), &deploykit.Sighting{Key: newNetworkKey(t), From: first, SentAt: time.Now()})
			s.RecordSighting(t.Context(), &deploykit.Sighting{From: first, SentAt: time.Now()})
		}, nil},
		{"WhereNobodyElseCanReachIt", func(s *sightings) {
			for _, from := range []string{"127.0.0.1:51830", "[::1]:51830", "169.254.1.1:51830", "[fe80::1]:51830"} {
				s.see(netip.MustParseAddrPort(from), time.Now())
			}
			s.see(netip.AddrPort{}, time.Now())
		}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				org, otherOrg := newOrgID(), newOrgID()
				home, other, stranger := newServerID(), newServerID(), newServerID()
				s := &sightings{}
				var told, toldItself atomic.Int64
				s.ServerSender = deploykit.NewServerSender(&mock.AgentService{
					AppsFn: func(_ deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
						return &mock.AppRunner{ApplyFn: func(context.Context, *deploykit.ServerSpec) error {
							if id == stranger {
								told.Add(100)
							}
							if id == other {
								told.Add(1)
							}
							if id == home {
								toldItself.Add(1)
							}
							return nil
						}}
					},
					WatchBaselineFn: func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ func([]*deploykit.BaselineReport) error) error {
						<-ctx.Done()
						return ctx.Err()
					},
					WatchNetworkFn: func(ctx context.Context, _ deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error {
						if id == home {
							if s.mayReport != nil {
								<-s.mayReport
							}
							if err := report(&deploykit.NetworkReport{Key: key}); err != nil {
								return err
							}
						}
						<-ctx.Done()
						return ctx.Err()
					},
				}, &mock.ServerAppService{
					FindServerSpecFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.ServerSpec, error) {
						return &deploykit.ServerSpec{}, nil
					},
					RecordNetworkFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID, *deploykit.NetworkReport) (bool, error) {
						return false, nil
					},
					RecordSightingFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, k deploykit.NetworkKey, from netip.AddrPort) (bool, error) {
						if orgID != org || id != home || k != key {
							t.Errorf("recorded for %s of %s with key %s", id, orgID, k)
						}
						s.asked++
						if s.err != nil {
							return false, s.err
						}
						s.recorded = append(s.recorded, from)
						return true, nil
					},
				})
				s.ResendInterval = 24 * time.Hour
				s.see = func(from netip.AddrPort, sentAt time.Time) {
					s.RecordSighting(t.Context(), &deploykit.Sighting{Key: key, From: from, SentAt: sentAt})
					synctest.Wait()
				}
				session, disconnect := context.WithCancel(t.Context())
				s.restart = func() {
					disconnect()
					synctest.Wait()
					session, disconnect = context.WithCancel(t.Context())
					before := toldItself.Load()
					go s.ServeSession(session, org, home)
					synctest.Wait()
					toldItself.Store(before)
				}
				s.restart()
				go s.ServeSession(t.Context(), org, other)
				go s.ServeSession(t.Context(), otherOrg, stranger)
				synctest.Wait()
				told.Store(0)
				tt.do(s)
				disconnect()
				if !slices.Equal(s.recorded, tt.want) {
					t.Errorf("recorded %v, want %v", s.recorded, tt.want)
				}
				if n := told.Load(); n != int64(len(tt.want)) {
					t.Errorf("told the organization's other server %d times, want %d, and nobody else's", n, len(tt.want))
				}
				if n := toldItself.Load(); n != int64(len(tt.want)) {
					t.Errorf("told the server itself %d times, want %d, since it may need a port of its own", n, len(tt.want))
				}
			})
		})
	}
}

func TestServerSender_Problem(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		err      error
		wantText string
	}{
		{"Refusal", fmt.Errorf("%w: spec_not_understood", deploykit.Errorf(deploykit.ECONFLICT, "Upgrade it first.")), "Upgrade it first."},
		{"Failure", errors.New("agent: internal: save the spec: no space left on device"), "The server couldn't be told what to run. deploykit keeps trying."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newSenderFixture(t)
				f.want("shop:1")
				f.set(func() { f.applyErr = tt.err })
				if p := f.sender.Problem(f.server); p != nil {
					t.Fatalf("problem=%v before anything was sent", p)
				}
				disconnect := f.connect()
				f.mustSend("shop:1")
				p := f.sender.Problem(f.server)
				if deploykit.ErrorMessage(p) != tt.wantText {
					t.Fatalf("problem=%v, want %q", p, tt.wantText)
				}
				if other := f.sender.Problem(deploykit.ServerID{9}); other != nil {
					t.Errorf("another server has the problem too: %v", other)
				}

				f.set(func() { f.applyErr = nil })
				time.Sleep(f.sender.RetryDelay)
				f.mustSend("shop:1")
				if p := f.sender.Problem(f.server); p != nil {
					t.Errorf("problem=%v after it was sent", p)
				}

				f.set(func() { f.applyErr = tt.err })
				f.sender.Wake(f.server)
				f.mustSend("shop:1")
				disconnect()
				synctest.Wait()
				if p := f.sender.Problem(f.server); p != nil {
					t.Errorf("problem=%v after the server left", p)
				}
			})
		})
	}
}

func TestDeployer_WakesTheAppsServer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		refused := errors.New("refused")
		var err error
		deployer := deploykit.NewDeployer(catalogOf(newWiki()), &mock.AppService{
			CreateAppFn: func(context.Context, deploykit.OrganizationID, *deploykit.App, *deploykit.Deployment, *deploykit.DeploymentPlan) error {
				return err
			},
			UpdateAppFn: func(context.Context, deploykit.OrganizationID, deploykit.AppID, deploykit.AppUpdate) (*deploykit.App, error) {
				return &deploykit.App{ServerID: f.server}, err
			},
			FindAppByIDFn: func(_ context.Context, _ deploykit.OrganizationID, id deploykit.AppID) (*deploykit.App, error) {
				return &deploykit.App{ID: id, ServerID: f.server, Name: "Shop", Want: deploykit.WantRunning, DeploymentID: deploykit.DeploymentID{1}}, nil
			},
		}, &mock.DeploymentService{
			FindDeploymentByIDFn: func(_ context.Context, _ deploykit.OrganizationID, _ deploykit.AppID, id deploykit.DeploymentID) (*deploykit.Deployment, error) {
				return &deploykit.Deployment{ID: id, Status: deploykit.DeploymentSucceeded}, nil
			},
			FindDeploymentPlanFn: func(context.Context, deploykit.OrganizationID, deploykit.AppID, deploykit.DeploymentID) (*deploykit.DeploymentPlan, error) {
				return &deploykit.DeploymentPlan{Template: &deploykit.Template{}}, nil
			},
			CreateDeploymentFn: func(context.Context, deploykit.OrganizationID, deploykit.DeploymentID, *deploykit.Deployment, *deploykit.DeploymentPlan) error {
				return err
			},
		}, f.sender)
		install := newWikiInstall()
		install.ServerID = f.server
		f.want("shop:1")
		f.connect()
		f.mustSend("shop:1")

		if _, _, err := deployer.InstallApp(t.Context(), f.org, deploykit.UserID{7}, install); err != nil {
			t.Fatal(err)
		}
		f.mustSend("shop:1")
		if _, err := deployer.UpdateApp(t.Context(), f.org, deploykit.AppID{1}, deploykit.AppUpdate{}); err != nil {
			t.Fatal(err)
		}
		f.mustSend("shop:1")
		if _, err := deployer.ChangeSettings(t.Context(), f.org, deploykit.UserID{7}, deploykit.AppID{1}, deploykit.DeploymentID{1}, &deploykit.AppSettings{}); err != nil {
			t.Fatal(err)
		}
		f.mustSend("shop:1")
		if _, err := deployer.RollBack(t.Context(), f.org, deploykit.UserID{7}, deploykit.AppID{1}, deploykit.DeploymentID{2}, deploykit.DeploymentID{1}); err != nil {
			t.Fatal(err)
		}
		f.mustSend("shop:1")

		err = refused
		if _, _, err := deployer.InstallApp(t.Context(), f.org, deploykit.UserID{7}, install); !errors.Is(err, refused) {
			t.Fatal(err)
		}
		if _, err := deployer.UpdateApp(t.Context(), f.org, deploykit.AppID{1}, deploykit.AppUpdate{}); !errors.Is(err, refused) {
			t.Fatal(err)
		}
		if _, err := deployer.RollBack(t.Context(), f.org, deploykit.UserID{7}, deploykit.AppID{1}, deploykit.DeploymentID{2}, deploykit.DeploymentID{1}); !errors.Is(err, refused) {
			t.Fatal(err)
		}
		f.mustSend()
	})
}

func TestClouds_ChangeServer_WakesTheServer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		var refused error
		clouds := deploykit.NewClouds(nil, nil, &mock.ServerService{
			UpdateServerFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
				f.mustBeThisServer(orgID, id)
				if upd.SecurityUpdates == nil || *upd.SecurityUpdates {
					t.Errorf("upd=%+v, want security updates off", upd)
				}
				return &deploykit.Server{ID: id}, refused
			},
		}, nil, f.sender)
		off := deploykit.ServerChange{SecurityUpdates: new(false)}
		f.want("shop:1")
		f.connect()
		f.mustSend("shop:1")
		if _, err := clouds.ChangeServer(t.Context(), f.org, f.server, off); err != nil {
			t.Fatal(err)
		}
		f.mustSend("shop:1")

		refused = errors.New("refused")
		if _, err := clouds.ChangeServer(t.Context(), f.org, f.server, off); !errors.Is(err, refused) {
			t.Fatalf("err=%v, want %v", err, refused)
		}
		f.mustSend()
	})
}

func TestClouds_ForgetServer_TellsTheOtherServers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newSenderFixture(t)
		clouds := deploykit.NewClouds(nil, nil, &mock.ServerService{
			FindServerByIDFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
				return &deploykit.Server{ID: id, OrganizationID: orgID, Status: deploykit.ServerFailed}, nil
			},
			DeleteServerFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID, deploykit.ServerStatus) error {
				return nil
			},
		}, &mock.AgentService{DisconnectFn: func(deploykit.OrganizationID, deploykit.ServerID) {}}, f.sender)
		f.want("shop:1")
		f.connect()
		f.mustSend("shop:1")
		if err := clouds.ForgetServer(t.Context(), f.org, newServerID()); err != nil {
			t.Fatal(err)
		}
		f.mustSend("shop:1")
	})
}

type senderFixture struct {
	t      *testing.T
	sender *deploykit.ServerSender
	org    deploykit.OrganizationID
	server deploykit.ServerID

	mu       sync.Mutex
	spec     *deploykit.ServerSpec
	findErr  error
	applying func()
	applyErr error
	sent     []string

	reports   chan *deploykit.AppState
	latest    *deploykit.AppState
	watches   int
	recordErr error
	recorded  []deploykit.AppPhase

	findsRest bool

	latestBaseline    []*deploykit.BaselineReport
	baseline          []*deploykit.BaselineReport
	recordBaselineErr error

	latestNetwork    *deploykit.NetworkReport
	network          *deploykit.NetworkReport
	recordNetworkErr error
}

func newSenderFixture(t *testing.T) *senderFixture {
	f := &senderFixture{t: t, org: newOrgID(), server: newServerID(), spec: &deploykit.ServerSpec{Baseline: dockerOnly}, reports: make(chan *deploykit.AppState)}
	agents := &mock.AgentService{AppsFn: func(orgID deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
		f.mustBeThisServer(orgID, id)
		return &mock.AppRunner{ApplyFn: f.apply, WatchAppsFn: f.watch}
	}, WatchBaselineFn: f.watchBaseline, WatchNetworkFn: f.watchNetwork}
	f.sender = deploykit.NewServerSender(agents, &mock.ServerAppService{
		FindServerSpecFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.ServerSpec, error) {
			f.mustBeThisServer(orgID, id)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.findErr != nil && !f.findsRest {
				return nil, f.findErr
			}
			return f.spec, f.findErr
		},
		RecordAppStateFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, state *deploykit.AppState) error {
			f.mustBeThisServer(orgID, id)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.recordErr == nil {
				f.recorded = append(f.recorded, state.Phase)
			}
			return f.recordErr
		},
		RecordBaselineFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, reports []*deploykit.BaselineReport) error {
			f.mustBeThisServer(orgID, id)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.recordBaselineErr == nil {
				f.baseline = reports
			}
			return f.recordBaselineErr
		},
		RecordNetworkFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report *deploykit.NetworkReport) (bool, error) {
			f.mustBeThisServer(orgID, id)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.recordNetworkErr == nil {
				f.network = report
			}
			return false, f.recordNetworkErr
		}})
	return f
}

var dockerOnly = deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn}

func (f *senderFixture) watchBaseline(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func([]*deploykit.BaselineReport) error) error {
	f.mustBeThisServer(orgID, id)
	if err := report(f.latestBaseline); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *senderFixture) watchNetwork(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error {
	f.mustBeThisServer(orgID, id)
	f.mu.Lock()
	latest := f.latestNetwork
	f.mu.Unlock()
	if latest != nil {
		if err := report(latest); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *senderFixture) mustBeThisServer(orgID deploykit.OrganizationID, id deploykit.ServerID) {
	if orgID != f.org || id != f.server {
		panic(fmt.Sprintf("reached server %s of organization %s", id, orgID))
	}
}

func (f *senderFixture) want(image string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spec = &deploykit.ServerSpec{Baseline: dockerOnly, Apps: []*deploykit.AppSpec{{Containers: []deploykit.TemplateContainer{{Image: image}}}}}
}

func (f *senderFixture) connect() (disconnect func()) {
	ctx, cancel := context.WithCancel(f.t.Context())
	done := make(chan struct{})
	go func() {
		f.sender.ServeSession(ctx, f.org, f.server)
		close(done)
	}()
	return func() { cancel(); <-done }
}

func (f *senderFixture) apply(_ context.Context, spec *deploykit.ServerSpec) error {
	f.mu.Lock()
	applying := f.applying
	f.applying = nil
	f.mu.Unlock()
	if applying != nil {
		applying()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(spec.Apps) > 0 {
		f.sent = append(f.sent, spec.Apps[0].Containers[0].Image)
	}
	if len(spec.Apps) == 0 {
		f.sent = append(f.sent, fmt.Sprintf("no apps, docker %s", spec.Baseline[deploykit.BaselineDocker]))
	}
	return f.applyErr
}

func (f *senderFixture) mustSend(want ...string) {
	f.t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.sent, want) {
		f.t.Fatalf("sent %q, want %q", f.sent, want)
	}
	f.sent = nil
}

func (f *senderFixture) watch(ctx context.Context, report func([]*deploykit.AppState) error) error {
	f.mu.Lock()
	f.watches++
	state := f.latest
	f.mu.Unlock()
	for {
		if state != nil {
			if err := report([]*deploykit.AppState{state}); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case state = <-f.reports:
			f.mu.Lock()
			f.latest = state
			f.mu.Unlock()
		}
	}
}

func (f *senderFixture) mustBeWatched(times int) {
	f.t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.watches != times {
		f.t.Errorf("watches=%d, want %d", f.watches, times)
	}
}

func (f *senderFixture) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *senderFixture) report(phase deploykit.AppPhase) {
	f.reports <- &deploykit.AppState{Phase: phase}
	synctest.Wait()
}

func (f *senderFixture) mustRecord(want ...deploykit.AppPhase) {
	f.t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.recorded, want) {
		f.t.Fatalf("recorded %q, want %q", f.recorded, want)
	}
	f.recorded = nil
}
