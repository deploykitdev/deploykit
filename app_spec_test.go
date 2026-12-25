package deploykit_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestReconciler_SavesSpecs(t *testing.T) {
	t.Parallel()

	testReconciler(t, "ResumesWithoutDeploykit", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		time.Sleep(time.Millisecond)
		r.Close()

		r2 := mustOpenReconciler(t, e)
		defer r2.Close()
		mustReach(t, r2, app, deploykit.AppRunning)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})

	testReconciler(t, "UnsavedDeploymentIsNotBegun", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()

		e.refuseSpecs(true)
		next := newVersion(app, "shop:2")
		if err := r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{next}}); err == nil {
			t.Error("a deployment a restart would forget was accepted")
		}
		time.Sleep(time.Hour)
		e.mustHaveLogged(t)

		e.refuseSpecs(false)
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
	})

	for want, phase := range map[deploykit.AppWant]deploykit.AppPhase{
		deploykit.WantStopped: deploykit.AppStopped,
		deploykit.WantRemoved: deploykit.AppRemoved,
	} {
		testReconciler(t, "UnsavedGoesOnAndIsSavedLater/"+string(want), func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)

			e.refuseSpecs(true)
			next := *app
			next.Want = want
			if err := r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{&next}}); err == nil {
				t.Error("deploykit isn't told that a restart would forget it")
			}
			mustReach(t, r, app, phase)
			e.refuseSpecs(false)
			mustApply(t, r, &next)
			r.Close()

			r2 := mustOpenReconciler(t, e)
			defer r2.Close()
			time.Sleep(time.Hour)
			e.mustRun(t)
		})
	}

	testReconciler(t, "RemovedAppIsForgotten", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
		mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
		time.Sleep(time.Second)
		if ids, _ := e.FindSavedApps(); len(ids) > 0 {
			t.Errorf("saved=%v", ids)
		}

		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		if ids, _ := e.FindSavedApps(); len(ids) != 1 {
			t.Errorf("saved=%v after it was installed again", ids)
		}
	})

	t.Run("AppInstalledAgainAsItsRemovalEndsIsKept", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			app := newShop()
			again := *app
			e := newFakeEngine()
			store := &overlappingStore{fakeEngine: e, again: &again, saving: make(chan struct{}), removed: make(chan struct{})}
			r := deploykit.NewReconciler(e, store, store)
			if err := r.Open(); err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRunning)

			mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
			applied := make(chan error, 1)
			go func() {
				applied <- r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{&again}})
			}()
			mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
			close(store.removed)
			if err := <-applied; err != nil {
				t.Fatal(err)
			}

			mustReach(t, r, &again, deploykit.AppRunning)
			if ids, _ := e.FindSavedApps(); len(ids) != 1 {
				t.Errorf("saved=%v, a restart would forget the app", ids)
			}
		})
	})

	for name, change := range map[string]func(*deploykit.AppSpec){
		"DeleteVolumes": func(app *deploykit.AppSpec) { app.Want, app.DeleteVolumes = deploykit.WantRemoved, true },
		"Run":           func(app *deploykit.AppSpec) { app.Want = deploykit.WantRunning },
	} {
		testReconciler(t, "RemovedAppChangedWhileEngineIsAway/"+name, func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			app := newShop()
			app.Want = deploykit.WantRemoved
			mustApply(t, r, app)
			mustReach(t, r, app, deploykit.AppRemoved)
			time.Sleep(time.Second)
			e.clearLog()

			e.goDown()
			next := *app
			change(&next)
			mustApply(t, r, &next)
			time.Sleep(time.Hour)
			if ids, _ := e.FindSavedApps(); len(ids) != 1 {
				t.Errorf("saved=%v, a restart would forget the change", ids)
			}
			e.recover()
			time.Sleep(time.Hour)
			if next.Want == deploykit.WantRemoved {
				e.mustHaveLogged(t, "delete network", "delete volumes")
				return
			}
			e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
		})
	}

	for want, phase := range map[deploykit.AppWant]deploykit.AppPhase{
		deploykit.WantRunning: deploykit.AppStarting,
		deploykit.WantStopped: deploykit.AppStopped,
		deploykit.WantRemoved: deploykit.AppRemoving,
	} {
		testReconciler(t, "ResumedWhileEngineIsAway/"+string(want), func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
			r.Close()
			app := newShop()
			app.Want = want
			if err := e.SaveAppSpec(app); err != nil {
				t.Fatal(err)
			}
			e.goDown()

			r2 := mustOpenReconciler(t, e)
			defer r2.Close()
			state := mustReach(t, r2, app, phase)
			if state.Problem == nil || state.Problem.Code != deploykit.ProblemNoEngine {
				t.Errorf("problem=%v", state.Problem)
			}
		})
	}

	testReconciler(t, "UnreadableSpecLeavesItsAppAlone", func(t *testing.T, e *fakeEngine, r *deploykit.Reconciler) {
		broken, fine := newShop(), newShop()
		mustApply(t, r, broken, fine)
		mustReach(t, r, broken, deploykit.AppRunning)
		mustReach(t, r, fine, deploykit.AppRunning)
		r.Close()
		e.specs[broken.AppID] = []byte(`{"appId":"` + broken.AppID.String() + `","want":"running","since":2030}`)
		e.stopEverything()

		r2 := mustOpenReconciler(t, e)
		defer r2.Close()
		mustReach(t, r2, fine, deploykit.AppRunning)
		e.mustRun(t, "db postgres:17", "web shop:1", "worker shop:1")
	})
}

