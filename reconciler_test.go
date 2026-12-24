package deploykit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler(t *testing.T) {
	t.Parallel()

	run := func(name string, test func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler)) {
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

	run("StartsInDependencyOrder", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustHaveDone(t,
			"pull postgres:17", "pull shop:1",
			"create db", "start db", "create migrate", "start migrate", "create web", "start web", "create worker", "start worker",
		)
	})

	run("EmptySpecChangesNothing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.forgetDone()
		mustApply(t, r)
		time.Sleep(time.Hour)
		e.mustHaveDone(t)
	})

	run("KeepsUnchangedContainers", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.forgetDone()

		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
		e.mustHaveDone(t,
			"pull shop:2",
			"create migrate", "start migrate",
			"create web", "stop web", "start web",
			"create worker", "start worker", "stop worker",
			"delete migrate", "delete web", "delete worker",
		)
	})

	run("FallsBackOnFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

		e.forgetDone()
		time.Sleep(time.Hour)
		if done := e.done(); slices.ContainsFunc(done, func(s string) bool { return !strings.HasPrefix(s, "start ") }) {
			t.Errorf("a failed deployment was tried again: %v", done)
		}
		if !e.has("web", "shop:2") {
			t.Error("the failed container is gone, and its logs with it")
		}

		mustApply(t, r, app)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	run("FallsBackPastReplacedRollout", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("ReturnsToLiveWhenCancelled", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("RefusedImageStopsNothing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.forgetDone()
		e.refuse("pull shop:2", &deploykit.AppProblem{Code: deploykit.ProblemImageNotFound})
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		if failed := mustReach(t, r, next, deploykit.AppFailed); failed.Problem.Code != deploykit.ProblemImageNotFound {
			t.Errorf("problem=%v", failed.Problem)
		}
		if done := e.done(); slices.ContainsFunc(done, func(s string) bool { return strings.HasPrefix(s, "stop ") }) {
			t.Errorf("done=%v", done)
		}
	})

	run("FailedMigrationFailsAtOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("UnhealthyDependencyFailsAtOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("db", "postgres:17", deploykit.ContainerUnhealthy)
		app := newShop()
		mustApply(t, r, app)
		if p := mustReach(t, r, app, deploykit.AppFailed).Problem; p.Code != deploykit.ProblemUnhealthy || p.Container != "db" {
			t.Errorf("problem=%v", p)
		}
	})

	run("RecoversAfterFirstFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("LiveAppDegradesWithoutFailing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("RepairsMissingContainer", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.lose("web")
		time.Sleep(2 * r.ResyncInterval)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	run("KeepsRunningWhatItFellBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("FinishedMigrationNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		e.prune()
		e.forgetDone()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		if done := e.done(); slices.Contains(done, "start migrate") {
			t.Errorf("done=%q", done)
		}
	})

	run("MigrationPrunedDuringRolloutNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.behave("web", "shop:1", deploykit.ContainerStarting)
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.prune()
		e.forgetDone()
		time.Sleep(time.Minute)
		e.become("web", deploykit.ContainerHealthy)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustHaveDone(t)
	})

	run("GoingBackAfterPruneRunsNoOldMigration", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("worker", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.prune()
		e.forgetDone()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		if done := e.done(); slices.Contains(done, "start migrate") {
			t.Errorf("done=%q", done)
		}
	})

	run("StopDuringMigrationFailsTheNextStart", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("LongRunOnceHidesNoBrokenService", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("ErrPullWithTheGoodVersionDownGoesBackAtOnce", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("SlowOnItsVolumeGoesLiveLater", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		e.become("db", deploykit.ContainerHealthy)
		mustReach(t, r, next, deploykit.AppRunning)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:18", "web shop:2", "worker shop:2")
	})

	run("SlowOnItsVolumeGoesBackOnceItCrashes", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.become("db", deploykit.ContainerRestarting)
		time.Sleep(5 * time.Second)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	run("SlowOnItsVolumeStaysAfterRestart", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("SlowOnItsVolumeTimesOutTheRest", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		e.behave("worker", "shop:2", deploykit.ContainerRestarting)
		e.become("db", deploykit.ContainerHealthy)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		if state := lastState(t, r, next.AppID); state.Phase != deploykit.AppFailed || len(state.WentBackTo) != 3 {
			t.Errorf("state=%+v", state)
		}
	})

	run("SlowWithoutAVolumeGoesBack", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("FinishedMigrationOnASlowVolumeIsNoCrash", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("SlowOnItsVolumeSurvivesPrune", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.prune()
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	run("SlowOnItsVolumeOutlivesACrashBesideIt", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("SlowOnItsVolumeSurvivesAFailedPull", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.forgetDone()
		e.refuse("pull shop:2", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		time.Sleep(15 * time.Second)
		e.refuse("pull shop:2", nil)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	run("PullIsTriedAgainWithNothingToGoBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		e.prune()
		e.forgetDone()
		e.refuse("pull shop:1", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		mustApply(t, r, app)
		time.Sleep(15 * time.Second)
		e.refuse("pull shop:1", nil)
		time.Sleep(24 * time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	run("UnsavedFailureIsSavedLater", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Containers = slices.DeleteFunc(app.Containers, func(c deploykit.TemplateContainer) bool { return c.RunOnce })
		for i := range app.Containers {
			app.Containers[i].DependsOn = nil
		}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		e.fillDisk(true)
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.fillDisk(false)
		time.Sleep(24 * time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		e.forgetDone()
		r.Close()
		r2 := mustOpenReconciler(t, e)
		defer r2.Close()
		mustApply(t, r2, next)
		time.Sleep(time.Minute)
		e.mustHaveDone(t)
	})

	run("ReportsAMissingContainerItWentBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("GoesBackPastARefusedStart", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("RunOnceEndedAfterFailureNeverRunsAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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
		e.forgetDone()
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		if done := e.done(); slices.Contains(done, "start seed") {
			t.Errorf("seed ran twice: %s", strings.Join(done, ", "))
		}
	})

	run("SlowOnItsVolumeKeepsTheRestUpAfterStop", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		next := slowUpgrade(t, e, r)
		stopped := *next
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, next, deploykit.AppStopped)
		mustApply(t, r, next)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	run("SlowOnItsVolumeLeavesNewerContainersAlone", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("SlowVersionSentAgainStartsOver", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("SlowOnItsVolumeKeepsTheRestUp", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		slowUpgrade(t, e, r)
		e.become("web", deploykit.ContainerExited)
		time.Sleep(time.Hour)
		e.mustRun(t, "db postgres:18", "web shop:1", "worker shop:1")
	})

	run("FinishedUpgradeOutlivesACrashBesideIt", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("ReportsWhatItWentBackTo", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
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

	run("GoesBackAfterStopDuringDeployment", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("MovesPort", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("GoingBackByHandStopsTheFailedVersion", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("RefusedCreateStopsNothing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.refuse("create web", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		e.forgetDone()
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		if done := e.done(); slices.Contains(done, "stop web") {
			t.Errorf("done=%q, want web never stopped", done)
		}
	})

	run("NextDeploymentStopsRunningMigration", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		e.behave("migrate", "shop:1", deploykit.ContainerRunning)
		mustApply(t, r, app)
		time.Sleep(time.Minute)
		e.forgetDone()
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		done := e.done()
		if stop, gone := slices.Index(done, "stop migrate"), slices.Index(done, "delete migrate"); stop < 0 || stop > gone {
			t.Errorf("done=%q, want the migration stopped before it is deleted", done)
		}
	})

	run("LongMigrationIsNoTimeout", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("ErrRecordUnreadable", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		e.records[app.AppID] = []byte("{")
		mustApply(t, r, app)
		time.Sleep(time.Hour)
		e.mustHaveDone(t)
		if state := lastState(t, r, app.AppID); state.Problem == nil || state.Problem.Code != deploykit.ProblemNoRecord {
			t.Errorf("state=%+v", state)
		}
		mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
		mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
	})

	run("MovesVolume", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.forgetDone()
		next := newVersion(app, "shop:2")
		next.Containers[0].Mounts = nil
		next.Containers = append([]deploykit.TemplateContainer{{Name: "files", Image: "files:1", Mounts: app.Containers[0].Mounts}}, next.Containers...)
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
		done := e.done()
		if stop, start := slices.Index(done, "stop web"), slices.Index(done, "start files"); stop < 0 || stop > start {
			t.Errorf("done=%q, want web to let go of its volume first", done)
		}
	})

	run("LiveAppNeverRunsItsMigrationAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.forgetDone()
		e.lose("migrate")
		time.Sleep(time.Hour)
		e.mustHaveDone(t)
		e.lose("web")
		time.Sleep(time.Hour)
		e.mustHaveDone(t, "pull shop:1", "create web", "start web")
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppRunning {
			t.Errorf("state=%+v", state)
		}
	})

	run("CrashSoonAfterStartGoesBack", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("PullIsTriedAgain", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	run("ErrPullKeepsFailing", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("pull shop:1", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppFailed)
	})

	run("StopKeepsContainers", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.forgetDone()
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		if done := e.done(); len(done) != 3 || done[2] != "stop db" {
			t.Errorf("done=%v, want the database stopped last", done)
		}

		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	for _, deleteVolumes := range []bool{false, true} {
		run(fmt.Sprintf("Remove/DeleteVolumes=%t", deleteVolumes), func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)
			e.forgetDone()
			mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved, DeleteVolumes: deleteVolumes})
			mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
			want := []string{
				"stop db", "stop web", "stop worker",
				"delete db", "delete migrate", "delete web", "delete worker", "delete network",
			}
			if deleteVolumes {
				want = append(want, "delete volumes")
			}
			e.mustHaveDone(t, want...)
		})
	}

	run("EngineAwayIsNoFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		e.refuse("create db", errors.New("connection refused"))
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Hour)
		if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppStarting || state.Problem.Code != deploykit.ProblemNoEngine {
			t.Errorf("state=%+v", state)
		}
		e.refuse("create db", nil)
		mustReach(t, r, app, deploykit.AppRunning)
	})

	run("ErrUnknownWant", func(t *testing.T, _ *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Want = ""
		if err := r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}}); err == nil {
			t.Error("an app that wants nothing was accepted")
		}
	})
}

func TestReconciler_RemembersAfterRestart(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		web   deploykit.ContainerStatus
		image string
		want  deploykit.AppPhase
	}{
		{"FailedDeploymentIsNotTriedAgain", deploykit.ContainerHealthy, "shop:bad", deploykit.AppFailed},
		{"LiveAppIsDegradedNotFailed", deploykit.ContainerUnhealthy, "shop:2", deploykit.AppDegraded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				e := newFakeEngine()
				e.behave("web", "shop:bad", deploykit.ContainerRestarting)
				r := mustOpenReconciler(t, e)
				first := newShop()
				mustApply(t, r, first)
				mustReach(t, r, first, deploykit.AppRunning)
				app := newVersion(first, tt.image)
				mustApply(t, r, app)
				time.Sleep(20 * time.Minute)
				e.become("web", tt.web)
				r.Close()
				e.forgetDone()

				r = mustOpenReconciler(t, e)
				defer r.Close()
				mustApply(t, r, app)
				time.Sleep(20 * time.Minute)
				if state := lastState(t, r, app.AppID); state.Phase != tt.want {
					t.Errorf("state=%+v, want %s", state, tt.want)
				}
				e.mustHaveDone(t)
			})
		})
	}
}

func mustOpenReconciler(tb testing.TB, e *fakeEngine) *deploykit.Reconciler {
	tb.Helper()
	r := deploykit.NewReconciler(e, e)
	if err := r.Open(); err != nil {
		tb.Fatal(err)
	}
	return r
}

func TestReconciler_InterruptedAtEveryStep(t *testing.T) {
	t.Parallel()

	const good, bad, slow = "shop:good", "shop:bad", "shop:slow"
	live := func(image string) []string { return []string{"db postgres:17", "web " + image, "worker " + image} }
	for _, tt := range []struct {
		name     string
		versions []string
		want     []string
	}{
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
	} {
		for _, by := range []interruption{dockerAway, agentRestart, machineReboot} {
			t.Run(tt.name+"/"+string(by), func(t *testing.T) {
				t.Parallel()
				for step := 1; interruptedAt(t, step, by, tt.versions, tt.want); step++ {
				}
			})
		}
	}
}

func TestReconciler_GoesBackAfterUnsavedRecord(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		e := newFakeEngine()
		e.behave("worker", "shop:bad", deploykit.ContainerRestarting)
		r := mustOpenReconciler(t, e)
		defer func() { r.Close() }()
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)

		e.fillDisk(true)
		good := newVersion(app, "shop:2")
		mustApply(t, r, good)
		time.Sleep(time.Hour)
		if !e.has("web", "shop:1") {
			t.Error("the last good version on record was deleted")
		}
		r.Close()
		e.fillDisk(false)
		r = mustOpenReconciler(t, e)
		mustApply(t, r, good)
		mustReach(t, r, good, deploykit.AppRunning)

		bad := newVersion(good, "shop:bad")
		mustApply(t, r, bad)
		mustReach(t, r, bad, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.mustRun(t, "db postgres:17", "web shop:2", "worker shop:2")
	})
}

