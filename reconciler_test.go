package deploykit_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler(t *testing.T) {
	t.Parallel()

	testReconciler(t, "EmptySpecChangesNothing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		mustApply(t, r)
		time.Sleep(time.Hour)
		e.mustHaveLogged(t)
	})

	testReconciler(t, "LiveAppDegradesWithoutFailing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.become("web", deploykit.ContainerUnhealthy)
		if p := mustReach(t, r, app, deploykit.AppDegraded).Problem; p.Container != "web" {
			t.Errorf("problem=%v", p)
		}
		time.Sleep(time.Hour)
		if !e.runs("web") {
			t.Error("a live app was stopped for being unhealthy")
		}
	})

	for name, byHand := range map[string]func(*fakeEngine){
		"Stopped": func(e *fakeEngine) { e.become("web", deploykit.ContainerExited) },
		"Deleted": func(e *fakeEngine) { e.lose("web") },
	} {
		testReconciler(t, "UndoesWhatWasDoneToAContainerByHand/"+name, func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)
			byHand(e)
			time.Sleep(2 * r.ResyncInterval)
			e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		})
	}

	testReconciler(t, "StopEndsTheDatabaseLastAndKeepsContainers", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		if logged := e.logged(); len(logged) != 3 || logged[2] != "stop db" {
			t.Errorf("logged=%v, want the database stopped last", logged)
		}

		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	for _, deleteVolumes := range []bool{false, true} {
		testReconciler(t, fmt.Sprintf("Remove/DeleteVolumes=%t", deleteVolumes), func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)
			e.clearLog()
			mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved, DeleteVolumes: deleteVolumes})
			mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
			want := []string{
				"stop db", "stop web", "stop worker",
				"delete db", "delete migrate", "delete web", "delete worker", "delete network",
			}
			if deleteVolumes {
				want = append(want, "delete volumes")
			}
			e.mustHaveLogged(t, want...)
		})
	}

	for _, refused := range []string{"stop db", "delete web", "delete network", "delete volumes"} {
		testReconciler(t, "RefusedRemovalIsTriedAgain/"+refused, func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)
			e.refuse(refused, &deploykit.AppProblem{Code: deploykit.ProblemRefused})
			mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved, DeleteVolumes: true})
			time.Sleep(time.Minute)
			if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppRemoving || state.Problem == nil || state.Problem.Code != deploykit.ProblemRefused {
				t.Errorf("state=%+v", state)
			}
			if ids, _ := e.FindSavedApps(); len(ids) != 1 {
				t.Errorf("saved=%v, a restart would forget the removal", ids)
			}
			e.refuse(refused, nil)
			mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
			e.mustRun(t)
		})
	}

	testReconciler(t, "RefusedRemovalIsReportedOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.refuse("stop db", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
		time.Sleep(time.Minute)
		synctest.Wait()

		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		var reported []*deploykit.AppState
		r.WatchApps(ctx, func(states []*deploykit.AppState) error {
			reported = append(reported, states...)
			return nil
		})
		if len(reported) != 1 {
			t.Errorf("%d reports in an hour of the same refusal, want 1", len(reported))
		}
	})

	testReconciler(t, "LostEventsAreWatchedAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.eventsLost <- struct{}{}
		time.Sleep(2 * r.PollInterval)
		e.become("web", deploykit.ContainerUnhealthy)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppDegraded {
			t.Errorf("phase=%s, want web's change noticed before the next resync", state.Phase)
		}
	})

	testReconciler(t, "EngineAwayIsNoFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("create db", errors.New("connection refused"))
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(2 * r.StartTimeout)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppStarting || state.Problem.Code != deploykit.ProblemNoEngine {
			t.Errorf("state=%+v", state)
		}
		e.refuse("create db", nil)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	testReconciler(t, "WatchSaysAtOnceThatNothingRuns", func(t *testing.T, _ *fakeEngine, r *deploykit.Reconciler) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		errSeen := errors.New("seen")
		if err := r.WatchApps(ctx, func(states []*deploykit.AppState) error {
			if len(states) != 0 {
				t.Errorf("states=%+v, want none", states)
			}
			return errSeen
		}); !errors.Is(err, errSeen) {
			t.Errorf("err=%v, want a first report without waiting for an app", err)
		}
	})

	testReconciler(t, "ErrUnknownWant", func(t *testing.T, _ *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Want = ""
		if err := r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}}); err == nil {
			t.Error("an app that wants nothing was accepted")
		}
	})

	testReconciler(t, "ReadLogsOfOnlyTheChosenService", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		for _, name := range []string{"web", "worker"} {
			e.mustStart(t, app, name)
			e.say(name, "hello")
		}
		var said []string
		err := r.ReadLogs(t.Context(), app.AppID, deploykit.LogFilter{Container: "worker"}, func(line *deploykit.LogLine) error {
			said = append(said, line.Container+" "+line.Text)
			return nil
		})
		if want := []string{"worker hello"}; err != nil || !slices.Equal(said, want) {
			t.Errorf("said=%q err=%v, want %q", said, err, want)
		}
	})
}

