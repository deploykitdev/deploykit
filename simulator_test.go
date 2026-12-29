package deploykit_test

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/enginetest"
)

var (
	scenarios     = flag.Int("scenarios", 300, "how many random scenarios TestSimulator runs")
	firstScenario = flag.Uint64("first-scenario", 0, "the seed of the first scenario TestSimulator runs")
)

const (
	replayOneIn       = 10
	fullFailuresShown = 3
)

func TestSimulator(t *testing.T) {
	t.Parallel()
	var failures atomic.Int32
	var mu sync.Mutex
	excepted := map[simException]int{}
	t.Run("Random", func(t *testing.T) {
		for seed := *firstScenario; seed < *firstScenario+uint64(*scenarios); seed++ {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				s := randomScenario(seed)
				ended := simulate(t, s)
				if seed%replayOneIn == 0 {
					mustReplay(t, s, ended.trace)
				}
				mu.Lock()
				for x := range ended.rules.excepted {
					excepted[x]++
				}
				mu.Unlock()
				if len(ended.rules.broken) == 0 {
					return
				}
				rule := ended.rules.broken[0].rule
				if failures.Add(1) > fullFailuresShown {
					t.Errorf("broken: %s", rule)
					return
				}
				s = s.shrink(func(s scenario) bool { return simulate(t, s).rules.broke(rule) })
				t.Errorf("broken: %s\n%s\n%s", rule, s, strings.Join(simulate(t, s).trace, "\n"))
			})
		}
	})
	for _, x := range slices.Sorted(maps.Keys(excepted)) {
		t.Logf("%d scenarios: %s", excepted[x], x)
	}
}

func TestSimulator_KeepsEnginePromises(t *testing.T) {
	t.Parallel()
	for _, promise := range enginetest.Promises() {
		t.Run(promise.Name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				promise.Keep(t, &simAgent{server: newSimServer(scenario{}, runPromised)})
			})
		})
	}
}

func runPromised(c *deploykit.TemplateContainer) simProgram {
	switch enginetest.ProgramOf(c.Command) {
	case enginetest.EndsWell:
		return simProgram{becomes: deploykit.ContainerExited}
	case enginetest.EndsBadly:
		if c.RunOnce {
			return simProgram{becomes: deploykit.ContainerExited, exitCode: 3}
		}
		return simProgram{becomes: deploykit.ContainerRestarting, exitCode: 3}
	}
	switch {
	case c.HealthCheck == nil:
		return simProgram{becomes: deploykit.ContainerRunning}
	case enginetest.ProgramOf(c.HealthCheck.Test) == enginetest.HealthyCheck:
		return simProgram{becomes: deploykit.ContainerHealthy}
	}
	return simProgram{becomes: deploykit.ContainerUnhealthy}
}

func mustReplay(tb testing.TB, s scenario, want []string) {
	tb.Helper()
	got := simulate(tb.(*testing.T), s).trace
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			tb.Fatalf("a replay differs from line %d\n%s\nfirst:\n%s\nthen:\n%s", i, s, strings.Join(want[min(i, len(want)):], "\n"), strings.Join(got[min(i, len(got)):], "\n"))
		}
	}
}

type simulation struct {
	server     *simServer
	agent      *simAgent
	reconciler *deploykit.Reconciler
	proxy      *deploykit.ProxyKeeper
	unwatch    context.CancelFunc
	app        *deploykit.AppSpec
}

func simulate(t *testing.T, s scenario) *simServer {
	var server *simServer
	synctest.Test(t, func(t *testing.T) {
		server = newSimServer(s, runShop)
		sim := &simulation{server: server}
		sim.startAgent(t)
		defer func() { sim.stopAgent() }()
		for i, e := range s.events {
			time.Sleep(time.Until(server.began.Add(s.offBeat(e.at, fmt.Sprint("event ", i)))))
			synctest.Wait()
			e.last = s.offBeat(e.last, fmt.Sprint("end of event ", i))
			sim.happen(t, e)
		}
		sim.end(t)
	})
	return server
}

