package deploykit_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler_Record(t *testing.T) {
	t.Parallel()

	testReconciler(t, "UnsavedFailureIsSavedLater", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Containers = slices.DeleteFunc(app.Containers, func(c deploykit.TemplateContainer) bool { return c.RunOnce })
		for i := range app.Containers {
			app.Containers[i].DependsOn = nil
		}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.behave("web", "shop:bad", deploykit.ContainerRestarting)
		next := newVersion(app, "shop:bad")
		e.refuseRecords(true)
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppFailed)
		time.Sleep(time.Minute)
		e.refuseRecords(false)
		time.Sleep(24 * time.Hour)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		e.clearLog()
		r.Close()
		r2 := mustOpenReconciler(t, e)
		defer r2.Close()
		mustApply(t, r2, next)
		time.Sleep(time.Minute)
		e.mustHaveLogged(t)
	})

	testReconciler(t, "ErrRecordUnreadable", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		e.records[app.AppID] = []byte("{")
		mustApply(t, r, app)
		time.Sleep(time.Hour)
		e.mustHaveLogged(t)
		if state := lastState(t, r, app.AppID); state.Problem == nil || state.Problem.Code != deploykit.ProblemNoRecord {
			t.Errorf("state=%+v", state)
		}
		mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
		mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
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
				e.clearLog()

				r = mustOpenReconciler(t, e)
				defer r.Close()
				mustApply(t, r, app)
				time.Sleep(20 * time.Minute)
				if state := lastState(t, r, app.AppID); state.Phase != tt.want {
					t.Errorf("state=%+v, want %s", state, tt.want)
				}
				e.mustHaveLogged(t)
			})
		})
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

		e.refuseRecords(true)
		good := newVersion(app, "shop:2")
		mustApply(t, r, good)
		time.Sleep(time.Hour)
		if !e.has("web", "shop:1") {
			t.Error("the last good version on record was deleted")
		}
		r.Close()
		e.refuseRecords(false)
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
