//go:build unix

package linux_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/linux"
)

func TestAppRecordStore(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "apps")
	store := linux.NewAppRecordStore(dir)
	var ids deploykit.IDGenerator
	id := deploykit.NewID[deploykit.App](&ids, time.Now())
	want := &deploykit.AppRecord{
		Live:    deploykit.NewID[deploykit.Deployment](&ids, time.Now()),
		Attempt: deploykit.NewID[deploykit.Deployment](&ids, time.Now()),
		Good:    map[string]string{"web": "93edf5c755cde4eb"},
		Problem: &deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "web", ExitCode: new(3)},
	}

	if got, err := store.LoadAppRecord(id); got != nil || err != nil {
		t.Errorf("record=%+v err=%v before any was saved", got, err)
	}
	for range 2 {
		if err := store.SaveAppRecord(id, want); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := linux.NewAppRecordStore(dir).LoadAppRecord(id); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("record=%+v err=%v, want %+v", got, err, want)
	}
	for range 2 {
		if err := store.DeleteAppRecord(id); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
		t.Errorf("left=%v err=%v", left, err)
	}
}

func TestAppSpecStore_WritesOnlyAChange(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "apps")
	store := linux.NewAppSpecStore(dir)
	spec := &deploykit.AppSpec{AppID: deploykit.NewID[deploykit.App](&deploykit.IDGenerator{}, time.Now()), Want: deploykit.WantRunning}
	path := filepath.Join(dir, spec.AppID.String()+".json")
	save := func() os.FileInfo {
		t.Helper()
		if err := store.SaveAppSpec(spec); err != nil {
			t.Fatal(err)
		}
		saved, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}

	first := save()
	if again := save(); !os.SameFile(first, again) {
		t.Error("the same spec was written twice")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	save()
	if got, err := store.LoadAppSpec(spec.AppID); err != nil || got.Want != spec.Want {
		t.Errorf("a damaged file saved over: %+v, %v", got, err)
	}
	spec.Want = deploykit.WantStopped
	save()
	if got, err := store.LoadAppSpec(spec.AppID); err != nil || got.Want != deploykit.WantStopped {
		t.Errorf("a changed spec saved: %+v, %v", got, err)
	}
}

func TestAppSpecStore(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "apps")
	store := linux.NewAppSpecStore(dir)
	if ids, err := store.FindSavedApps(); len(ids) > 0 || err != nil {
		t.Errorf("ids=%v err=%v before any was saved", ids, err)
	}

	var ids deploykit.IDGenerator
	want := &deploykit.AppSpec{
		AppID:        deploykit.NewID[deploykit.App](&ids, time.Now()),
		DeploymentID: deploykit.NewID[deploykit.Deployment](&ids, time.Now()),
		Want:         deploykit.WantRunning,
		Containers:   []deploykit.TemplateContainer{{Name: "web", Image: "shop:1", Environment: []deploykit.TemplateEnv{{Name: "SECRET", Value: new("s3cret")}}}},
	}
	for range 2 {
		if err := store.SaveAppSpec(want); err != nil {
			t.Fatal(err)
		}
	}
	for path, mode := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, want.AppID.String()+".json"): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: info=%v err=%v, want mode %o", path, info, err, mode)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".app-1234"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}

	store = linux.NewAppSpecStore(dir)
	if ids, err := store.FindSavedApps(); err != nil || len(ids) != 1 || ids[0] != want.AppID {
		t.Errorf("ids=%v err=%v, want %s", ids, err, want.AppID)
	}
	if got, err := store.LoadAppSpec(want.AppID); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("spec=%+v err=%v, want %+v", got, err, want)
	}
	for range 2 {
		if err := store.DeleteAppSpec(want.AppID); err != nil {
			t.Fatal(err)
		}
	}
	if ids, err := store.FindSavedApps(); err != nil || len(ids) > 0 {
		t.Errorf("ids=%v err=%v after it was deleted", ids, err)
	}
}
