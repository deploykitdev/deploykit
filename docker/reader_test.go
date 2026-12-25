package docker_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
)

func TestEngine_AsksDockerForFewAppsAtOnce(t *testing.T) {
	t.Parallel()
	var asking, most atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.47")
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/containers/json") {
			return
		}
		for now := asking.Add(1); ; {
			if seen := most.Load(); now <= seen || most.CompareAndSwap(seen, now) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		asking.Add(-1)
		io.WriteString(w, "[]")
	}))
	defer srv.Close()
	e := docker.NewEngine("tcp://"+srv.Listener.Addr().String(), t.TempDir())
	if err := e.Open(); err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	ids := &deploykit.IDGenerator{}
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if _, err := e.FindContainers(t.Context(), deploykit.NewID[deploykit.App](ids, time.Now())); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := most.Load(); n < 2 || n > 4 {
		t.Errorf("Docker was asked for %d apps at once, want several but at most 4", n)
	}
}