func TestReconciler_AnySequenceEndsWhole(t *testing.T) {
	t.Parallel()
	images := []string{"shop:a", "shop:b", "shop:badweb", "shop:badworker", "shop:slow"}
	for seed := range uint64(sequences) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rnd := rand.New(rand.NewPCG(seed, 1))
				e := newFakeEngine()
				e.behave("web", "shop:slow", deploykit.ContainerUnhealthy)
				e.behave("web", "shop:badweb", deploykit.ContainerRestarting)
				e.behave("worker", "shop:badworker", deploykit.ContainerRestarting)
				r := mustOpenReconciler(t, e)
				defer func() { r.Close() }()
				app := newShop()
				mustApply(t, r, app)
				mustReach(t, r, app, deploykit.AppRunning)

				for range 2 + rnd.IntN(5) {
					if rnd.IntN(3) == 0 {
						e.goDownAfter(1 + rnd.IntN(8))
					}
					if rnd.IntN(5) == 0 {
						stopped := *app
						stopped.Want = deploykit.WantStopped
						mustApply(t, r, &stopped)
						time.Sleep(time.Duration(rnd.IntN(100)) * time.Second)
					} else {
						app = newVersion(app, images[rnd.IntN(len(images))])
					}
					e.fillDisk(rnd.IntN(4) == 0)
					mustApply(t, r, app)
					time.Sleep([]time.Duration{0, time.Second, 3 * time.Second, time.Hour}[rnd.IntN(4)])
					if rnd.IntN(3) == 0 {
						r.Close()
						r = mustOpenReconciler(t, e)
						mustApply(t, r, app)
					}
					e.recover()
				}
				e.fillDisk(false)
				time.Sleep(time.Hour)

				image := app.Container("web").Image
				if image == "shop:slow" {
					if state := lastState(t, r, app.AppID); state.Phase != deploykit.AppFailed || e.imageOf("web") != image {
						t.Errorf("web=%s state=%+v", e.imageOf("web"), state)
					}
					return
				}
				if state := lastState(t, r, app.AppID); strings.HasPrefix(image, "shop:bad") {
					if image = e.imageOf("web"); strings.HasPrefix(image, "shop:bad") {
						t.Errorf("%s was left running", image)
					}
				} else if state.Phase != deploykit.AppRunning {
					t.Errorf("state=%+v", state)
				}
				e.mustRun(t, "db postgres:17", "web "+image, "worker "+image)
			})
		})
	}
}

