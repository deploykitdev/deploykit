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
		Live:      deploykit.NewID[deploykit.Deployment](&ids, time.Now()),
		Deploying: deploykit.NewID[deploykit.Deployment](&ids, time.Now()),
		Good:      map[string]string{"web": "93edf5c755cde4eb"},
		Problem:   &deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "web", ExitCode: new(3)},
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