func TestReconciler_FollowLogs(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		filter deploykit.LogFilter
		happen func(t *testing.T, e *fakeEngine, app *deploykit.AppSpec)
		want   []string
	}{
		{"OnlyTheChosenService", deploykit.LogFilter{Container: "web"}, func(_ *testing.T, e *fakeEngine, _ *deploykit.AppSpec) {
			e.say("worker", "job done")
			e.say("web", "request")
		}, []string{"web began", "web ready", "web request"}},
		{"GoesOnAfterARestartWithoutRepeating", deploykit.LogFilter{}, func(_ *testing.T, e *fakeEngine, _ *deploykit.AppSpec) {
			e.say("web", "crash")
			time.Sleep(time.Second)
			e.become("web", deploykit.ContainerExited)
			time.Sleep(time.Minute)
			e.startByHand("web", "shop:1")
			e.say("web", "back")
		}, []string{"web began", "web ready", "web crash", "web back"}},
		{"AReplacementFromItsFirstLine", deploykit.LogFilter{Tail: 1}, func(t *testing.T, e *fakeEngine, app *deploykit.AppSpec) {
			e.lose("web")
			e.mustStart(t, newVersion(app, "shop:2"), "web")
			e.say("web", "one", "two")
		}, []string{"web ready", "web one", "web two"}},
	} {
		testReconciler(t, tt.name, func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			e.mustStart(t, app, "web")
			e.mustStart(t, app, "worker")
			e.say("web", "began", "ready")
			var said []string
			followed := make(chan error, 1)
			go func() {
				followed <- r.FollowLogs(t.Context(), app.AppID, tt.filter, func(line *deploykit.LogLine) error {
					said = append(said, line.Container+" "+line.Text)
					return nil
				})
			}()
			time.Sleep(time.Minute)
			tt.happen(t, e, app)
			time.Sleep(time.Minute)
			e.lose("web")
			e.lose("worker")
			if err := <-followed; err != nil {
				t.Errorf("err=%v, want nil once the app has no containers", err)
			}
			if !slices.Equal(said, tt.want) {
				t.Errorf("said=%q, want %q", said, tt.want)
			}
		})
	}
}

