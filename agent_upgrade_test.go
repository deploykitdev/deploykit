package deploykit_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/mock"
)

func TestAgentUpgrader(t *testing.T) {
	t.Parallel()

	t.Run("OneAtATime", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "dev")
			current, newer := f.add(org, "1.1.0"), f.add(org, "1.2.0")
			f.open(t)

			synctest.Wait()
			f.mustUpgraded(t, a)
			time.Sleep(time.Minute)
			f.mustUpgraded(t, a)

			f.reconnect(a, "1.1.0")
			time.Sleep(time.Minute)
			f.mustUpgraded(t, a, b)

			f.reconnect(b, "1.1.0")
			time.Sleep(time.Hour)
			f.mustUpgraded(t, a, b)
			for _, id := range []deploykit.ServerID{a, b, current, newer} {
				f.mustFailed(t, id, "")
			}
		})
	})

	t.Run("RollbackStopsItsOrganization", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b, other := f.add(org, "1.0.0"), f.add(org, "1.0.0"), f.add(newOrgID(), "1.0.0")
			f.open(t)

			time.Sleep(2 * time.Minute)
			f.reconnect(a, "1.0.0")
			time.Sleep(time.Minute)
			f.mustFailed(t, a, "1.1.0")
			f.mustUpgraded(t, a, other)
			f.reconnect(other, "1.1.0")
			time.Sleep(time.Hour)
			f.mustUpgraded(t, a, other)

			f.reconnect(a, "1.1.0")
			time.Sleep(time.Minute)
			f.mustUpgraded(t, a, other, b)
		})
	})

	t.Run("AgentThatNeverReturnsStopsItsOrganization", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a := f.add(org, "1.0.0")
			f.add(org, "1.0.0")
			f.open(t)

			time.Sleep(4 * time.Minute)
			f.mustFailed(t, a, "")
			time.Sleep(2 * time.Minute)
			f.mustFailed(t, a, "1.1.0")
			f.mustUpgraded(t, a)
		})
	})

	t.Run("AgentThatNeverAnswersHoldsUpTheRestOnlyForAWhile", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{hangs: true}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.open(t)

			time.Sleep(4 * time.Minute)
			f.mustUpgraded(t, a)
			time.Sleep(2 * time.Minute)
			f.mustUpgraded(t, a, b)
			f.mustFailed(t, a, "")
			f.mustFailed(t, b, "")
		})
	})

	t.Run("RefusedBuildStopsItsOrganization", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a := f.add(org, "1.0.0")
			f.add(org, "1.0.0")
			f.err = deploykit.Errorf(deploykit.EINVALID, "The server's agent refused its new build.")
			f.open(t)

			time.Sleep(time.Hour)
			f.mustFailed(t, a, "1.1.0")
			f.mustUpgraded(t, a)
		})
	})

	t.Run("FailureOfAnOlderVersionStopsNothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			a := f.add(newOrgID(), "0.9.0")
			f.servers[0].FailedAgentVersion = "1.0.0"
			f.open(t)

			synctest.Wait()
			f.mustUpgraded(t, a)
		})
	})

	t.Run("OtherRefusalsRetryLaterWithoutHoldingUpTheRest", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.err = deploykit.Errorf(deploykit.ECONFLICT, "The server's agent is already being upgraded.")
			f.open(t)

			time.Sleep(14 * time.Minute)
			f.mustUpgraded(t, a, b)
			time.Sleep(2 * time.Minute)
			f.mustUpgraded(t, a, b, a, b)
			f.mustFailed(t, a, "")
		})
	})

	t.Run("LostAnswerHoldsUpTheRestUntilTheServerIsBack", func(t *testing.T) {
		for _, tt := range []struct {
			name, version string
			retried       bool
		}{
			{"Swapped", "1.1.0", false},
			{"NotSwapped", "1.0.0", true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f := &fleet{}
					org := newOrgID()
					a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
					f.err, f.drops = errors.New("connection lost"), true
					f.open(t)

					time.Sleep(4 * time.Minute)
					f.mustUpgraded(t, a)
					f.succeed()
					f.reconnect(a, tt.version)
					time.Sleep(time.Minute)
					f.mustUpgraded(t, a, b)
					f.mustFailed(t, a, "")

					f.reconnect(b, "1.1.0")
					time.Sleep(time.Hour)
					if tt.retried {
						f.mustUpgraded(t, a, b, a)
					} else {
						f.mustUpgraded(t, a, b)
					}
				})
			})
		}
	})

	t.Run("LostAnswerToALongUploadIsJudgedOnlyOnceTheDisconnectIsStored", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{err: errors.New("connection lost"), upload: 11 * time.Second, lingers: true}
			org := newOrgID()
			a := f.add(org, "1.0.0")
			f.add(org, "1.0.0")
			time.AfterFunc(f.upload+time.Millisecond, func() { f.disconnect(a) })
			f.open(t)

			time.Sleep(4 * time.Minute)
			f.mustUpgraded(t, a)
		})
	})

	t.Run("LostAnswerFromAServerThatStaysAwayStopsNothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.err, f.drops = errors.New("connection lost"), true
			f.open(t)

			time.Sleep(4 * time.Minute)
			f.succeed()
			time.Sleep(2 * time.Minute)
			f.mustUpgraded(t, a, b)
			f.mustFailed(t, a, "")
		})
	})

	t.Run("InternalErrorOnALiveSessionRetriesLater", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.err = errors.New("no space left on device")
			f.open(t)

			time.Sleep(time.Minute)
			f.mustUpgraded(t, a, b)
			f.mustFailed(t, a, "")
		})
	})

	t.Run("OldSessionStillEndingIsNoRollback", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{lingers: true}
			a := f.add(newOrgID(), "1.0.0")
			f.open(t)

			time.Sleep(time.Minute)
			f.mustFailed(t, a, "")
			f.reconnect(a, "1.1.0")
			time.Sleep(time.Hour)
			f.mustFailed(t, a, "")
			f.mustUpgraded(t, a)
		})
	})

	t.Run("UpgradedServerThatDropsAgainIsNoFailure", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.open(t)

			synctest.Wait()
			f.reconnect(a, "1.1.0")
			f.disconnect(a)
			time.Sleep(time.Minute)
			f.mustUpgraded(t, a, b)
			f.mustFailed(t, a, "")
		})
	})

	t.Run("OnlyReadyServers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			f.add(newOrgID(), "1.0.0")
			f.servers[0].Status = deploykit.ServerDeleting
			f.open(t)

			time.Sleep(time.Hour)
			f.mustUpgraded(t)
		})
	})

	t.Run("WaitsForJobsAndConnections", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			busy, away, free := f.add(org, "1.0.0"), f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.jobs = []*deploykit.Job{{ServerID: busy}}
			f.servers[1].ConnectedAt = time.Time{}
			f.open(t)

			synctest.Wait()
			f.mustUpgraded(t, free)
			f.reconnect(free, "1.1.0")
			time.Sleep(time.Hour)
			f.mustUpgraded(t, free)

			f.reconnect(away, "1.0.0")
			time.Sleep(time.Minute)
			f.mustUpgraded(t, free, away)
			f.reconnect(away, "1.1.0")
			f.mu.Lock()
			f.jobs = nil
			f.mu.Unlock()
			time.Sleep(time.Minute)
			f.mustUpgraded(t, free, away, busy)
		})
	})

	t.Run("DeletedServerHoldsUpNothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := &fleet{}
			org := newOrgID()
			a, b := f.add(org, "1.0.0"), f.add(org, "1.0.0")
			f.open(t)

			synctest.Wait()
			f.mu.Lock()
			f.servers = f.servers[1:]
			f.mu.Unlock()
			time.Sleep(time.Minute)
			f.mustUpgraded(t, a, b)
		})
	})
}