type overlappingStore struct {
	*fakeEngine
	again           *deploykit.AppSpec
	saving, removed chan struct{}
}

func (s *overlappingStore) SaveAppSpec(spec *deploykit.AppSpec) error {
	if spec == s.again {
		close(s.saving)
		<-s.removed
	}
	return s.fakeEngine.SaveAppSpec(spec)
}

func (s *overlappingStore) DeleteAppRecord(id deploykit.AppID) error {
	<-s.saving
	return s.fakeEngine.DeleteAppRecord(id)
}

func TestReconciler_LogsAnOutageOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var logged bytes.Buffer
		e := newFakeEngine()
		e.goDown()
		r := deploykit.NewReconciler(e, e, e)
		r.Logger = slog.New(slog.NewTextHandler(&logged, nil))
		if err := r.Open(); err != nil {
			t.Fatal(err)
		}
		mustApply(t, r, newShop())
		time.Sleep(24 * time.Hour)
		r.Close()
		if n := strings.Count(logged.String(), "app not reconciled"); n != 1 {
			t.Errorf("a day without Docker was logged %d times", n)
		}
	})
}

func TestServerSpec_JSON(t *testing.T) {
	t.Parallel()
	app := newShop()
	app.Ports = []deploykit.PortSpec{
		{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: 8080},
		{Container: "web", Port: 81, Protocol: deploykit.ProtocolUDP, HostPort: 8081},
	}
	app.Container("web").Command = []string{}
	app.Container("web").Environment = []deploykit.TemplateEnv{{Name: "EMPTY", Value: new("")}, {Name: "UNSET"}}
	app.Files = append(app.Files, deploykit.TemplateFile{Path: "files/binary", Content: []byte{0, 0xff}}, deploykit.TemplateFile{Path: "files/empty", Content: []byte{}})
	sent := &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}}
	b, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("KeepsHashes", func(t *testing.T) {
		t.Parallel()
		var got deploykit.ServerSpec
		if err := json.Unmarshal(b, &got); err != nil || !reflect.DeepEqual(&got, sent) {
			t.Fatalf("err=%v got=%+v, want %+v", err, got.Apps, app)
		}
		for i := range app.Containers {
			if c := &app.Containers[i]; got.Apps[0].ContainerHash(c) != app.ContainerHash(c) {
				t.Errorf("%s would be replaced on the way to the server", c.Name)
			}
		}
	})

	for name, change := range map[string][2]string{
		"ErrUnknownServerField":    {`{"apps":`, `{"firewall":"on","apps":`},
		"ErrUnknownAppField":       {`"want":`, `"affinity":"eu","want":`},
		"ErrUnknownContainerField": {`"name":"web"`, `"name":"web","gpus":1`},
		"ErrUnknownCondition":      {`"condition":"healthy"`, `"condition":"warm"`},
		"ErrUnknownProtocol":       {`"protocol":"udp"`, `"protocol":"sctp"`},
		"ErrUnknownWant":           {`"want":"running"`, `"want":"paused"`},
		"ErrNullApp":               {`{"apps":[`, `{"apps":[null,`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			newer := strings.Replace(string(b), change[0], change[1], 1)
			if newer == string(b) {
				t.Fatalf("%s isn't in %s", change[0], b)
			}
			var got deploykit.ServerSpec
			err := json.Unmarshal([]byte(newer), &got)
			if err == nil {
				err = got.Validate()
			}
			if err == nil {
				t.Error("a spec only half understood was accepted")
			}
		})
	}
}
