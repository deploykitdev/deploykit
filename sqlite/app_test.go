package sqlite_test

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestAppService_CreateApp(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		f := newAppFixture(t)
		app := &deploykit.App{
			ServerID: f.server.ID,
			Name:     "  Gitea  ",
			Template: "gitea",
			Domains:  []deploykit.AppDomain{{Name: "web", Host: "git.example.com"}},
			Ports:    []deploykit.AppPort{{Name: "ssh", Protocol: deploykit.ProtocolTCP, HostPort: 2222}},
		}
		first := &deploykit.Deployment{Version: "1.0", CreatedBy: f.user.ID}
		plan := newPlan("1.0")
		if err := f.apps.CreateApp(t.Context(), f.org.ID, app, first, plan); err != nil {
			t.Fatal(err)
		}
		if app.ID.IsZero() || app.OrganizationID != f.org.ID || app.Name != "Gitea" || app.Want != deploykit.WantRunning || app.CreatedAt.IsZero() {
			t.Fatalf("app=%+v, want ID, organization, trimmed name, want and timestamps set", app)
		}
		if first.AppID != app.ID || first.Status != deploykit.DeploymentInProgress || !first.HasPlan || !reflect.DeepEqual(first.Domains, app.Domains) || !reflect.DeepEqual(first.Ports, app.Ports) {
			t.Fatalf("deployment=%+v, want the app's, in progress, at its addresses", first)
		}
		if plan.Spec.AppID != app.ID || plan.Spec.DeploymentID != first.ID || plan.Spec.Want != deploykit.WantRunning {
			t.Fatalf("spec=%+v, want the app's and the deployment's IDs", plan.Spec)
		}

		f.mustStoredApp(t, app)
		if got, err := f.deployments.FindDeploymentByID(t.Context(), f.org.ID, app.ID, first.ID); err != nil || !reflect.DeepEqual(got, first) {
			t.Fatalf("found %+v, %v; want %+v", got, err, first)
		}
		if got, err := f.deployments.FindDeploymentPlan(t.Context(), f.org.ID, app.ID, first.ID); err != nil || !reflect.DeepEqual(got, plan) {
			t.Fatalf("plan %+v, %v; want %+v", got, err, plan)
		}
	})

	t.Run("NoAddressesReadBackAsEmptyLists", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "Worker")
		if app.Domains == nil || app.Ports == nil {
			t.Fatalf("Domains=%v Ports=%v, want empty and not nil, so JSON has []", app.Domains, app.Ports)
		}
		f.mustStoredApp(t, app)
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		f := newAppFixture(t)
		err := f.apps.CreateApp(t.Context(), f.org.ID, &deploykit.App{ServerID: f.server.ID, Name: "  "}, &deploykit.Deployment{}, newPlan("1.0"))
		mustFieldError(t, err, deploykit.EINVALID, "name", deploykit.FieldRequired, "Enter a name.")
		f.mustNoApps(t)
	})

	t.Run("ErrNoPlan", func(t *testing.T) {
		f := newAppFixture(t)
		if err := f.apps.CreateApp(t.Context(), f.org.ID, &deploykit.App{ServerID: f.server.ID, Name: "A"}, &deploykit.Deployment{}, nil); err == nil {
			t.Fatal("an app that can't be run was created")
		}
		f.mustNoApps(t)
	})

	t.Run("ErrServerOfAnotherOrganization", func(t *testing.T) {
		f := newAppFixture(t)
		other := f.mustOtherOrganization(t)
		for _, orgID := range []deploykit.OrganizationID{other.ID, {}} {
			err := f.apps.CreateApp(t.Context(), orgID, &deploykit.App{ServerID: f.server.ID, Name: "A"}, &deploykit.Deployment{}, newPlan("1.0"))
			mustCode(t, err, deploykit.ENOTFOUND)
		}
		f.mustNoApps(t)
	})

	for _, status := range []deploykit.ServerStatus{deploykit.ServerDeleting, deploykit.ServerFailed} {
		t.Run("ErrServer/"+string(status), func(t *testing.T) {
			f := newAppFixture(t)
			mustUpdateServer(t, f.servers, f.org.ID, f.server.ID, deploykit.ServerUpdate{Status: &status, Problem: deploykit.Errorf(deploykit.EINVALID, "Refused.")})
			err := f.apps.CreateApp(t.Context(), f.org.ID, &deploykit.App{ServerID: f.server.ID, Name: "A"}, &deploykit.Deployment{}, newPlan("1.0"))
			mustFieldError(t, err, deploykit.EINVALID, "serverId", deploykit.FieldInvalid, "Choose a server that hasn't failed and isn't being deleted.")
			f.mustNoApps(t)
		})
	}

	t.Run("ErrNameTaken", func(t *testing.T) {
		f := newAppFixture(t)
		f.mustApp(t, "Gitea")
		err := f.apps.CreateApp(t.Context(), f.org.ID, &deploykit.App{ServerID: f.server.ID, Name: "Gitea"}, &deploykit.Deployment{}, newPlan("1.0"))
		mustFieldError(t, err, deploykit.ECONFLICT, "name", deploykit.FieldTaken, "Another app in this organization has this name.")
	})

	t.Run("ErrAddressTaken", func(t *testing.T) {
		f := newAppFixture(t)
		f.mustAppAt(t, "A", []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}, {Name: "admin", Host: "10.0.0.1", HostPort: 3000}},
			deploykit.AppPort{Name: "media", Protocol: deploykit.ProtocolUDP, HostPort: 10000})

		for _, tt := range []struct {
			name           string
			domains        []deploykit.AppDomain
			ports          []deploykit.AppPort
			field, message string
		}{
			{"Domain", []deploykit.AppDomain{{Name: "site", Host: "a.example.com"}}, nil, "domains.site.host", "Another app on this server uses this domain."},
			{"DomainOnAPort", []deploykit.AppDomain{{Name: "site", Host: "10.0.0.2", HostPort: 3000}}, nil, "domains.site.hostPort", "Another app on this server uses this port."},
			{"TCPPortADomainUses", nil, []deploykit.AppPort{{Name: "ssh", Protocol: deploykit.ProtocolTCP, HostPort: 3000}}, "ports.ssh.hostPort", "Another app on this server uses this port."},
			{"UDPPort", nil, []deploykit.AppPort{{Name: "voice", Protocol: deploykit.ProtocolUDP, HostPort: 10000}}, "ports.voice.hostPort", "Another app on this server uses this port."},
		} {
			t.Run(tt.name, func(t *testing.T) {
				app := &deploykit.App{ServerID: f.server.ID, Name: "B", Domains: tt.domains, Ports: tt.ports}
				err := f.apps.CreateApp(t.Context(), f.org.ID, app, &deploykit.Deployment{}, newPlan("1.0"))
				mustFieldError(t, err, deploykit.ECONFLICT, tt.field, deploykit.FieldTaken, tt.message)
				if n := sqlitetest.MustCountRows(t, f.db, "apps"); n != 1 {
					t.Fatalf("apps=%d, want only A", n)
				}
			})
		}

		f.mustAppAt(t, "OtherProtocol", nil, deploykit.AppPort{Name: "x", Protocol: deploykit.ProtocolTCP, HostPort: 10000})
		f.server = mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
		f.mustAppAt(t, "OtherServer", []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}, {Name: "admin", Host: "10.0.0.1", HostPort: 3000}})
	})
}