func TestAgentOutdated(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		agent, release string
		want           bool
	}{
		{"1.2.3", "1.2.4", true},
		{"1.9.0", "1.10.0", true},
		{"v1.2.3", "1.2.3", false},
		{"1.3.0", "1.2.9", false},
		{"dev", "1.2.3", true},
		{"1.3.0-dev", "1.2.9", true},
		{"1.2.3", "1.3.0-dev", false},
		{"1.2.3", "dev", false},
		{"dev", "dev", false},
		{"0.4.1", "0.20261222.93113", true},
	} {
		if got := deploykit.AgentOutdated(tt.agent, tt.release); got != tt.want {
			t.Errorf("AgentOutdated(%q, %q)=%v, want %v", tt.agent, tt.release, got, tt.want)
		}
	}
}

type fleet struct {
	deploykit.ServerAgentService
	deploykit.JobService

	mu       sync.Mutex
	servers  []*deploykit.Server
	jobs     []*deploykit.Job
	upgraded []deploykit.ServerID
	err      error
	drops    bool
	lingers  bool
	hangs    bool
	upload   time.Duration
}

func (f *fleet) add(orgID deploykit.OrganizationID, version string) deploykit.ServerID {
	s := &deploykit.Server{ID: newServerID(), OrganizationID: orgID, Status: deploykit.ServerReady, ConnectedAt: time.Now(), AgentVersion: version}
	f.servers = append(f.servers, s)
	return s.ID
}

