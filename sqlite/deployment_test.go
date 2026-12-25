package sqlite_test

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestDeploymentService_CreateDeployment(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		first := f.mustNewest(t, app)
		app = f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantStopped)})

		next := &deploykit.Deployment{AppID: app.ID, Version: "2.0", Domains: []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}}}
		if err := f.deployments.CreateDeployment(t.Context(), f.org.ID, first.ID, next, newPlan("2.0")); err != nil {
			t.Fatal(err)
		}
		if got := f.mustDeployment(t, first); got.Status != deploykit.DeploymentSuperseded || got.EndedAt.IsZero() {
			t.Errorf("first=%+v, want superseded", got)
		}
		got, err := f.apps.FindAppByID(t.Context(), f.org.ID, app.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Want != deploykit.WantRunning {
			t.Errorf("Want=%s, want running: deploying a stopped app starts it", got.Want)
		}
		if len(got.Domains) != 1 || got.Domains[0] != next.Domains[0] {
			t.Errorf("Domains=%v, want the new deployment's", got.Domains)
		}
	})

	t.Run("ErrMadeFromAnOlderDeployment", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		first := f.mustNewest(t, app)
		second := f.mustDeploy(t, app, "2.0")
		for _, after := range []deploykit.DeploymentID{first.ID, {}} {
			err := f.deployments.CreateDeployment(t.Context(), f.org.ID, after, &deploykit.Deployment{AppID: app.ID}, newPlan("3.0"))
			mustCode(t, err, deploykit.ECONFLICT)
		}
		if got := f.mustNewest(t, app); got.ID != second.ID || got.Status != deploykit.DeploymentInProgress {
			t.Errorf("newest=%+v, want the second, still in progress", got)
		}
	})

	t.Run("OnlyOneOfARaceWins", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		first := f.mustNewest(t, app)
		var won atomic.Int32
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				err := f.deployments.CreateDeployment(t.Context(), f.org.ID, first.ID, &deploykit.Deployment{AppID: app.ID, Version: "2.0"}, newPlan("2.0"))
				if err == nil {
					won.Add(1)
				} else if deploykit.ErrorCode(err) != deploykit.ECONFLICT {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n := won.Load(); n != 1 {
			t.Fatalf("%d deployments won, want 1", n)
		}
	})

	t.Run("ErrRemovedApp", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		app = f.mustUpdate(t, app, deploykit.AppUpdate{Want: ptr(deploykit.WantRemoved)})
		err := f.deployments.CreateDeployment(t.Context(), f.org.ID, f.mustNewest(t, app).ID, &deploykit.Deployment{AppID: app.ID}, newPlan("2.0"))
		mustCode(t, err, deploykit.ECONFLICT)
		f.mustStoredApp(t, app)
	})

	t.Run("ErrInvalidAddress", func(t *testing.T) {
		f := newAppFixture(t)
		app := f.mustApp(t, "A")
		next := &deploykit.Deployment{AppID: app.ID, Domains: []deploykit.AppDomain{{Name: "web"}}}
		err := f.deployments.CreateDeployment(t.Context(), f.org.ID, f.mustNewest(t, app).ID, next, newPlan("2.0"))
		mustFieldError(t, err, deploykit.EINVALID, "domains.web.host", deploykit.FieldRequired, "Enter the address people open.")
		f.mustStoredApp(t, app)
	})

	t.Run("ErrAddressTaken", func(t *testing.T) {
		f := newAppFixture(t)
		taken := []deploykit.AppDomain{{Name: "web", Host: "a.example.com"}}
		f.mustAppAt(t, "A", taken)
		b := f.mustApp(t, "B")
		before := f.mustNewest(t, b)
		err := f.deployments.CreateDeployment(t.Context(), f.org.ID, before.ID, &deploykit.Deployment{AppID: b.ID, Domains: taken}, newPlan("2.0"))
		mustFieldError(t, err, deploykit.ECONFLICT, "domains.web.host", deploykit.FieldTaken, "Another app on this server uses this domain.")
		f.mustStoredApp(t, b)
		if got := f.mustNewest(t, b); got.ID != before.ID || got.Status != before.Status {
			t.Errorf("newest=%+v, want %+v", got, before)
		}
	})

	t.Run("Rollback", func(t *testing.T) {
		f := newAppFixture(t)
		a, b := f.mustApp(t, "A"), f.mustApp(t, "B")
		first, ofB := f.mustNewest(t, a), f.mustNewest(t, b)
		f.mustRecord(t, a, first, deploykit.AppRunning, nil)
		second := f.mustDeploy(t, a, "2.0")

		err := f.deployments.CreateDeployment(t.Context(), f.org.ID, second.ID, &deploykit.Deployment{AppID: a.ID, RollbackTo: ofB.ID}, newPlan("1.0"))
		mustCode(t, err, deploykit.ENOTFOUND)

		plan, err := f.deployments.FindDeploymentPlan(t.Context(), f.org.ID, first.AppID, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		back := &deploykit.Deployment{AppID: a.ID, Version: first.Version, RollbackTo: first.ID}
		if err := f.deployments.CreateDeployment(t.Context(), f.org.ID, second.ID, back, plan); err != nil {
			t.Fatal(err)
		}
		if got := f.mustNewest(t, a); got.ID != back.ID || got.RollbackTo != first.ID {
			t.Errorf("newest=%+v, want the rollback to the first", got)
		}
		spec, err := f.serverApps.FindServerSpec(t.Context(), f.org.ID, f.server.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := spec.Apps[0]; got.DeploymentID != back.ID || got.Containers[0].Image != "app:1.0" {
			t.Errorf("spec=%+v, want the old image under the new deployment's ID", got)
		}
	})
}

func TestDeployments_KeepTheirOrderWhenTheClockStepsBack(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	app := f.mustApp(t, "A")
	first := f.mustNewest(t, app)

	restarted := *f
	restarted.db = mustOpenAgain(t, f.db)
	restarted.db.Now = func() time.Time { return time.Now().Add(-time.Hour) }
	sealer := mustSealer(t, f.key)
	restarted.deployments = sqlite.NewDeploymentService(restarted.db, sealer)
	second := restarted.mustDeploy(t, app, "2.0")
	if second.ID.String() > first.ID.String() {
		t.Fatal("the IDs sort in order, so this tests nothing")
	}
	if got := f.mustNewest(t, app); got.ID != second.ID {
		t.Fatalf("newest=%s, want the one made last", got.Version)
	}
}

func TestDeploymentPlans_AreKeptForTheNewestTheLiveAndItsRollbacks(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	app := f.mustApp(t, "A")
	f.mustRecord(t, app, f.mustNewest(t, app), deploykit.AppRunning, nil)
	for range deploykit.MaxRollbacks + 2 {
		f.mustRecord(t, app, f.mustDeploy(t, app, "ok"), deploykit.AppRunning, nil)
	}
	f.mustRecord(t, app, f.mustDeploy(t, app, "bad"), deploykit.AppFailed, nil)
	f.mustDeploy(t, app, "superseded")
	f.mustRecord(t, app, f.mustDeploy(t, app, "live"), deploykit.AppRunning, nil)
	f.mustRecord(t, app, f.mustDeploy(t, app, "newest"), deploykit.AppFailed, nil)

	ds, n, err := f.deployments.FindDeployments(t.Context(), f.org.ID, app.ID, deploykit.DeploymentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if want := 1 + deploykit.MaxRollbacks + 2 + 4; n != want || len(ds) != want {
		t.Fatalf("deployments=%d n=%d, want the whole history of %d", len(ds), n, want)
	}
	succeeded := 0
	for i, d := range ds {
		want := i == 0
		if d.Status == deploykit.DeploymentSucceeded {
			succeeded++
			want = succeeded <= 1+deploykit.MaxRollbacks
		}
		if d.HasPlan != want {
			t.Errorf("%d. %s, %s: HasPlan=%v, want %v", i, d.Version, d.Status, d.HasPlan, want)
		}
	}
	oldest := ds[len(ds)-1]
	_, err = f.deployments.FindDeploymentPlan(t.Context(), f.org.ID, oldest.AppID, oldest.ID)
	mustCode(t, err, deploykit.ECONFLICT)
}

func TestDeploymentService_FindsOnlyTheAppsOwn(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	a, b := f.mustApp(t, "A"), f.mustApp(t, "B")
	for _, appID := range []deploykit.AppID{b.ID, {}} {
		_, err := f.deployments.FindDeploymentByID(t.Context(), f.org.ID, appID, a.DeploymentID)
		mustCode(t, err, deploykit.ENOTFOUND)
		_, err = f.deployments.FindDeploymentPlan(t.Context(), f.org.ID, appID, a.DeploymentID)
		mustCode(t, err, deploykit.ENOTFOUND)
	}
}

func TestDeploymentPlans_AreSealed(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	app := f.mustApp(t, "A")
	if stored := mustPlanText(t, f.db); strings.Contains(stored, "hunter2") {
		t.Error("a plan's secrets are stored in the open")
	}

	first := f.mustNewest(t, app)
	f.mustRecord(t, app, first, deploykit.AppRunning, nil)
	second := f.mustDeploy(t, app, "2.0")
	mustExec(t, f.db, `
		UPDATE deployments SET plan = (SELECT plan FROM deployments WHERE id = ?) WHERE id = ?
	`, first.ID.String(), second.ID.String())
	if _, err := f.deployments.FindDeploymentPlan(t.Context(), f.org.ID, second.AppID, second.ID); err == nil {
		t.Error("a plan copied to another deployment opens there")
	}
}

func TestDeploymentService_Reseal(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	app := f.mustApp(t, "A")
	d := f.mustNewest(t, app)

	keys := sqlite.NewKeyService(f.db)
	next := deploykit.NewKey()
	MustUseKeys(t, t.Context(), keys, f.key.ID())
	MustUseKeys(t, t.Context(), keys, next.ID(), f.key.ID())
	both := mustSealer(t, next, f.key)
	if _, err := sqlite.NewConnectionService(f.db, both).Reseal(t.Context()); err != nil {
		t.Fatal(err)
	}
	mustCode(t, keys.UseKeys(t.Context(), []string{next.ID()}), deploykit.ECONFLICT)

	s := sqlite.NewDeploymentService(f.db, both)
	if n, err := s.Reseal(t.Context()); err != nil || n != 1 {
		t.Fatalf("resealed %d, %v; want 1", n, err)
	}
	if n, err := s.Reseal(t.Context()); err != nil || n != 0 {
		t.Fatalf("second reseal: %d, %v; want 0", n, err)
	}
	MustUseKeys(t, t.Context(), keys, next.ID())
	plan, err := sqlite.NewDeploymentService(f.db, mustSealer(t, next)).FindDeploymentPlan(t.Context(), f.org.ID, d.AppID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Secrets["SECRET"]; got != "hunter2-1.0" {
		t.Fatalf("SECRET=%q", got)
	}
}

func TestDeployments_OutliveWhoMadeThem(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	app := f.mustApp(t, "A")
	bo := mustUser(t, f.db, "bo@example.com")
	d := &deploykit.Deployment{AppID: app.ID, Version: "2.0", CreatedBy: bo.ID}
	f.mustCreateDeployment(t, app, d)
	if got := f.mustDeployment(t, d); got.CreatedBy != bo.ID {
		t.Fatalf("CreatedBy=%s, want %s", got.CreatedBy, bo.ID)
	}
	mustExec(t, f.db, `DELETE FROM users WHERE id = ?`, bo.ID.String())
	if got := f.mustDeployment(t, d); !got.CreatedBy.IsZero() {
		t.Fatalf("CreatedBy=%s, want none", got.CreatedBy)
	}
}

func mustOpenAgain(tb testing.TB, db *sqlite.DB) *sqlite.DB {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	path := mustQueryStrings(tb, tx, `SELECT file FROM pragma_database_list WHERE name = 'main'`)[0]
	return sqlitetest.MustOpen(tb, path)
}

func mustExec(tb testing.TB, db *sqlite.DB, query string, args ...any) {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(query, args...); err != nil {
		tb.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
}
