package sqlite_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestServerAppService_RecordBaseline(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	baselines := f.serverApps
	other := f.mustOtherOrganization(t)
	untouched := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
	since := storedNow()
	first := []*deploykit.BaselineReport{
		{Item: deploykit.BaselineSecurityUpdates, Want: deploykit.BaselineOff, State: deploykit.BaselineOK, Since: since},
		{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineFailed, Since: since, Problem: deploykit.BaselineNoSpace, Output: "a\nb", NextAttemptAt: since},
	}
	mustHave := func(id deploykit.ServerID, want []*deploykit.BaselineReport) {
		t.Helper()
		server, err := f.servers.FindServerByID(t.Context(), f.org.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(server.Baseline, want) {
			t.Errorf("baseline=%+v, want %+v", server.Baseline, want)
		}
	}

	if err := baselines.RecordBaseline(t.Context(), f.org.ID, f.server.ID, first); err != nil {
		t.Fatal(err)
	}
	mustHave(f.server.ID, first)
	mustHave(untouched.ID, nil)

	for _, orgID := range []deploykit.OrganizationID{other.ID, {}} {
		mustCode(t, baselines.RecordBaseline(t.Context(), orgID, f.server.ID, nil), deploykit.ENOTFOUND)
	}
	mustHave(f.server.ID, first)

	second := []*deploykit.BaselineReport{{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineOK, Since: since}}
	if err := baselines.RecordBaseline(t.Context(), f.org.ID, f.server.ID, second); err != nil {
		t.Fatal(err)
	}
	mustHave(f.server.ID, second)
	if err := f.servers.DeleteServer(t.Context(), f.org.ID, f.server.ID, f.server.Status); err != nil {
		t.Errorf("a server with a baseline can't be deleted: %v", err)
	}
}

func TestServerAppService_FindServerSpec_FollowsTheServersSettings(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	for _, on := range []bool{true, false} {
		mustUpdateServer(t, f.servers, f.org.ID, f.server.ID, deploykit.ServerUpdate{SecurityUpdates: &on})
		spec, err := f.serverApps.FindServerSpec(t.Context(), f.org.ID, f.server.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := deploykit.Baseline{deploykit.BaselineDocker: "on", deploykit.BaselineTimeSync: "on", deploykit.BaselineSecurityUpdates: "off"}
		if on {
			want[deploykit.BaselineSecurityUpdates] = "on"
		}
		if !reflect.DeepEqual(spec.Baseline, want) {
			t.Errorf("baseline=%v with security updates %v, want %v", spec.Baseline, on, want)
		}
	}
}

func TestServerAppService_FindServerSpec_AnUnreadableAppHoldsNothingElseBack(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	broken, fine := f.mustApp(t, "Broken"), f.mustApp(t, "Fine")
	mustExec(t, f.db, `UPDATE deployments SET plan = x'00' WHERE app_id = ?`, broken.ID.String())
	spec, err := f.serverApps.FindServerSpec(t.Context(), f.org.ID, f.server.ID)
	if err == nil || !strings.Contains(err.Error(), broken.ID.String()) {
		t.Errorf("err=%v, want it to name the app", err)
	}
	if spec == nil || spec.Baseline == nil || len(spec.Apps) != 1 || spec.Apps[0].AppID != fine.ID {
		t.Errorf("spec=%+v, want the baseline and the other app", spec)
	}
}