func TestReconciler_InterruptedAtEveryStep(t *testing.T) {
	t.Parallel()

	const good, bad, slow = "shop:good", "shop:bad", "shop:slow"
	live := func(image string) []string { return []string{"db postgres:17", "web " + image, "worker " + image} }
	type rollout struct {
		name     string
		versions []string
		want     []string
	}
	rollouts := []rollout{
		{"FirstDeployment", nil, live("shop:1")},
		{"Good", []string{good}, live(good)},
		{"Bad", []string{bad}, live("shop:1")},
		{"BadThenBad", []string{"shop:bad1", "shop:bad2"}, live("shop:1")},
		{"BadThenGood", []string{bad, good}, live(good)},
		{"GoodThenBad", []string{good, bad}, live(good)},
		{"Slow", []string{slow}, []string{"db postgres:17", "web " + slow, "worker shop:1", "worker " + slow}},
		{"SlowThenGood", []string{slow, good}, live(good)},
		{"SlowThenBad", []string{slow, bad}, live("shop:1")},
		{"SameBadTwice", []string{"shop:badworker", "shop:badworker"}, live("shop:1")},
	}
	if raceEnabled {
		rollouts = slices.DeleteFunc(rollouts, func(x rollout) bool { return x.name != "Good" })
	}
	for _, tt := range rollouts {
		for _, by := range []interruption{dockerAway, agentRestart, machineReboot, pruneWhileAway} {
			t.Run(tt.name+"/"+string(by), func(t *testing.T) {
				t.Parallel()
				for step := 1; runInterruptedAt(t, step, by, tt.versions, tt.want); step++ {
				}
			})
		}
	}
}

type interruption string

const (
	dockerAway     interruption = "DockerAway"
	agentRestart   interruption = "AgentRestart"
	machineReboot  interruption = "MachineReboot"
	pruneWhileAway interruption = "PruneWhileAway"
)

func runInterruptedAt(t *testing.T, step int, by interruption, versions, want []string) (interrupted bool) {
	t.Run(fmt.Sprint(step), func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newFakeEngine()
			e.behave("web", "shop:bad", deploykit.ContainerRestarting)
			e.behave("web", "shop:slow", deploykit.ContainerUnhealthy)
			e.behave("web", "shop:bad1", deploykit.ContainerRestarting)
			e.behave("web", "shop:bad2", deploykit.ContainerRestarting)
			e.behave("worker", "shop:badworker", deploykit.ContainerRestarting)
			impatient := func(r *deploykit.Reconciler) { r.StartTimeout = time.Minute }
			r := mustOpenReconciler(t, e, impatient)
			defer func() { r.Close() }()
			settled := 4 * r.StartTimeout

			app := newShop()
			e.goDownAfter(step)
			for _, version := range append([]string{"shop:1"}, versions...) {
				if version != "shop:1" {
					app = newVersion(app, version)
				}
				mustApply(t, r, app)
				select {
				case <-e.wentDown:
				case <-time.After(settled):
					continue
				}
				interrupted = true
				if by == dockerAway {
					time.Sleep(2 * r.StartTimeout)
					e.recover()
				} else {
					r.Close()
					switch by {
					case machineReboot:
						e.stopEverything()
					case pruneWhileAway:
						e.prune()
					}
					e.recover()
					r = mustOpenReconciler(t, e, impatient)
				}
				time.Sleep(settled)
			}
			e.mustHaveKeptTheRules(t)
			if by == pruneWhileAway {
				return
			}
			if app.Container("web").Image == "shop:slow" && by == machineReboot {
				if got := e.imageOf("web"); got != "shop:slow" {
					t.Errorf("web=%s", got)
				}
				return
			}
			e.mustRun(t, want...)
		})
	})
	return interrupted
}

func testReconciler(t *testing.T, name string, test func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler)) {
	t.Run(name, func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e := newFakeEngine()
			r := mustOpenReconciler(t, e)
			defer r.Close()
			test(t, e, r)
		})
	})
}

type engineAndStores interface {
	deploykit.ContainerEngine
	deploykit.AppRecordStore
	deploykit.AppSpecStore
}

func mustOpenReconciler(tb testing.TB, e engineAndStores, configure ...func(*deploykit.Reconciler)) *deploykit.Reconciler {
	tb.Helper()
	r := deploykit.NewReconciler(e, e, e)
	for _, set := range configure {
		set(r)
	}
	if err := r.Open(); err != nil {
		tb.Fatal(err)
	}
	return r
}