func (sim *simulation) startAgent(t *testing.T) {
	sim.agent = &simAgent{server: sim.server}
	sim.reconciler = deploykit.NewReconciler(sim.agent, sim.agent, sim.agent)
	sim.proxy = deploykit.NewProxyKeeper(sim.agent)
	sim.reconciler.Proxy = sim.proxy
	sim.locked(func(s *simServer) { s.proxy.troubledAt = time.Now() })
	if err := sim.proxy.Open(); err != nil {
		t.Fatal(err)
	}
	if err := sim.reconciler.Open(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	sim.unwatch = cancel
	go sim.reconciler.WatchApps(ctx, func(states []*deploykit.AppState) error {
		sim.locked(func(s *simServer) {
			for _, state := range states {
				s.sayLocked("reported %s: %v", state.Phase, state.Problem)
				s.rules.onReport(s, state)
			}
		})
		return nil
	})
}

func (sim *simulation) reconnect(t *testing.T) {
	const reconnected = "deploykit sends the spec again"
	nth := 0
	sim.locked(func(s *simServer) { s.calls[reconnected]++; nth = s.calls[reconnected] })
	time.Sleep(sim.server.scenario.between(0, 10*time.Minute, simCall(reconnected, nth)))
	sim.locked(func(s *simServer) { s.sayLocked("== %s", reconnected) })
	mustApply(t, sim.reconciler, sim.app)
}

func (sim *simulation) stopAgent() {
	sim.unwatch()
	sim.reconciler.Close()
	sim.proxy.Close()
}

func (sim *simulation) locked(do func(*simServer)) {
	sim.server.mu.Lock()
	defer sim.server.mu.Unlock()
	do(sim.server)
}

func (sim *simulation) crashAgent() {
	sim.locked(func(s *simServer) {
		sim.agent.dead, s.changed = true, nil
		s.rules.onAgentCrash()
	})
	sim.stopAgent()
}

func (sim *simulation) want(t *testing.T, app *deploykit.AppSpec, want deploykit.AppWant) {
	next := *app
	next.Want = want
	sim.app = &next
	sim.locked(func(s *simServer) { s.rules.deployment, s.rules.want = app.DeploymentID, want })
	mustApply(t, sim.reconciler, sim.app)
}

func (sim *simulation) happen(t *testing.T, e simEvent) {
	sim.locked(func(s *simServer) { s.sayLocked("== %s %s %s", e.kind, e.arg, e.last.Truncate(time.Millisecond)) })
	switch e.kind {
	case simDeploy:
		app := newShop()
		if sim.server.scenario.stateless {
			app = withoutUploads(app)
		}
		if sim.app != nil {
			app = newVersion(sim.app, e.arg)
		}
		sim.locked(func(s *simServer) { s.rules.names[app.DeploymentID] = e.arg })
		sim.want(t, app, deploykit.WantRunning)
	case simStop, simStart:
		sim.locked(func(s *simServer) {
			s.proxy.troubledAt = time.Now()
			s.rules.onPersonStartsOrStops()
		})
		sim.want(t, sim.app, map[simEventKind]deploykit.AppWant{simStop: deploykit.WantStopped, simStart: deploykit.WantRunning}[e.kind])
	case simAgentCrash:
		sim.crashAgent()
		time.Sleep(e.last)
		sim.startAgent(t)
		sim.reconnect(t)
	case simReboot:
		sim.reboot(t, e.last)
	case simDockerAway:
		sim.locked(func(s *simServer) { s.dockerAway = true })
		time.Sleep(e.last)
		sim.locked(func(s *simServer) { s.dockerAway = false })
	case simDiskFull:
		sim.locked(func(s *simServer) { s.diskFull = true })
		time.Sleep(e.last)
		sim.locked(func(s *simServer) { s.diskFull = false })
	case simKill:
		sim.locked(func(s *simServer) {
			for _, c := range s.upLocked() {
				if c.Name == e.arg {
					s.proxy.troubledAt = time.Now()
					s.haltLocked(c, 137)
				}
			}
		})
	case simPrune:
		sim.locked(func(s *simServer) {
			for _, c := range slices.Clone(s.containers) {
				if !c.Status.Up() {
					s.rules.onPrune(c)
					s.deleteLocked(c)
				}
			}
		})
	default:
		t.Fatalf("unknown event %q", e.kind)
	}
}

func (sim *simulation) reboot(t *testing.T, away time.Duration) {
	var wereUp []*simContainer
	sim.locked(func(s *simServer) {
		wereUp = s.upLocked()
		s.dockerAway, s.proxy.up = true, false
		for _, c := range wereUp {
			s.rules.onCutShort(c)
			s.haltLocked(c, 137)
		}
	})
	sim.crashAgent()
	time.Sleep(away)
	sim.locked(func(s *simServer) {
		s.dockerAway = false
		if s.proxy.exists() {
			s.proxy.up, s.proxy.started = true, time.Now()
		}
		for _, c := range wereUp {
			if !c.spec.RunOnce {
				s.startLocked(c)
			}
		}
	})
	sim.startAgent(t)
	sim.reconnect(t)
}

func (sim *simulation) end(t *testing.T) {
	changes := 0
	sim.locked(func(s *simServer) {
		s.sayLocked("== nothing more goes wrong")
		s.faultsAreOver = true
	})
	time.Sleep(sim.server.scenario.offBeat(time.Hour, "end"))
	sim.locked(func(s *simServer) { changes = s.changes })
	time.Sleep(time.Hour)
	state := lastState(t, sim.reconciler, sim.app.AppID)
	sim.locked(func(s *simServer) {
		s.sayLocked("== ended %s: %v, up: %v", state.Phase, state.Problem, s.upLocked())
		s.rules.atEnd(s, sim.app, state, s.changes-changes)
	})
}
