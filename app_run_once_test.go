package deploykit_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler_RunOnce(t *testing.T) {
	t.Parallel()

	testReconciler(t, "FailedMigrationFailsAtOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.exitWith("migrate", 3)
		app := newShop()
		mustApply(t, r, app)
		began := time.Now()
		failed := mustReach(t, r, app, deploykit.AppFailed)
		if p := failed.Problem; p.Code != deploykit.ProblemExited || p.Container != "migrate" || *p.ExitCode != 3 {
			t.Errorf("problem=%v", p)
		}
		if waited := time.Since(began); waited >= r.StartTimeout {
			t.Errorf("failed only after %s", waited)
		}
	})

	testReconciler(t, "IsMidTaskOnlyWhileItRuns", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("migrate", "shop:1", deploykit.ContainerRunning)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		if state := lastState(t, r, app.AppID); !state.IsMidTask() {
			t.Errorf("state=%+v, want mid task while its migration runs", state)
		}
		e.finishRunOnce("migrate")
		if state := mustReach(t, r, app, deploykit.AppRunning); state.IsMidTask() {
			t.Errorf("state=%+v, want no task once the migration ended", state)
		}
	})

	testReconciler(t, "FinishedMigrationNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		e.prune()
		e.clearLog()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		if logged := e.logged(); slices.Contains(logged, "start migrate") {
			t.Errorf("logged=%q", logged)
		}
	})

	testReconciler(t, "MigrationPrunedDuringRolloutNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("web", "shop:1", deploykit.ContainerStarting)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.prune()
		e.clearLog()
		time.Sleep(time.Minute)
		e.become("web", deploykit.ContainerHealthy)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustHaveLogged(t)
	})

	testReconciler(t, "GoingBackAfterPruneRunsNoOldMigration", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("worker", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.prune()
		e.clearLog()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		if logged := e.logged(); slices.Contains(logged, "start migrate") {
			t.Errorf("logged=%q", logged)
		}
	})

	testReconciler(t, "StopDuringMigrationFailsTheNextStart", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("migrate", "shop:1", deploykit.ContainerRunning)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		mustApply(t, r, app)
		if p := mustReach(t, r, app, deploykit.AppFailed).Problem; p.Code != deploykit.ProblemExited || p.Container != "migrate" {
			t.Errorf("problem=%v", p)
		}
	})

	testReconciler(t, "HalfFinishedMigrationNeverRunsAgainAfterPrune", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("migrate", "shop:1", deploykit.ContainerRunning)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		e.prune()
		e.clearLog()
		mustApply(t, r, app)
		if p := mustReach(t, r, app, deploykit.AppFailed).Problem; p.Code != deploykit.ProblemContainerGone || p.Container != "migrate" {
			t.Errorf("problem=%v", p)
		}
		time.Sleep(time.Hour)
		if logged := e.logged(); slices.Contains(logged, "start migrate") {
			t.Errorf("logged=%q", logged)
		}
	})

	testReconciler(t, "MigrationPrunedOnFullDiskNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("migrate", "shop:1", deploykit.ContainerRunning)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.refuseRecords(true)
		e.finishRunOnce("migrate")
		time.Sleep(time.Minute)
		e.prune()
		e.refuseRecords(false)
		e.clearLog()
		mustReach(t, r, app, deploykit.AppRunning)
		if logged := e.logged(); slices.Contains(logged, "start migrate") {
			t.Errorf("logged=%q", logged)
		}
	})

	testReconciler(t, "MigrationWaitsUntilItsStartIsSaved", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuseRecords(true)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(2 * r.StartTimeout)
		if logged := e.logged(); slices.Contains(logged, "start migrate") {
			t.Errorf("logged=%q", logged)
		}
		if p := lastState(t, r, app.AppID).Problem; p == nil || p.Code != deploykit.ProblemNoRecord {
			t.Errorf("problem=%v", p)
		}
		e.refuseRecords(false)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	testReconciler(t, "MigrationGoneBeforeItsStartIsMadeAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("start migrate", &deploykit.AppProblem{Code: deploykit.ProblemContainerGone})
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.lose("migrate")
		e.refuse("start migrate", nil)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	testReconciler(t, "RunOnceEndedAfterFailureNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Containers = append(app.Containers, deploykit.TemplateContainer{Name: "seed", Image: "shop:1", RunOnce: true})
		e.behave("seed", "shop:1", deploykit.ContainerRunning)
		e.behave("web", "shop:1", deploykit.ContainerUnhealthy)
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppFailed)
		e.finishRunOnce("seed")
		time.Sleep(time.Hour)
		e.prune()
		e.become("web", deploykit.ContainerHealthy)
		time.Sleep(time.Hour)
		if s := lastState(t, r, app.AppID); s.Phase != deploykit.AppRunning {
			t.Errorf("everything runs, phase=%s", s.Phase)
		}
		e.clearLog()
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		if logged := e.logged(); slices.Contains(logged, "start seed") {
			t.Errorf("seed ran twice: %s", strings.Join(logged, ", "))
		}
	})

	testReconciler(t, "NextDeploymentStopsRunningMigration", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		e.behave("migrate", "shop:1", deploykit.ContainerRunning)
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.clearLog()
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		logged := e.logged()
		if stop, gone := slices.Index(logged, "stop migrate"), slices.Index(logged, "delete migrate"); stop < 0 || stop > gone {
			t.Errorf("logged=%q, want the migration stopped before it is deleted", logged)
		}
	})

	testReconciler(t, "LongMigrationIsNoTimeout", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("migrate", "shop:2", deploykit.ContainerRunning)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:17", "migrate shop:2", "web shop:1", "worker shop:1")
		e.finishRunOnce("migrate")
		mustReach(t, r, next, deploykit.AppRunning)
	})

	testReconciler(t, "LongMigrationOfRetryIsNoTimeout", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("worker", "shop:2", deploykit.ContainerRestarting)
		first := newVersion(app, "shop:2")
		mustApply(t, r, first)
		mustReach(t, r, first, deploykit.AppFailed)
		time.Sleep(time.Minute)

		e.behave("worker", "shop:2", deploykit.ContainerRunning)
		e.behave("migrate", "shop:2", deploykit.ContainerRunning)
		retry := newVersion(first, "shop:2")
		mustApply(t, r, retry)
		time.Sleep(time.Hour)
		if !e.runs("migrate") {
			t.Errorf("the migration was stopped, state=%+v", lastState(t, r, app.AppID))
		}
		e.finishRunOnce("migrate")
		mustReach(t, r, retry, deploykit.AppRunning)
	})

	testReconciler(t, "LiveAppNeverRunsItsMigrationAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		e.lose("migrate")
		time.Sleep(time.Hour)
		e.mustHaveLogged(t)
		e.lose("web")
		time.Sleep(time.Hour)
		e.mustHaveLogged(t, "pull shop:1", "create web", "start web")
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppRunning {
			t.Errorf("state=%+v", state)
		}
	})
}
