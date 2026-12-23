package multipass_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/multipass"
)

// TestCloud_Integration launches a real instance, so it runs only with
// DEPLOYKIT_TEST_MULTIPASS=1, and takes a minute or more.
func TestCloud_Integration(t *testing.T) {
	if os.Getenv("DEPLOYKIT_TEST_MULTIPASS") != "1" {
		t.Skip("set DEPLOYKIT_TEST_MULTIPASS=1 to launch a Multipass instance")
	}
	t.Parallel()
	ctx := context.Background()
	sc, ok := multipass.NewProvider().Connect(nil).(deploykit.ServerCloud)
	if !ok {
		t.Fatal("Cloud isn't a ServerCloud")
	}
	if err := sc.Verify(ctx); err != nil {
		t.Fatal(err)
	}

	id := deploykit.NewID[deploykit.Server](&deploykit.IDGenerator{}, time.Now())
	t.Cleanup(func() {
		if err := sc.DeleteServer(context.Background(), id); err != nil && deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Errorf("clean up: %v", err)
		}
	})
	start := time.Now()
	if _, err := sc.CreateServer(ctx, deploykit.ServerRequest{ID: id, Name: "test", Region: "local", Size: "small"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.CreateServer(ctx, deploykit.ServerRequest{ID: id, Name: "test", Region: "local", Size: "small"}); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Fatalf("second CreateServer: err=%v, want ECONFLICT", err)
	}

	for {
		cs, err := sc.FindServer(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if cs.Running && cs.IPv4.IsValid() {
			t.Logf("running at %s after %s", cs.IPv4, time.Since(start).Round(time.Second))
			break
		}
		if time.Since(start) > 10*time.Minute {
			t.Fatalf("not running with an address after 10 minutes: %+v", cs)
		}
		time.Sleep(2 * time.Second)
	}

	if err := sc.DeleteServer(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.FindServer(ctx, id); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
		t.Fatalf("FindServer after delete: err=%v, want ENOTFOUND", err)
	}
	if err := sc.DeleteServer(ctx, id); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
		t.Fatalf("second DeleteServer: err=%v, want ENOTFOUND", err)
	}
}