func TestAppService_FindApps(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	a, b := f.mustApp(t, "A"), f.mustApp(t, "B")
	first := f.server
	f.server = mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
	c := f.mustApp(t, "C")

	for _, tt := range []struct {
		name   string
		filter deploykit.AppFilter
		n      int
		want   []deploykit.AppID
	}{
		{"All", deploykit.AppFilter{}, 3, []deploykit.AppID{a.ID, b.ID, c.ID}},
		{"Page", deploykit.AppFilter{Offset: 1, Limit: 1}, 3, []deploykit.AppID{b.ID}},
		{"Server", deploykit.AppFilter{ServerID: &first.ID}, 2, []deploykit.AppID{a.ID, b.ID}},
		{"ZeroServer", deploykit.AppFilter{ServerID: &deploykit.ServerID{}}, 0, nil},
	} {
		apps, n, err := f.apps.FindApps(t.Context(), f.org.ID, tt.filter)
		if err != nil {
			t.Fatal(err)
		}
		var got []deploykit.AppID
		for _, app := range apps {
			got = append(got, app.ID)
		}
		if n != tt.n || !slices.Equal(got, tt.want) {
			t.Errorf("%s: n=%d apps=%v, want %d %v", tt.name, n, got, tt.n, tt.want)
		}
	}
}

