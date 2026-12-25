package docker_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
)

func TestEngine_VersionKeepsItsDeadlineWhileDockerNeverAnswers(t *testing.T) {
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
	if _, err := e.Version(ctx); err == nil {
		t.Error("a Docker that never answers has a version")
	}
}