func newShop() *deploykit.AppSpec {
	return &deploykit.AppSpec{
		AppID:        newShopID[deploykit.App](),
		DeploymentID: newShopID[deploykit.Deployment](),
		Want:         deploykit.WantRunning,
		Containers: []deploykit.TemplateContainer{
			{
				Name: "web", Image: "shop:1",
				Mounts: []deploykit.TemplateMount{
					{Volume: "uploads", Path: "/uploads"},
					{File: "files/shop.conf", Path: "/etc/shop.conf", ReadOnly: true},
				},
				DependsOn:   []deploykit.TemplateDependency{{Container: "migrate", Condition: deploykit.DependencyCompleted}},
				HealthCheck: &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}},
			},
			{
				Name: "worker", Image: "shop:1",
				DependsOn: []deploykit.TemplateDependency{{Container: "migrate", Condition: deploykit.DependencyCompleted}},
			},
			{
				Name: "migrate", Image: "shop:1", RunOnce: true,
				DependsOn: []deploykit.TemplateDependency{{Container: "db", Condition: deploykit.DependencyHealthy}},
			},
			{
				Name: "db", Image: "postgres:17",
				Mounts:      []deploykit.TemplateMount{{Volume: "db", Path: "/data"}},
				HealthCheck: &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}},
			},
		},
		Files: []deploykit.TemplateFile{{Path: "files/shop.conf", Content: []byte("open")}},
	}
}

func newShopWithoutMigration() *deploykit.AppSpec {
	app := newShop()
	app.Containers = slices.DeleteFunc(app.Containers, func(c deploykit.TemplateContainer) bool { return c.RunOnce })
	for i := range app.Containers {
		app.Containers[i].DependsOn = nil
	}
	return app
}

func newVersion(app *deploykit.AppSpec, image string) *deploykit.AppSpec {
	next := *app
	next.DeploymentID = newShopID[deploykit.Deployment]()
	next.Containers = slices.Clone(app.Containers)
	for i := range next.Containers {
		if strings.HasPrefix(next.Containers[i].Image, "shop:") {
			next.Containers[i].Image = image
		}
	}
	return &next
}

var shopIDs deploykit.IDGenerator

func newShopID[K deploykit.IDKind]() deploykit.ID[K] { return deploykit.NewID[K](&shopIDs, time.Now()) }

func mustApply(tb testing.TB, r *deploykit.Reconciler, apps ...*deploykit.AppSpec) {
	tb.Helper()
	if err := r.Apply(tb.Context(), &deploykit.ServerSpec{Apps: apps}); err != nil {
		tb.Fatal(err)
	}
}

func mustReach(tb testing.TB, r *deploykit.Reconciler, app *deploykit.AppSpec, phase deploykit.AppPhase) *deploykit.AppState {
	tb.Helper()
	return mustReachPhase(tb, r, app.AppID, app.DeploymentID, phase)
}

func mustReachPhase(tb testing.TB, r *deploykit.Reconciler, id deploykit.AppID, deploymentID deploykit.DeploymentID, phase deploykit.AppPhase) *deploykit.AppState {
	tb.Helper()
	ctx, cancel := context.WithTimeout(tb.Context(), time.Hour)
	defer cancel()
	var reached, last *deploykit.AppState
	errReached := errors.New("reached")
	err := r.WatchApps(ctx, func(states []*deploykit.AppState) error {
		for _, s := range states {
			if s.AppID != id {
				continue
			}
			if last = s; s.DeploymentID == deploymentID && s.Phase == phase {
				reached = s
				return errReached
			}
		}
		return nil
	})
	if reached == nil {
		tb.Fatalf("never %s: %v, last %+v", phase, err, last)
	}
	return reached
}

func lastState(tb testing.TB, r *deploykit.Reconciler, id deploykit.AppID) *deploykit.AppState {
	tb.Helper()
	synctest.Wait()
	var last *deploykit.AppState
	errSeen := errors.New("seen")
	r.WatchApps(tb.Context(), func(states []*deploykit.AppState) error {
		for _, s := range states {
			if s.AppID == id {
				last = s
			}
		}
		return errSeen
	})
	return last
}