func TestApps_OtherOrganization(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	app := f.mustApp(t, "A")
	d := f.mustNewest(t, app)
	other := f.mustOtherOrganization(t)
	state := &deploykit.AppState{AppID: app.ID, DeploymentID: d.ID, Phase: deploykit.AppRunning}

	for _, orgID := range []deploykit.OrganizationID{other.ID, {}} {
		for name, call := range map[string]func() error{
			"FindAppByID": func() error { _, err := f.apps.FindAppByID(t.Context(), orgID, app.ID); return err },
			"UpdateApp": func() error {
				_, err := f.apps.UpdateApp(t.Context(), orgID, app.ID, deploykit.AppUpdate{Name: ptr("X")})
				return err
			},
			"ForgetApp":          func() error { return f.apps.ForgetApp(t.Context(), orgID, app.ID) },
			"FindDeploymentByID": func() error { _, err := f.deployments.FindDeploymentByID(t.Context(), orgID, app.ID, d.ID); return err },
			"FindDeploymentPlan": func() error { _, err := f.deployments.FindDeploymentPlan(t.Context(), orgID, app.ID, d.ID); return err },
			"CreateDeployment": func() error {
				return f.deployments.CreateDeployment(t.Context(), orgID, d.ID, &deploykit.Deployment{AppID: app.ID}, newPlan("2.0"))
			},
			"FindServerSpec": func() error { _, err := f.serverApps.FindServerSpec(t.Context(), orgID, f.server.ID); return err },
			"RecordAppState": func() error { return f.serverApps.RecordAppState(t.Context(), orgID, f.server.ID, state) },
		} {
			if err := call(); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
				t.Errorf("%s in organization %q: err=%v, want ENOTFOUND", name, orgID, err)
			}
		}
		if apps, n, err := f.apps.FindApps(t.Context(), orgID, deploykit.AppFilter{ID: &app.ID}); err != nil || n != 0 || len(apps) != 0 {
			t.Errorf("FindApps in organization %q: %v n=%d err=%v, want none", orgID, apps, n, err)
		}
		if ds, n, err := f.deployments.FindDeployments(t.Context(), orgID, app.ID, deploykit.DeploymentFilter{}); err != nil || n != 0 || len(ds) != 0 {
			t.Errorf("FindDeployments in organization %q: %v n=%d err=%v, want none", orgID, ds, n, err)
		}
	}
	if ds, n, err := f.deployments.FindDeployments(t.Context(), f.org.ID, deploykit.AppID{}, deploykit.DeploymentFilter{}); err != nil || n != 0 || len(ds) != 0 {
		t.Errorf("FindDeployments of the zero app: %v n=%d err=%v, want none", ds, n, err)
	}
	f.mustStoredApp(t, app)
	if got := f.mustNewest(t, app); !reflect.DeepEqual(got, d) {
		t.Errorf("deployment=%+v, want %+v unchanged", got, d)
	}
}

func TestAppService_UpdateApp(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustAppAt(t, "A", []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}})
		got := f.mustUpdate(t, app, deploykit.AppUpdate{Name: ptr("  B "), Want: ptr(deploykit.WantStopped)})
		if got.Name != "B" || got.Want != deploykit.WantStopped || !reflect.DeepEqual(got.Domains, app.Domains) {
			t.Fatalf("app=%+v, want B, stopped, at the same address", got)
		}
		f.mustStoredApp(t, got)
	})

	t.Run("ErrNameTaken", func(t *testing.T) {
		f := newAppFixture(t)
		f.mustApp(t, "A")
		b := f.mustApp(t, "B")
		_, err := f.apps.UpdateApp(t.Context(), f.org.ID, b.ID, deploykit.AppUpdate{Name: ptr("A")})
		mustFieldError(t, err, deploykit.ECONFLICT, "name", deploykit.FieldTaken, "Another app in this organization has this name.")
		f.mustStoredApp(t, b)
	})

	t.Run("ErrDeleteDataOfAnAppThatStays", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		_, err := f.apps.UpdateApp(t.Context(), f.org.ID, app.ID, deploykit.AppUpdate{Want: ptr(deploykit.WantStopped), DeleteVolumes: ptr(true)})
		mustFieldError(t, err, deploykit.EINVALID, "deleteVolumes", deploykit.FieldInvalid, "Delete the data only when you remove the app.")
		f.mustStoredApp(t, app)
	})

	t.Run("RemovingIsFinal", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		removed := f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
		for _, upd := range []deploykit.AppUpdate{
			{Want: ptr(deploykit.WantRunning)},
			{Want: ptr(deploykit.WantStopped)},
			{DeleteVolumes: ptr(true)},
		} {
			_, err := f.apps.UpdateApp(t.Context(), f.org.ID, app.ID, upd)
			mustCode(t, err, deploykit.ECONFLICT)
		}
		f.mustStoredApp(t, removed)
		f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
	})
}

