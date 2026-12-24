package deploykit_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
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

	testReconciler(t, "RepairsMissingContainer", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.lose("web")
		time.Sleep(2 * r.ResyncInterval)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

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

	testReconciler(t, "EngineAwayIsNoFailure", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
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

	testReconciler(t, "ErrUnknownWant", func(t *testing.T, _ *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		app.Want = ""
		if err := r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}}); err == nil {
			t.Error("an app that wants nothing was accepted")
		}
	})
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
				for step := 1; runInterruptedAt(t, step, by, tt.versions, tt.want); step++ {
				}
			})
		}
	}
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

func runInterruptedAt(t *testing.T, step int, by interruption, versions, want []string) (interrupted bool) {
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

const sequences = 100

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

func mustOpenReconciler(tb testing.TB, e *fakeEngine) *deploykit.Reconciler {
	tb.Helper()
	r := deploykit.NewReconciler(e, e)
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
