package deploykit_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler_Rollout(t *testing.T) {
	t.Parallel()

	testReconciler(t, "StartsInDependencyOrder", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustHaveLogged(t,
			"pull postgres:17", "pull shop:1",
			"create db", "start db", "create migrate", "start migrate", "create web", "start web", "create worker", "start worker",
		)
	})

	testReconciler(t, "KeepsUnchangedContainers", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()

		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
		e.mustHaveLogged(t,
			"pull shop:2",
			"create migrate", "start migrate",
			"create web", "stop web", "start web",
			"create worker", "start worker", "stop worker",
			"delete migrate", "delete web", "delete worker",
		)
	})

	testReconciler(t, "RefusedImageStopsNothing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		e.refuse("pull shop:2", &deploykit.AppProblem{Code: deploykit.ProblemImageNotFound})
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		if failed := mustReach(t, r, next, deploykit.AppFailed); failed.Problem.Code != deploykit.ProblemImageNotFound {
			t.Errorf("problem=%v", failed.Problem)
		}
		if logged := e.logged(); slices.ContainsFunc(logged, func(s string) bool { return strings.HasPrefix(s, "stop ") }) {
			t.Errorf("logged=%v", logged)
		}
	})

	testReconciler(t, "ContainerGoneBeforeItsStartIsMadeAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("start web", &deploykit.AppProblem{Code: deploykit.ProblemContainerGone})
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppStarting {
			t.Errorf("state=%+v", state)
		}
		e.lose("web")
		e.refuse("start web", nil)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	testReconciler(t, "UnhealthyDependencyFailsAtOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("db", "postgres:17", deploykit.ContainerUnhealthy)
		app := newShop()
		mustApply(t, r, app)
		if p := mustReach(t, r, app, deploykit.AppFailed).Problem; p.Code != deploykit.ProblemUnhealthy || p.Container != "db" {
			t.Errorf("problem=%v", p)
		}
	})

	testReconciler(t, "LongRunOnceHidesNoBrokenService", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("indexer", "shop:2", deploykit.ContainerRunning)
		e.behave("web", "shop:2", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:2")
		next.Containers = append(next.Containers, deploykit.TemplateContainer{Name: "indexer", Image: "shop:2", RunOnce: true})
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "PullIsTriedAgainWithNothingToGoBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		e.prune()
		e.clearLog()
		e.refuse("pull shop:1", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		mustApply(t, r, app)
		time.Sleep(15 * time.Second)
		e.refuse("pull shop:1", nil)
		time.Sleep(24 * time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "OldServiceFreesItsPortFirst", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Ports = []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostPort: 8080}}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		next := newVersion(app, "shop:2")
		next.Containers = append([]deploykit.TemplateContainer{{Name: "proxy", Image: "nginx"}}, next.Containers...)
		next.Ports = []deploykit.PortSpec{{Container: "proxy", Port: 80, Protocol: deploykit.ProtocolTCP, HostPort: 8080}}
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
		e.mustRun(t, "db postgres:17", "proxy nginx", "web shop:2", "worker shop:2")
	})

	testReconciler(t, "RefusedCreateStopsNothing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.refuse("create web", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		e.clearLog()
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		if logged := e.logged(); slices.Contains(logged, "stop web") {
			t.Errorf("logged=%q, want web never stopped", logged)
		}
	})

	testReconciler(t, "OldServiceFreesItsVolumeFirst", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		next := newVersion(app, "shop:2")
		next.Containers[0].Mounts = nil
		next.Containers = append([]deploykit.TemplateContainer{{Name: "files", Image: "files:1", Mounts: app.Containers[0].Mounts}}, next.Containers...)
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
		logged := e.logged()
		if stop, start := slices.Index(logged, "stop web"), slices.Index(logged, "start files"); stop < 0 || stop > start {
			t.Errorf("logged=%q, want web to let go of its volume first", logged)
		}
	})

	testReconciler(t, "PullIsTriedAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("pull shop:1", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppPulling || state.Problem.Code != deploykit.ProblemPullFailed {
			t.Errorf("state=%+v", state)
		}
		e.refuse("pull shop:1", nil)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	testReconciler(t, "ErrPullKeepsFailing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("pull shop:1", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppFailed)
	})

	testReconciler(t, "RemovedServiceStaysUpUntilTheNewVersionIsLive", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("db", "postgres:18", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:2")
		next.Container("db").Image = "postgres:18"
		next.Containers = slices.DeleteFunc(next.Containers, func(c deploykit.TemplateContainer) bool { return c.Name == "worker" })
		e.clearLog()
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		if logged := e.logged(); slices.Contains(logged, "stop worker") {
			t.Errorf("logged=%q, want worker never stopped", logged)
		}
	})

	testReconciler(t, "StartedDependencyIsWaitedFor", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Containers = []deploykit.TemplateContainer{
			{Name: "web", Image: "shop:1", DependsOn: []deploykit.TemplateDependency{{Container: "cache", Condition: deploykit.DependencyStarted}}},
			{Name: "cache", Image: "cache:1", HealthCheck: &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}}},
		}
		e.behave("cache", "cache:1", deploykit.ContainerStarting)
		e.refuse("start cache", errors.New("connection refused"))
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		if e.runs("web") {
			t.Error("web started before what it depends on")
		}
		e.refuse("start cache", nil)
		time.Sleep(2 * r.PollInterval)
		e.mustRun(t, "cache cache:1", "web shop:1")
	})

	for name, mount := range map[string]deploykit.TemplateMount{
		"File":           {File: "files/shop.conf", Path: "/etc/shop.conf", ReadOnly: true},
		"ReadOnlyVolume": {Volume: "uploads", Path: "/uploads", ReadOnly: true},
	} {
		testReconciler(t, "NewVersionThatOnlyReadsStartsBeforeTheOldStops/"+name, func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			app.Container("worker").Mounts = []deploykit.TemplateMount{mount}
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)
			e.clearLog()
			next := newVersion(app, "shop:2")
			mustApply(t, r, next)
			mustReach(t, r, next, deploykit.AppRunning)
			logged := e.logged()
			if start, stop := slices.Index(logged, "start worker"), slices.Index(logged, "stop worker"); start < 0 || start > stop {
				t.Errorf("logged=%q, want the new worker started before the old one stops", logged)
			}
		})
	}

	testReconciler(t, "GoodVersionAfterAFailedOneHasItsOwnTime", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Containers = []deploykit.TemplateContainer{{Name: "web", Image: "shop:bad"}}
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppFailed)
		good := newVersion(app, "shop:good")
		mustApply(t, r, good)
		time.Sleep(2 * r.MinUptime)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppRunning {
			t.Errorf("state=%+v", state)
		}
	})
}

