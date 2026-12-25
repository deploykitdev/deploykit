package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit/agentdist"
	dkhttp "github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/inmem"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
)

const hung = 10 * time.Minute

func TestMain(m *testing.M) {
	http.DefaultTransport.(*http.Transport).DialContext = (&net.Dialer{Timeout: hung}).DialContext
	m.Run()
}

func giveRequestsTime(srv *dkhttp.Server) {
	srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout = hung, hung, hung
}

func TestRun_Version(t *testing.T) {
	t.Parallel()

	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"deploykit", "version"}, noEnv, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), version+"\n"; got != want {
		t.Fatalf("stdout=%q, want %q", got, want)
	}
}

func TestRun_UnknownCommand(t *testing.T) {
	t.Parallel()

	err := run(context.Background(), []string{"deploykit", "nope"}, noEnv, io.Discard, io.Discard)
	if got, want := fmt.Sprint(err), `unknown command "nope"`; got != want {
		t.Fatalf("err=%q, want %q", got, want)
	}
}

func TestServe_CreatesDatabase(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	startServerIn(t, dataDir, noEnv)

	if _, err := os.Stat(filepath.Join(dataDir, "deploykit.db")); err != nil {
		t.Fatal(err)
	}
}

func noEnv(string) string { return "" }

func mustAgentDist(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"version": version}
	for _, arch := range agentdist.Arches() {
		files[agentdist.Name(arch)] = "agent " + arch
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const unreachableCatalog = "http://127.0.0.1:1/catalog.zip"

func startServer(t *testing.T, flags ...string) (url, dataDir string) {
	t.Helper()
	dataDir = newDataDir(t)
	return startServerIn(t, dataDir, noEnv, flags...), dataDir
}

func newDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	sqlitetest.MustWriteMigrated(t, filepath.Join(dir, "deploykit.db"))
	return dir
}

func startServerIn(t *testing.T, dataDir string, getenv func(string) string, flags ...string) (url string) {
	t.Helper()
	return startServerLogging(t, dataDir, getenv, nil, flags...)
}

func startServerLogging(t *testing.T, dataDir string, getenv func(string) string, log func(line string), flags ...string) (url string) {
	t.Helper()
	agentDist := mustAgentDist(t)
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		args := append([]string{"--http", "127.0.0.1:0", "--data", dataDir, "--agent-dist", agentDist, "--catalog-url", unreachableCatalog}, flags...)
		err := runServe(ctx, args, getenv, pw, newStoppedRateLimiter(), giveRequestsTime)
		pw.CloseWithError(fmt.Errorf("runServe returned: %v", err))
		done <- err
	}()
	t.Cleanup(func() {
		// Shutdown waits 5 seconds for a connection that never sent a
		// request (net/http.Server.closeIdleConns), as the client's spares do.
		http.DefaultClient.CloseIdleConnections()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("runServe: %v", err)
		}
	})

	urls := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			if _, u, ok := strings.Cut(sc.Text(), "msg=listening url="); ok {
				urls <- u
				break
			}
		}
		if log != nil {
			for sc.Scan() {
				log(sc.Text())
			}
		}
		io.Copy(io.Discard, pr) // keep later log lines from blocking the server
		close(urls)
	}()
	if url = <-urls; url == "" {
		t.Fatal("serve exited before listening")
	}
	return url
}

func newStoppedRateLimiter() *inmem.RateLimiter {
	now := time.Now()
	limiter := inmem.NewRateLimiter()
	limiter.Now = func() time.Time { return now }
	return limiter
}

func mustEventually(tb testing.TB, what string, done func() bool) {
	tb.Helper()
	for deadline := time.Now().Add(time.Minute); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			tb.Fatalf("still waiting for %s", what)
		}
	}
}