func TestAppService_ForgetApp(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	domains := []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}}
	app := f.mustAppAt(t, "A", domains)

	mustCode(t, f.apps.ForgetApp(t.Context(), f.org.ID, app.ID), deploykit.ECONFLICT)
	f.mustStoredApp(t, app)

	f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
	if err := f.apps.ForgetApp(t.Context(), f.org.ID, app.ID); err != nil {
		t.Fatal(err)
	}
	f.mustNoApps(t)
	mustCode(t, f.apps.ForgetApp(t.Context(), f.org.ID, app.ID), deploykit.ENOTFOUND)
	f.mustAppAt(t, "A", domains)
}

func TestServerService_AppsKeepTheirServer(t *testing.T) {
	t.Parallel()

	t.Run("UntilTheLastIsGone", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		server := mustUpdateServer(t, f.servers, f.org.ID, f.server.ID, deploykit.ServerUpdate{AgentVersion: ptr("1.2.3")})

		got, err := f.servers.UpdateServer(t.Context(), f.org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})
		mustCode(t, err, deploykit.ECONFLICT)
		if msg := deploykit.ErrorMessage(err); msg != "Remove the server's apps first." || got.Status != server.Status {
			t.Fatalf("message %q, status %q; want the apps named and the server's status kept", msg, got.Status)
		}
		mustCode(t, f.servers.DeleteServer(t.Context(), f.org.ID, server.ID, server.Status), deploykit.ECONFLICT)
		mustServerUnchanged(t, f.servers, server)

		f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
		if err := f.apps.ForgetApp(t.Context(), f.org.ID, app.ID); err != nil {
			t.Fatal(err)
		}
		mustUpdateServer(t, f.servers, f.org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})
	})

	t.Run("AndNoOther", func(t *testing.T) {
		f := newAppFixture(t)
		f.mustApp(t, "A")
		withoutApps := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
		mustUpdateServer(t, f.servers, f.org.ID, withoutApps.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})
		if err := f.servers.DeleteServer(t.Context(), f.org.ID, withoutApps.ID, deploykit.ServerDeleting); err != nil {
			t.Fatal(err)
		}
		mustServerUnchanged(t, f.servers, f.server)
	})
}

func TestServerAppService_FindServerSpec(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	running, stopped, removed := f.mustApp(t, "Running"), f.mustApp(t, "Stopped"), f.mustApp(t, "Removed")
	newest := f.mustDeploy(t, running, "2.0")
	f.mustUpdate(t, stopped, deploykit.AppUpdate{Want: ptr(deploykit.WantStopped)})
	f.mustUpdate(t, removed, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved), DeleteVolumes: ptr(true)})
	elsewhere := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")

	spec, err := f.serverApps.FindServerSpec(t.Context(), f.org.ID, f.server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(spec.Apps) != 3 {
		t.Fatalf("apps=%d, want 3", len(spec.Apps))
	}
	if a := spec.Apps[0]; a.AppID != running.ID || a.DeploymentID != newest.ID || a.Want != deploykit.WantRunning || a.Containers[0].Image != "app:2.0" {
		t.Errorf("running app=%+v, want its newest deployment", a)
	}
	if a := spec.Apps[1]; a.AppID != stopped.ID || a.Want != deploykit.WantStopped {
		t.Errorf("stopped app=%+v", a)
	}
	if a := spec.Apps[2]; a.AppID != removed.ID || a.Want != deploykit.WantRemoved || !a.DeleteVolumes {
		t.Errorf("removed app=%+v, want removed with its volumes", a)
	}

	if spec, err := f.serverApps.FindServerSpec(t.Context(), f.org.ID, elsewhere.ID); err != nil || len(spec.Apps) != 0 {
		t.Errorf("another server's spec=%+v, %v; want no apps", spec, err)
	}
	_, err = f.serverApps.FindServerSpec(t.Context(), f.org.ID, deploykit.ServerID{})
	mustCode(t, err, deploykit.ENOTFOUND)
}