type slowPullEngine struct {
	*fakeEngine
	pulls int
}

func (e *slowPullEngine) PullImage(ctx context.Context, _ string) error {
	e.pulls++
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Hour):
		return nil
	}
}

func TestReconciler_SlowPull(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]func(*testing.T, *slowPullEngine, *deploykit.Reconciler, *deploykit.AppSpec){
		"SameSpecSentAgainInterruptsNothing": func(t *testing.T, e *slowPullEngine, r *deploykit.Reconciler, app *deploykit.AppSpec) {
			for range 20 {
				same := *app
				mustApply(t, r, &same)
				time.Sleep(5 * time.Minute)
			}
			if state := lastState(t, r, app.AppID); e.pulls != 1 || state.Phase != deploykit.AppRunning {
				t.Errorf("pulls=%d state=%+v, want the first one left to finish", e.pulls, state)
			}
		},
		"StopInterruptsIt": func(t *testing.T, _ *slowPullEngine, r *deploykit.Reconciler, app *deploykit.AppSpec) {
			stopped := *app
			stopped.Want = deploykit.WantStopped
			mustApply(t, r, &stopped)
			if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppStopped {
				t.Errorf("phase=%s, want the app stopped without waiting for the pull", state.Phase)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				e := &slowPullEngine{fakeEngine: newFakeEngine()}
				r := mustOpenReconciler(t, e)
				defer r.Close()
				app := newShop()
				app.Containers = []deploykit.TemplateContainer{{Name: "web", Image: "shop:1"}}
				mustApply(t, r, app)
				time.Sleep(time.Minute)
				test(t, e, r, app)
			})
		})
	}
}
