package docker_test

import (
	"context"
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

func TestEngine_VersionGivesUpOnADockerThatNeverAnswers(t *testing.T) {
	t.Parallel()
	asked := make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()
	e := docker.NewEngine("tcp://"+srv.Listener.Addr().String(), t.TempDir())
	if err := e.Open(); err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	watching, stopWatching := context.WithCancel(t.Context())
	defer stopWatching()
	go e.WatchContainers(watching, func(deploykit.AppID) {})
	<-asked

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	gaveUp := make(chan error, 1)
	go func() {
		_, err := e.Version(ctx)
		gaveUp <- err
	}()
	select {
	case err := <-gaveUp:
		if err == nil {
			t.Error("a Docker that never answers has a version")
		}
	case <-time.After(5 * time.Second):
		t.Error("Version waits past its deadline, which keeps the agent from connecting")
	}
}