func TestServerAppService_RecordAppState(t *testing.T) {
	t.Parallel()

	crash := &deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "web", ExitCode: ptr(1)}
	slow := &deploykit.AppProblem{Code: deploykit.ProblemTimedOut, Container: "db"}
	type report struct {
		phase   deploykit.AppPhase
		problem *deploykit.AppProblem
	}
	for _, tt := range []struct {
		name    string
		reports []report
		status  deploykit.DeploymentStatus
		problem *deploykit.AppProblem
	}{
		{"Pulling", []report{{deploykit.AppPulling, nil}}, deploykit.DeploymentInProgress, nil},
		{"DockerIsDown", []report{{deploykit.AppStarting, &deploykit.AppProblem{Code: deploykit.ProblemNoEngine}}}, deploykit.DeploymentInProgress, nil},
		{"Running", []report{{deploykit.AppStarting, nil}, {deploykit.AppRunning, nil}}, deploykit.DeploymentSucceeded, nil},
		{"OnlySeenDegraded", []report{{deploykit.AppDegraded, crash}}, deploykit.DeploymentSucceeded, nil},
		{"DegradedLater", []report{{deploykit.AppRunning, nil}, {deploykit.AppDegraded, crash}}, deploykit.DeploymentSucceeded, nil},
		{"Failed", []report{{deploykit.AppFailed, crash}}, deploykit.DeploymentFailed, crash},
		{"FailedForAnotherReason", []report{{deploykit.AppFailed, slow}, {deploykit.AppFailed, crash}}, deploykit.DeploymentFailed, crash},
		{"SlowThenRunning", []report{{deploykit.AppFailed, slow}, {deploykit.AppRunning, nil}}, deploykit.DeploymentSucceeded, nil},
		{"NeverFailsOnceItSucceeded", []report{{deploykit.AppRunning, nil}, {deploykit.AppFailed, crash}}, deploykit.DeploymentSucceeded, nil},
		{"RemovedByNobody", []report{{deploykit.AppRemoved, nil}}, deploykit.DeploymentInProgress, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newAppFixture(t)
			app := f.mustApp(t, "A")
			d := f.mustNewest(t, app)
			var last *deploykit.AppState
			for _, r := range tt.reports {
				last = f.mustRecord(t, app, d, r.phase, r.problem)
			}
			got := f.mustNewest(t, app)
			if got.Status != tt.status || !reflect.DeepEqual(got.Problem, tt.problem) {
				t.Fatalf("status=%s problem=%+v, want %s %+v", got.Status, got.Problem, tt.status, tt.problem)
			}
			if ended := !got.EndedAt.IsZero(); ended != (tt.status != deploykit.DeploymentInProgress) {
				t.Errorf("EndedAt=%v for %s", got.EndedAt, got.Status)
			}
			app.State = last
			f.mustStoredApp(t, app)
		})
	}

	for name, reports := range map[string][2]report{
		"Succeeded": {{deploykit.AppRunning, nil}, {deploykit.AppDegraded, crash}},
		"Failed":    {{deploykit.AppFailed, slow}, {deploykit.AppFailed, crash}},
	} {
		t.Run("EndsOnce/"+name, func(t *testing.T) {
			f := newAppFixture(t)
			app := f.mustApp(t, "A")
			d := f.mustNewest(t, app)
			f.mustRecord(t, app, d, reports[0].phase, reports[0].problem)
			ended := f.mustDeployment(t, d).EndedAt
			f.db.Now = func() time.Time { return ended.Add(time.Minute) }
			f.mustRecord(t, app, d, reports[1].phase, reports[1].problem)
			if got := f.mustDeployment(t, d); !got.EndedAt.Equal(ended) {
				t.Errorf("EndedAt=%v after another report, want %v", got.EndedAt, ended)
			}
		})
	}

	t.Run("LateSuccessOfASupersededDeployment", func(t *testing.T) {
		f := newAppFixture(t)
		withLongerHistory := f.mustApp(t, "B")
		for range deploykit.MaxRollbacks + 2 {
			f.mustRecord(t, withLongerHistory, f.mustDeploy(t, withLongerHistory, "1.1"), deploykit.AppRunning, nil)
		}
		app := f.mustApp(t, "A")
		first := f.mustNewest(t, app)
		second := f.mustDeploy(t, app, "2.0")
		f.mustRecord(t, app, first, deploykit.AppRunning, nil)
		if got := f.mustDeployment(t, first); got.Status != deploykit.DeploymentSucceeded || !got.HasPlan {
			t.Errorf("first=%+v, want succeeded with its plan, since the server goes back to it", got)
		}
		if got := f.mustDeployment(t, second); got.Status != deploykit.DeploymentInProgress || !got.HasPlan {
			t.Errorf("second=%+v, want in progress with its plan", got)
		}
	})

	t.Run("AnOutageDoesNotReplaceWhyItFailed", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		first := f.mustNewest(t, app)
		f.mustRecord(t, app, first, deploykit.AppFailed, crash)
		for _, code := range []deploykit.AppProblemCode{deploykit.ProblemNoEngine, deploykit.ProblemNoRecord} {
			outage := &deploykit.AppProblem{Code: code}
			f.mustRecord(t, app, first, deploykit.AppFailed, outage)
			if got := f.mustDeployment(t, first); !reflect.DeepEqual(got.Problem, crash) {
				t.Errorf("deployment's problem=%v, want %v", got.Problem, crash)
			}
			got, err := f.apps.FindAppByID(t.Context(), f.org.ID, app.ID)
			if err != nil || !reflect.DeepEqual(got.State.Problem, outage) {
				t.Errorf("app's state=%+v, %v; want the outage", got.State, err)
			}
		}
	})

	t.Run("LateFailureOfASupersededDeployment", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		first := f.mustNewest(t, app)
		f.mustDeploy(t, app, "2.0")
		f.mustRecord(t, app, first, deploykit.AppFailed, crash)
		if got := f.mustDeployment(t, first); got.Status != deploykit.DeploymentSuperseded {
			t.Errorf("first=%s, want superseded", got.Status)
		}
	})

	t.Run("AnotherAppsDeployment", func(t *testing.T) {
		f := newAppFixture(t)
		a, b := f.mustApp(t, "A"), f.mustApp(t, "B")
		ofB := f.mustNewest(t, b)
		f.mustRecord(t, a, ofB, deploykit.AppRunning, nil)
		if got := f.mustDeployment(t, ofB); got.Status != deploykit.DeploymentInProgress {
			t.Errorf("B's deployment=%s after a report about A", got.Status)
		}
	})

	t.Run("ErrAnotherServer", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		app = f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
		elsewhere := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
		for _, serverID := range []deploykit.ServerID{elsewhere.ID, {}} {
			err := f.serverApps.RecordAppState(t.Context(), f.org.ID, serverID, &deploykit.AppState{AppID: app.ID, Phase: deploykit.AppRemoved})
			mustCode(t, err, deploykit.ENOTFOUND)
		}
		f.mustStoredApp(t, app)
	})

	t.Run("RemovedAppIsForgotten", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustAppAt(t, "A", []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}})
		f.mustCreateDeployment(t, app, &deploykit.Deployment{AppID: app.ID, Version: "1.0", RollbackTo: f.mustNewest(t, app).ID})
		f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
		d := f.mustNewest(t, app)
		f.mustRecord(t, app, d, deploykit.AppRemoving, nil)
		if n := sqlitetest.MustCountRows(t, f.db, "apps"); n != 1 {
			t.Fatal("forgotten before the server removed it")
		}
		f.mustRecord(t, app, d, deploykit.AppRemoved, nil)
		f.mustNoApps(t)
	})
}