func (f *fleet) open(tb testing.TB) {
	tb.Helper()
	agents := &mock.AgentService{UpgradeFn: f.upgrade}
	servers := &mock.ServerService{UpdateServerFn: f.update}
	u := deploykit.NewAgentUpgrader("1.1.0", agents, f, servers, f)
	if err := u.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { u.Close() })
}

func (f *fleet) FindAgentServers(context.Context, time.Time) ([]*deploykit.Server, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var servers []*deploykit.Server
	for _, s := range f.servers {
		found := *s
		servers = append(servers, &found)
	}
	return servers, nil
}

func (f *fleet) FindRunningJobs(context.Context) ([]*deploykit.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.jobs, nil
}

func (f *fleet) upgrade(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	f.mu.Lock()
	f.upgraded = append(f.upgraded, id)
	f.mu.Unlock()
	if f.hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	time.Sleep(f.upload)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.drops || f.err == nil && !f.lingers {
		f.find(orgID, id).ConnectedAt = time.Time{}
	}
	return f.err
}

func (f *fleet) update(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.find(orgID, id)
	s.FailedAgentVersion = *upd.FailedAgentVersion
	return s, nil
}

func (f *fleet) find(orgID deploykit.OrganizationID, id deploykit.ServerID) *deploykit.Server {
	i := slices.IndexFunc(f.servers, func(s *deploykit.Server) bool { return s.OrganizationID == orgID && s.ID == id })
	return f.servers[i]
}

func (f *fleet) reconnect(id deploykit.ServerID, version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.servers, func(s *deploykit.Server) bool { return s.ID == id })
	f.servers[i].ConnectedAt, f.servers[i].AgentVersion = time.Now(), version
}

func (f *fleet) disconnect(id deploykit.ServerID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.servers, func(s *deploykit.Server) bool { return s.ID == id })
	f.servers[i].ConnectedAt = time.Time{}
}

func (f *fleet) succeed() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err, f.drops = nil, false
}

func (f *fleet) mustUpgraded(tb testing.TB, want ...deploykit.ServerID) {
	tb.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.upgraded, want) {
		tb.Fatalf("upgraded %v, want %v", f.upgraded, want)
	}
}

func (f *fleet) mustFailed(tb testing.TB, id deploykit.ServerID, version string) {
	tb.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.servers, func(s *deploykit.Server) bool { return s.ID == id })
	if got := f.servers[i].FailedAgentVersion; got != version {
		tb.Fatalf("failed version of %v=%q, want %q", id, got, version)
	}
}
