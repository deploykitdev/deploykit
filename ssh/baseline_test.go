package ssh

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

var dockerOn = deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn, "firewall": "on"}

func TestAgentService_Apps_Apply_Baseline(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	apps := d.Apps(org, srv.ID)

	spec := specOf()
	if err := apps.Apply(t.Context(), spec); err != nil || len(a.baseline.applied) != 0 {
		t.Fatalf("err=%v applied=%v, want a spec without a baseline to leave the server's alone", err, a.baseline.applied)
	}
	spec.Baseline = dockerOn
	if err := apps.Apply(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.baseline.applied, []deploykit.Baseline{dockerOn}) {
		t.Errorf("applied %v, want an item the agent may not know passed on too", a.baseline.applied)
	}

	applied := len(a.apps.applied)
	a.baseline.set(func() { a.baseline.err = errors.New("no space left on device") })
	if err := apps.Apply(t.Context(), spec); deploykit.ErrorCode(err) != deploykit.EINTERNAL {
		t.Errorf("err=%v, want it told that the baseline wasn't saved", err)
	}
	if len(a.apps.applied) != applied+1 {
		t.Error("a baseline that couldn't be saved held back the apps")
	}
}

func TestAgentService_Apps_Apply_AppsReachAnAgentFromBeforeBaselines(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	a.baseline.set(func() {
		a.baseline.err = &opError{Code: codeSpecNotUnderstood, Message: `json: unknown field "baseline"`}
	})
	spec := specOf()
	spec.Baseline = dockerOn
	if err := d.Apps(org, srv.ID).Apply(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if last := a.apps.applied[len(a.apps.applied)-1]; last.Baseline != nil || !reflect.DeepEqual(last.Apps, spec.Apps) {
		t.Errorf("applied %+v, want the apps without the baseline", last)
	}
	if spec.Baseline == nil {
		t.Error("the caller's spec was changed")
	}
}

func TestAgentService_WatchBaseline(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	want := []*deploykit.BaselineReport{
		{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineFailed, Since: time.Now().UTC().Round(0), Problem: deploykit.BaselineNoSpace, Output: "a\nb", NextAttemptAt: time.Now().UTC().Round(0)},
		{Item: deploykit.BaselineTimeSync, Want: deploykit.BaselineOn, State: deploykit.BaselineOK, Since: time.Now().UTC().Round(0)},
	}
	a.baseline.reports = want
	enough := errors.New("enough")
	var got []*deploykit.BaselineReport
	report := func(reports []*deploykit.BaselineReport) error {
		got = reports
		return enough
	}
	if err := d.WatchBaseline(t.Context(), org, srv.ID, report); !errors.Is(err, enough) || !reflect.DeepEqual(got, want) {
		t.Errorf("err=%v got=%+v", err, got)
	}
	for _, orgID := range []deploykit.OrganizationID{other, {}} {
		if err := d.WatchBaseline(t.Context(), orgID, srv.ID, report); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Errorf("under organization %q: err=%v, want ENOTFOUND", orgID, err)
		}
	}
}

func TestAgentService_NothingInterruptsAFix(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	a.baseline.set(func() { a.baseline.fixing = true })
	if _, err := d.InstallUpdates(t.Context(), org, srv.ID); !errors.Is(err, errInstallingPackages) {
		t.Errorf("updates: err=%v, want %v", err, errInstallingPackages)
	}
	if err := d.Reboot(t.Context(), org, srv.ID); !errors.Is(err, errInstallingPackages) || a.machine.rebootCount() != 0 {
		t.Errorf("reboot: err=%v after %d reboots, want %v", err, a.machine.rebootCount(), errInstallingPackages)
	}
	a.baseline.set(func() { a.baseline.fixing = false })
	if err := d.Reboot(context.Background(), org, srv.ID); err != nil {
		t.Fatal(err)
	}
}