type interruption string

const (
	dockerAway    interruption = "DockerAway"
	agentRestart  interruption = "AgentRestart"
	machineReboot interruption = "MachineReboot"
)

func interruptedAt(t *testing.T, step int, by interruption, versions, want []string) (interrupted bool) {
	t.Run(fmt.Sprint(step), func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newFakeEngine()
			e.behave("web", "shop:bad", deploykit.ContainerRestarting)
			e.behave("web", "shop:slow", deploykit.ContainerUnhealthy)
			e.behave("web", "shop:bad1", deploykit.ContainerRestarting)
			e.behave("web", "shop:bad2", deploykit.ContainerRestarting)
			e.behave("worker", "shop:badworker", deploykit.ContainerRestarting)
			r := mustOpenReconciler(t, e)
			defer func() { r.Close() }()

			app := newShop()
			e.goDownAfter(step)
			for _, version := range append([]string{"shop:1"}, versions...) {
				if version != "shop:1" {
					app = newVersion(app, version)
				}
				mustApply(t, r, app)
				time.Sleep(20 * time.Minute)
				if e.isDown() {
					interrupted = true
					if by != dockerAway {
						r.Close()
					}
					if by == machineReboot {
						e.stopEverything()
					}
					e.recover()
					if by != dockerAway {
						r = mustOpenReconciler(t, e)
						mustApply(t, r, app)
					}
					time.Sleep(20 * time.Minute)
				}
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

func TestAppSpec_ContainerHash(t *testing.T) {
	t.Parallel()
	app := newShop()
	app.AppID, app.DeploymentID = deploykit.AppID{1}, deploykit.DeploymentID{1}
	app.Ports = []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: 8080}}
	full := app.Container("web")
	full.Entrypoint, full.Command = []string{"/shop"}, []string{"serve"}
	full.Environment = []deploykit.TemplateEnv{{Name: "PRICE", Value: new("5")}}
	full.HealthCheck = &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}, Interval: 1, Timeout: 2, StartPeriod: 3, Retries: 4}
	full.MemoryLimit, full.ShmSize = 1, 2
	hash := func(name string) string { return app.ContainerHash(app.Container(name)) }

	if got, want := hash("web"), "1bc52b56f46696dc"; got != want {
		t.Errorf("web's hash=%s, want %s: every server would restart its containers on an agent upgrade", got, want)
	}
	web, migrate := hash("web"), hash("migrate")

	app.Container("web").About = "The shop"
	app.Container("web").DependsOn = nil
	app.DeploymentID = deploykit.DeploymentID{2}
	if hash("web") != web {
		t.Error("web restarts for a change that isn't in its container")
	}
	if hash("migrate") == migrate {
		t.Error("migrate doesn't run again on the next deployment")
	}
	app.Files[0].Content = []byte("other")
	if hash("web") == web {
		t.Error("web keeps running with an old file")
	}
}

