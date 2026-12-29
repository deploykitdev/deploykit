package deploykit_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler_GoesBack(t *testing.T) {
	t.Parallel()

	testReconciler(t, "FallsBackOnFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)

		e.behave("web", "shop:2", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		failed := mustReach(t, r, next, deploykit.AppFailed)
		if failed.Problem.Code != deploykit.ProblemTimedOut || failed.Problem.Container != "web" {
			t.Errorf("problem=%v", failed.Problem)
		}
		synctest.Wait()
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")

		e.clearLog()
		time.Sleep(time.Hour)
		if logged := e.logged(); slices.ContainsFunc(logged, func(s string) bool { return !strings.HasPrefix(s, "start ") }) {
			t.Errorf("a failed deployment was tried again: %v", logged)
		}
		if !e.has("web", "shop:2") {
			t.Error("the failed container is gone, and its logs with it")
		}

		mustApply(t, r, app)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "FallsBackPastReplacedRollout", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)

		e.behave("web", "shop:2", deploykit.ContainerRestarting)
		e.behave("web", "shop:3", deploykit.ContainerRestarting)
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		third := newVersion(app, "shop:3")
		mustApply(t, r, third)
		mustReach(t, r, third, deploykit.AppFailed)
		synctest.Wait()
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		if e.has("web", "shop:2") {
			t.Error("the replaced deployment left a container")
		}
	})

	testReconciler(t, "ReturnsToLiveWhenCancelled", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		if e.has("web", "shop:2") {
			t.Error("the cancelled deployment left a container")
		}
	})

	testReconciler(t, "RecoversAfterFirstFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("web", "shop:1", deploykit.ContainerUnhealthy)
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppFailed)
		if !e.runs("db") {
			t.Error("with nothing to go back to, the app was stopped")
		}
		e.become("web", deploykit.ContainerHealthy)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	testReconciler(t, "UnchangedServicesThatRecoverMakeAFailedDeploymentLive", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.become("web", deploykit.ContainerUnhealthy)
		next := newVersion(app, "shop:1")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.become("web", deploykit.ContainerHealthy)
		mustReach(t, r, next, deploykit.AppRunning)
	})

	testReconciler(t, "KeepsRunningWhatItFellBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		for _, name := range []string{"db", "web", "worker"} {
			e.become(name, deploykit.ContainerExited)
			time.Sleep(2 * r.ResyncInterval)
			e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		}
	})

	testReconciler(t, "ErrPullWithTheGoodVersionDownGoesBackAtOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		e.refuse("pull shop:3", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		mustApply(t, r, newVersion(app, "shop:3"))
		time.Sleep(5 * time.Second)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "ReportsAMissingContainerItWentBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		time.Sleep(time.Minute)
		e.prune()
		time.Sleep(time.Hour)
		if !slices.ContainsFunc(lastState(t, r, app.AppID).WentBackTo, func(c deploykit.ContainerState) bool { return c.Name == "web" && !c.Ready }) {
			t.Error("web is down and WentBackTo doesn't say so")
		}
	})

	testReconciler(t, "GoesBackPastARefusedStart", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Container("worker").Mounts = []deploykit.TemplateMount{{Volume: "jobs", Path: "/jobs"}}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("worker", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		time.Sleep(time.Minute)
		e.refuse("start web", &deploykit.AppProblem{Code: deploykit.ProblemPortTaken})
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:17", "worker shop:1")
		if s := lastState(t, r, app.AppID); s.Phase != deploykit.AppFailed {
			t.Errorf("phase=%s an hour after the deployment failed", s.Phase)
		}
	})

	testReconciler(t, "ReportsWhatItWentBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(2 * r.MinUptime)
		serving := func() map[string]bool {
			ready := map[string]bool{}
			for _, c := range lastState(t, r, app.AppID).WentBackTo {
				ready[c.Name] = c.Ready
			}
			return ready
		}
		if got, want := serving(), map[string]bool{"db": true, "web": true, "worker": true}; !maps.Equal(got, want) {
			t.Errorf("serving=%v, want %v", got, want)
		}
		e.become("web", deploykit.ContainerUnhealthy)
		time.Sleep(time.Minute)
		if got, want := serving(), map[string]bool{"db": true, "web": false, "worker": true}; !maps.Equal(got, want) {
			t.Errorf("serving=%v, want %v", got, want)
		}
	})

	testReconciler(t, "GoesBackAfterStopDuringDeployment", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		time.Sleep(time.Minute)
		stopped := *next
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, next, deploykit.AppStopped)
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "GoingBackByHandStopsTheFailedVersion", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.startByHand("worker", "shop:bad")
		time.Sleep(2 * r.ResyncInterval)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		if !e.has("web", "shop:bad") {
			t.Error("the failed version's containers are gone, and their logs with them")
		}
	})

	testReconciler(t, "CrashSoonAfterStartGoesBack", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Containers[0].HealthCheck = nil
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		time.Sleep(3 * time.Second)
		e.behave("web", "shop:2", deploykit.ContainerRestarting)
		e.become("web", deploykit.ContainerRestarting)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})
}