func TestApps_LeaveEachOtherAlone(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	domains := []deploykit.AppDomain{{Name: "web", Host: "other.example.com"}}
	other := f.mustAppAt(t, "Other", domains)
	d := f.mustNewest(t, other)
	mustBeAsBefore := func(tb testing.TB) {
		tb.Helper()
		f.mustStoredApp(tb, other)
		mustStored(tb, d)(f.deployments.FindDeploymentByID(tb.Context(), f.org.ID, other.ID, d.ID))
		err := f.apps.CreateApp(tb.Context(), f.org.ID, &deploykit.App{ServerID: f.server.ID, Name: "Third", Domains: domains}, &deploykit.Deployment{}, newPlan("1.0"))
		mustFieldError(tb, err, deploykit.ECONFLICT, "domains.web.host", deploykit.FieldTaken, "Another app on this server uses this domain.")
	}

	app := f.mustApp(t, "A")
	f.mustRecord(t, app, f.mustDeploy(t, app, "2.0"), deploykit.AppRunning, nil)
	mustBeAsBefore(t)

	f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
	f.mustRecord(t, app, f.mustNewest(t, app), deploykit.AppRemoved, nil)
	mustBeAsBefore(t)
}

func TestApps_HoldAnOldAddressUntilADeploymentWithoutItSucceeds(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	at := func(port int) []deploykit.AppDomain {
		return []deploykit.AppDomain{{Name: "web", Host: "10.0.0.1", HostPort: port}}
	}
	isFree := func(port int) bool {
		t.Helper()
		app := &deploykit.App{ServerID: f.server.ID, Name: "Probe", Domains: at(port)}
		err := f.apps.CreateApp(t.Context(), f.org.ID, app, &deploykit.Deployment{}, newPlan("1.0"))
		if deploykit.ErrorCode(err) == deploykit.ECONFLICT {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
		if err := f.apps.ForgetApp(t.Context(), f.org.ID, app.ID); err != nil {
			t.Fatal(err)
		}
		return true
	}

	app := f.mustAppAt(t, "A", at(3000))
	f.mustRecord(t, app, f.mustNewest(t, app), deploykit.AppRunning, nil)

	moved := &deploykit.Deployment{AppID: app.ID, Version: "1.0", Domains: at(3001)}
	f.mustCreateDeployment(t, app, moved)
	if isFree(3000) || isFree(3001) {
		t.Error("an address is free while the app moves between them")
	}
	f.mustRecord(t, app, moved, deploykit.AppFailed, nil)
	if isFree(3000) {
		t.Error("the address the app went back to is free")
	}

	again := &deploykit.Deployment{AppID: app.ID, Version: "1.0", Domains: at(3002)}
	f.mustCreateDeployment(t, app, again)
	f.mustRecord(t, app, moved, deploykit.AppRunning, nil)
	if isFree(3001) || isFree(3002) {
		t.Error("an address is free after a late success, while the app moves on to the next")
	}
	f.mustRecord(t, app, again, deploykit.AppRunning, nil)
	if !isFree(3000) || !isFree(3001) {
		t.Error("the old addresses are still held")
	}
	if isFree(3002) {
		t.Error("the app's own address is free")
	}
}

type appFixture struct {
	db          *sqlite.DB
	user        *deploykit.User
	org         *deploykit.Organization
	connection  *deploykit.Connection
	server      *deploykit.Server
	key         deploykit.Key
	apps        *sqlite.AppService
	deployments *sqlite.DeploymentService
	serverApps  *sqlite.ServerAppService
	servers     *sqlite.ServerService
}

func newAppFixture(tb testing.TB) *appFixture {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	user := mustUser(tb, db, "jo@example.com")
	org := MustCreateOrganization(tb, context.Background(), db, "Acme", user.ID)
	key := deploykit.NewKey()
	sealer := mustSealer(tb, key)
	connection := mustConnection(tb, sqlite.NewConnectionService(db, sealer), org.ID, "hetzner", "A")
	return &appFixture{
		db:          db,
		user:        user,
		org:         org,
		connection:  connection,
		server:      mustServer(tb, db, org.ID, connection.ID, "web-1"),
		key:         key,
		apps:        sqlite.NewAppService(db, sealer),
		deployments: sqlite.NewDeploymentService(db, sealer),
		serverApps:  sqlite.NewServerAppService(db, sealer),
		servers:     sqlite.NewServerService(db),
	}
}

func newPlan(version string) *deploykit.DeploymentPlan {
	return &deploykit.DeploymentPlan{
		Template: &deploykit.Template{Slug: "app", Version: version},
		Answers:  map[string]string{"TITLE": "Mine"},
		Secrets:  map[string]string{"SECRET": "hunter2-" + version},
		Needs:    map[string]string{},
		Spec: &deploykit.AppSpec{
			Containers: []deploykit.TemplateContainer{{Name: "web", Image: "app:" + version}},
		},
	}
}

func (f *appFixture) mustOtherOrganization(tb testing.TB) *deploykit.Organization {
	tb.Helper()
	return MustCreateOrganization(tb, context.Background(), f.db, "Other", mustUser(tb, f.db, "bo@example.com").ID)
}

func (f *appFixture) mustApp(tb testing.TB, name string) *deploykit.App {
	tb.Helper()
	return f.mustAppAt(tb, name, nil)
}

func (f *appFixture) mustAppAt(tb testing.TB, name string, domains []deploykit.AppDomain, ports ...deploykit.AppPort) *deploykit.App {
	tb.Helper()
	app := &deploykit.App{ServerID: f.server.ID, Name: name, Template: "app", Domains: domains, Ports: ports}
	if err := f.apps.CreateApp(context.Background(), f.org.ID, app, &deploykit.Deployment{Version: "1.0"}, newPlan("1.0")); err != nil {
		tb.Fatal(err)
	}
	return app
}

func (f *appFixture) mustUpdate(tb testing.TB, app *deploykit.App, upd deploykit.AppUpdate) *deploykit.App {
	tb.Helper()
	got, err := f.apps.UpdateApp(context.Background(), f.org.ID, app.ID, upd)
	if err != nil {
		tb.Fatal(err)
	}
	return got
}

func (f *appFixture) mustDeploy(tb testing.TB, app *deploykit.App, version string) *deploykit.Deployment {
	tb.Helper()
	d := &deploykit.Deployment{AppID: app.ID, Version: version, Domains: app.Domains, Ports: app.Ports}
	f.mustCreateDeployment(tb, app, d)
	return d
}

func (f *appFixture) mustCreateDeployment(tb testing.TB, app *deploykit.App, d *deploykit.Deployment) {
	tb.Helper()
	if err := f.deployments.CreateDeployment(context.Background(), f.org.ID, f.mustNewest(tb, app).ID, d, newPlan(d.Version)); err != nil {
		tb.Fatal(err)
	}
}

func (f *appFixture) mustDeployment(tb testing.TB, d *deploykit.Deployment) *deploykit.Deployment {
	tb.Helper()
	d, err := f.deployments.FindDeploymentByID(context.Background(), f.org.ID, d.AppID, d.ID)
	if err != nil {
		tb.Fatal(err)
	}
	return d
}

func (f *appFixture) mustNewest(tb testing.TB, app *deploykit.App) *deploykit.Deployment {
	tb.Helper()
	ds, _, err := f.deployments.FindDeployments(context.Background(), f.org.ID, app.ID, deploykit.DeploymentFilter{Limit: 1})
	if err != nil {
		tb.Fatal(err)
	}
	if len(ds) != 1 {
		tb.Fatalf("app %s has no deployment", app.ID)
	}
	return ds[0]
}

func (f *appFixture) mustRecord(tb testing.TB, app *deploykit.App, d *deploykit.Deployment, phase deploykit.AppPhase, problem *deploykit.AppProblem) *deploykit.AppState {
	tb.Helper()
	state := &deploykit.AppState{AppID: app.ID, DeploymentID: d.ID, Phase: phase, Problem: problem}
	if err := f.serverApps.RecordAppState(context.Background(), f.org.ID, app.ServerID, state); err != nil {
		tb.Fatal(err)
	}
	return state
}

func (f *appFixture) mustStoredApp(tb testing.TB, want *deploykit.App) {
	tb.Helper()
	mustStored(tb, want)(f.apps.FindAppByID(context.Background(), f.org.ID, want.ID))
}

func (f *appFixture) mustNoApps(tb testing.TB) {
	tb.Helper()
	for _, table := range []string{"apps", "deployments", "app_addresses"} {
		if n := sqlitetest.MustCountRows(tb, f.db, table); n != 0 {
			tb.Fatalf("%s=%d, want none left", table, n)
		}
	}
}

func mustPlanText(tb testing.TB, db *sqlite.DB) string {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	return strings.Join(mustQueryStrings(tb, tx, `SELECT CAST(plan AS TEXT) || version || domains || ports FROM deployments`), "\n")
}