const sequences = 100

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

type fakeEngine struct {
	mu         sync.Mutex
	containers []*fakeContainer
	log        []string
	refusals   map[string]error
	statuses   map[string]deploykit.ContainerStatus
	exitCodes  map[string]int
	made       int
	changed    func(deploykit.AppID)
	records    map[deploykit.AppID][]byte
	downIn     int
	down       bool
	diskFull   bool
}

var errDown = errors.New("connection refused")

type fakeContainer struct {
	deploykit.Container
	spec deploykit.TemplateContainer
}

var _ deploykit.ContainerEngine = (*fakeEngine)(nil)

func newFakeEngine() *fakeEngine {
	return &fakeEngine{refusals: map[string]error{}, statuses: map[string]deploykit.ContainerStatus{}, exitCodes: map[string]int{}, records: map[deploykit.AppID][]byte{}}
}

func (e *fakeEngine) do(action string) error {
	if e.down {
		return errDown
	}
	if err := e.refusals[action]; err != nil {
		return err
	}
	e.log = append(e.log, action)
	if e.downIn > 0 {
		e.downIn--
		e.down = e.downIn == 0
	}
	return nil
}

func (e *fakeEngine) LoadAppRecord(id deploykit.AppID) (*deploykit.AppRecord, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.records[id] == nil {
		return nil, nil
	}
	var record deploykit.AppRecord
	return &record, json.Unmarshal(e.records[id], &record)
}

