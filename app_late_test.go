package deploykit_test

import (
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler_SlowVersion(t *testing.T) {
	t.Parallel()

	slowUpgrade := func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) *deploykit.AppSpec {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("db", "postgres:18", deploykit.ContainerUnhealthy)
		next := newVersion(app, "shop:2")
		next.Container("db").Image = "postgres:18"
		mustApply(t, r, next)
		if p := mustReach(t, r, next, deploykit.AppFailed).Problem; p.Code != deploykit.ProblemUnhealthy || p.Container != "db" {
			t.Errorf("problem=%v", p)
		}
		time.Sleep(time.Hour)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppFailed || len(state.WentBackTo) > 0 {
			t.Errorf("state=%+v", state)
		}
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
		return next
	}

	testReconciler(t, "SlowOnItsVolumeGoesLiveLater", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		e.become("db", deploykit.ContainerHealthy)
		mustReach(t, r, next, deploykit.AppRunning)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:18", "web shop:2", "worker shop:2")
	})

	testReconciler(t, "SlowOnItsVolumeGoesBackOnceItCrashes", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.become("db", deploykit.ContainerRestarting)
		time.Sleep(5 * time.Second)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "SlowOnItsVolumeStaysAfterRestart", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		r.Close()
		r = mustOpenReconciler(t, e)
		defer r.Close()
		mustApply(t, r, next)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
		if state := lastState(t, r, next.AppID); state.Phase != deploykit.AppFailed {
			t.Errorf("state=%+v", state)
		}
		e.become("db", deploykit.ContainerHealthy)
		mustReach(t, r, next, deploykit.AppRunning)
	})

	testReconciler(t, "SlowOnItsVolumeTimesOutTheRest", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		e.behave("worker", "shop:2", deploykit.ContainerRestarting)
		e.become("db", deploykit.ContainerHealthy)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		if state := lastState(t, r, next.AppID); state.Phase != deploykit.AppFailed || len(state.WentBackTo) != 3 {
			t.Errorf("state=%+v", state)
		}
	})

	testReconciler(t, "SlowWithoutAVolumeGoesBack", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("worker", "shop:2", deploykit.ContainerStarting)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "FinishedMigrationOnASlowVolumeIsNoCrash", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Container("migrate").Mounts = []deploykit.TemplateMount{{Volume: "uploads", Path: "/uploads"}}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:2", "worker shop:1", "worker shop:2")
	})

	testReconciler(t, "SlowOnItsVolumeSurvivesPrune", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.prune()
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "SlowOnItsVolumeOutlivesACrashBesideIt", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Container("worker").Mounts = []deploykit.TemplateMount{{Volume: "uploads", Path: "/uploads"}}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		time.Sleep(5 * time.Second)
		e.restartOnce("worker")
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:2", "worker shop:2")
	})

	testReconciler(t, "SlowOnItsVolumeSurvivesAFailedPull", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.clearLog()
		e.refuse("pull shop:2", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		time.Sleep(15 * time.Second)
		e.refuse("pull shop:2", nil)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "SlowOnItsVolumeKeepsTheRestUpAfterStop", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		stopped := *next
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, next, deploykit.AppStopped)
		mustApply(t, r, next)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "OldContainerStaysDownWhileItsVolumeIsInUse", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("worker", "shop:2", deploykit.ContainerStarting)
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		second := newVersion(app, "shop:2")
		mustApply(t, r, second)
		mustReach(t, r, second, deploykit.AppFailed)
		again := newVersion(second, "shop:2")
		mustApply(t, r, again)
		time.Sleep(time.Minute)
		e.behave("db", "postgres:18", deploykit.ContainerStarting)
		third := newVersion(second, "shop:3")
		third.Container("db").Image = "postgres:18"
		mustApply(t, r, third)
		mustReach(t, r, third, deploykit.AppFailed)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:2", "worker shop:1", "worker shop:2")
	})

	testReconciler(t, "SlowVersionSentAgainStartsOver", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("db", "postgres:18", deploykit.ContainerUnhealthy)
		next := newVersion(app, "shop:2")
		next.Container("db").Image = "postgres:18"
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		e.behave("db", "postgres:18", deploykit.ContainerStarting)
		mustApply(t, r, next)
		time.Sleep(2 * time.Second)
		if s := lastState(t, r, app.AppID); s.Phase != deploykit.AppStarting {
			t.Errorf("phase=%s after 2 seconds", s.Phase)
		}
	})

	testReconciler(t, "SlowOnItsVolumeKeepsTheRestUp", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.become("web", deploykit.ContainerExited)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "FinishedUpgradeOutlivesACrashBesideIt", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		slowUpgrade(t, e, r)
		e.become("db", deploykit.ContainerHealthy)
		time.Sleep(20 * time.Second)
		e.restartOnce("web")
		e.restartOnce("db")
		time.Sleep(20 * time.Second)
		e.become("web", deploykit.ContainerHealthy)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:18", "web shop:2", "worker shop:2")
	})

	slowDatabaseBesideUnchangedWeb := func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler, dependsOn []deploykit.TemplateDependency) *deploykit.AppSpec {
		app := newShop()
		app.Containers = []deploykit.TemplateContainer{*app.Container("web"), *app.Container("db")}
		app.Containers[0].DependsOn = dependsOn
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("db", "postgres:18", deploykit.ContainerStarting)
		next := newVersion(app, "shop:1")
		next.Container("db").Image = "postgres:18"
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		return next
	}
	healthyDatabase := []deploykit.TemplateDependency{{Container: "db", Condition: deploykit.DependencyHealthy}}

	testReconciler(t, "UnchangedServiceKilledBesideASlowOneIsStartedAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowDatabaseBesideUnchangedWeb(t, e, r, healthyDatabase)
		e.become("web", deploykit.ContainerExited)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1")
	})

	testReconciler(t, "UnchangedServiceStartsAgainBesideASlowOneAfterStop", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowDatabaseBesideUnchangedWeb(t, e, r, healthyDatabase)
		stopped := *next
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, next, deploykit.AppStopped)
		mustApply(t, r, next)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1")
	})

	testReconciler(t, "RefusedStartOfAnUnchangedServiceStopsNoSlowOne", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowDatabaseBesideUnchangedWeb(t, e, r, nil)
		e.refuse("start web", &deploykit.AppProblem{Code: deploykit.ProblemPortTaken})
		e.become("web", deploykit.ContainerExited)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18")
	})
}