func (e *fakeEngine) SaveAppRecord(id deploykit.AppID, record *deploykit.AppRecord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return errDown
	}
	if e.diskFull {
		return syscall.ENOSPC
	}
	b, err := json.Marshal(record)
	e.records[id] = b
	return err
}

func (e *fakeEngine) DeleteAppRecord(id deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return errDown
	}
	delete(e.records, id)
	return nil
}

func (e *fakeEngine) goDownAfter(actions int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.downIn = actions
}

func (e *fakeEngine) fillDisk(full bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.diskFull = full
}

func (e *fakeEngine) isDown() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.down
}

func (e *fakeEngine) prune() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers = slices.DeleteFunc(e.containers, func(c *fakeContainer) bool { return !c.Status.Up() })
}

func (e *fakeEngine) stopEverything() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Status.Up() {
			c.Status = deploykit.ContainerExited
		}
	}
}

func (e *fakeEngine) recover() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.down, e.downIn = false, 0
}

func (e *fakeEngine) FindContainers(_ context.Context, id deploykit.AppID) ([]*deploykit.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return nil, errDown
	}
	var found []*deploykit.Container
	for _, c := range e.containers {
		if c.AppID == id {
			copied := c.Container
			found = append(found, &copied)
		}
	}
	return found, nil
}

func (e *fakeEngine) WatchContainers(ctx context.Context, changed func(deploykit.AppID)) error {
	e.mu.Lock()
	e.changed = changed
	e.mu.Unlock()
	<-ctx.Done()
	return ctx.Err()
}

func (e *fakeEngine) PullImage(_ context.Context, image string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if slices.Contains(e.log, "pull "+image) {
		return nil
	}
	return e.do("pull " + image)
}

func (e *fakeEngine) CreateContainer(_ context.Context, app *deploykit.AppSpec, name string) (*deploykit.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.do("create " + name); err != nil {
		return nil, err
	}
	e.made++
	spec := app.Container(name)
	c := &fakeContainer{
		Container: deploykit.Container{
			ID: fmt.Sprint(e.made), AppID: app.AppID, DeploymentID: app.DeploymentID, Name: name, Hash: app.ContainerHash(spec),
			Ports: app.PortsOf(name), Volumes: writtenBy(spec), Status: deploykit.ContainerCreated, CreatedAt: time.Now(),
		},
		spec: *spec,
	}
	e.containers = append(e.containers, c)
	copied := c.Container
	return &copied, nil
}

func writtenBy(spec *deploykit.TemplateContainer) []string {
	var volumes []string
	for _, m := range spec.Mounts {
		if m.Volume != "" && !m.ReadOnly {
			volumes = append(volumes, m.Volume)
		}
	}
	return volumes
}

func (e *fakeEngine) StartContainer(_ context.Context, c *deploykit.Container) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := e.find(c)
	if x.Status.Up() {
		return nil
	}
	if err := e.do("start " + c.Name); err != nil {
		return err
	}
	for _, other := range e.containers {
		if other != x && other.AppID == x.AppID && other.Name == x.Name && other.Status.Up() && len(x.spec.Mounts) > 0 {
			panic("two containers of " + x.Name + " run on one volume")
		}
		if other != x && other.Status.Up() && slices.ContainsFunc(other.Ports, func(p deploykit.PortSpec) bool {
			return slices.ContainsFunc(x.Ports, func(q deploykit.PortSpec) bool { return p.HostPort == q.HostPort })
		}) {
			return &deploykit.AppProblem{Code: deploykit.ProblemPortTaken}
		}
	}
	x.StartedAt = time.Now()
	switch status := e.statuses[x.Name+" "+x.spec.Image]; {
	case x.spec.RunOnce && status == "":
		code := e.exitCodes[x.Name]
		x.Status, x.ExitCode = deploykit.ContainerExited, &code
	case status != "":
		x.Status = status
	case x.spec.HealthCheck != nil:
		x.Status = deploykit.ContainerHealthy
	default:
		x.Status = deploykit.ContainerRunning
	}
	return nil
}

func (e *fakeEngine) StopContainer(_ context.Context, c *deploykit.Container, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.do("stop " + c.Name); err != nil {
		return err
	}
	e.find(c).Status = deploykit.ContainerExited
	return nil
}

func (e *fakeEngine) DeleteContainer(_ context.Context, c *deploykit.Container) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.do("delete " + c.Name); err != nil {
		return err
	}
	e.containers = slices.DeleteFunc(e.containers, func(x *fakeContainer) bool { return x.ID == c.ID })
	return nil
}

func (e *fakeEngine) DeleteNetworkAndFiles(context.Context, deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.do("delete network")
}

func (e *fakeEngine) DeleteVolumes(context.Context, deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.do("delete volumes")
}

func (e *fakeEngine) ReadLogs(context.Context, *deploykit.Container, deploykit.LogFilter, func(*deploykit.LogLine) error) error {
	panic("not called")
}

func (e *fakeEngine) find(c *deploykit.Container) *fakeContainer {
	i := slices.IndexFunc(e.containers, func(x *fakeContainer) bool { return x.ID == c.ID })
	if i < 0 {
		panic("no container " + c.Name)
	}
	return e.containers[i]
}

func (e *fakeEngine) behave(name, image string, status deploykit.ContainerStatus) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.statuses[name+" "+image] = status
}

func (e *fakeEngine) exitWith(name string, code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.exitCodes[name] = code
}

func (e *fakeEngine) refuse(action string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refusals[action] = err
}

func (e *fakeEngine) become(name string, status deploykit.ContainerStatus) {
	e.mu.Lock()
	var id deploykit.AppID
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			c.Status, id = status, c.AppID
		}
	}
	changed := e.changed
	e.mu.Unlock()
	changed(id)
}

func (e *fakeEngine) restartOnce(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			c.Restarts, c.StartedAt = 1, time.Now()
		}
	}
}

func (e *fakeEngine) startByHand(name, image string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.spec.Image == image {
			c.Status = deploykit.ContainerRunning
		}
	}
}

func (e *fakeEngine) finishRunOnce(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			c.Status, c.ExitCode = deploykit.ContainerExited, new(0)
		}
	}
}

func (e *fakeEngine) lose(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers = slices.DeleteFunc(e.containers, func(c *fakeContainer) bool { return c.Name == name })
}

func (e *fakeEngine) has(name, image string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.ContainsFunc(e.containers, func(c *fakeContainer) bool { return c.Name == name && c.spec.Image == image })
}

func (e *fakeEngine) imageOf(name string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			return c.spec.Image
		}
	}
	return "none"
}

func (e *fakeEngine) runs(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.ContainsFunc(e.containers, func(c *fakeContainer) bool { return c.Name == name && c.Status.Up() })
}

func (e *fakeEngine) mustRun(tb testing.TB, want ...string) {
	tb.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	var got []string
	for _, c := range e.containers {
		if c.Status.Up() {
			got = append(got, c.Name+" "+c.spec.Image)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		tb.Errorf("running=%q, want %q", got, want)
	}
}

func (e *fakeEngine) forgetDone() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.log = nil
}

func (e *fakeEngine) done() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.log)
}

func (e *fakeEngine) mustHaveDone(tb testing.TB, want ...string) {
	tb.Helper()
	got := e.done()
	sortRuns(got)
	if !slices.Equal(got, want) {
		tb.Errorf("done=\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func sortRuns(actions []string) {
	verb := func(s string) string { return strings.SplitN(s, " ", 2)[0] }
	for i := 0; i < len(actions); {
		j := i + 1
		for j < len(actions) && verb(actions[j]) == verb(actions[i]) && verb(actions[i]) != "create" && actions[j] != "delete network" && actions[j] != "delete volumes" {
			j++
		}
		slices.Sort(actions[i:j])
		i = j
	}
}
