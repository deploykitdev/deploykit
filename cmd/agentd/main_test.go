//go:build unix

package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
	"github.com/deploykitdev/deploykit/internal/enginetest"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
	"github.com/deploykitdev/deploykit/ssh"
)

func TestRun_KeepsAppsRunning(t *testing.T) {
	t.Parallel()
	host, err := docker.FindHost(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	engine := mustOpenEngine(t, host)
	enginetest.HoldNetworkSlot(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(home, ".deploykit-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	for _, dir := range []string{"etc/deploykit-agent", "var/lib/deploykit-agent", "root/.ssh"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(name string) string {
		return map[string]string{"DEPLOYKIT_AGENT_ROOT": root, "DOCKER_HOST": host}[name]
	}

	d := newDeploykit(t)
	if err := run(t.Context(), []string{"deploykit-agent", "setup", d.join}, getenv, nil, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	app := &deploykit.AppSpec{
		AppID:        newID[deploykit.App](),
		DeploymentID: newID[deploykit.Deployment](),
		Want:         deploykit.WantRunning,
		Containers: []deploykit.TemplateContainer{{
			Name: "web", Image: enginetest.Image, Command: []string{"sh", "-c", "cat /etc/greeting; exec sleep 600"},
			Mounts: []deploykit.TemplateMount{{File: "files/greeting", Path: "/etc/greeting", ReadOnly: true}},
		}},
		Files: []deploykit.TemplateFile{{Path: "files/greeting", Content: []byte("hello\n")}},
	}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, c := range mustFind(t, engine, app) {
			engine.DeleteContainer(ctx, c)
		}
		engine.DeleteNetworkAndFiles(ctx, app.AppID)
	})

	stop := runAgent(t, getenv)
	waitFor(t, "the agent to connect", func() bool {
		err := d.apps.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}})
		if err != nil && deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatal(err)
		}
		return err == nil
	})
	errRunning := errors.New("running")
	if err := d.apps.WatchApps(t.Context(), func(states []*deploykit.AppState) error {
		if len(states) > 0 && states[0].Phase == deploykit.AppRunning {
			return errRunning
		}
		return nil
	}); !errors.Is(err, errRunning) {
		t.Fatal(err)
	}
	waitFor(t, "the app's logs", func() bool {
		var said []string
		if err := d.apps.ReadLogs(t.Context(), app.AppID, deploykit.LogFilter{}, func(line *deploykit.LogLine) error {
			said = append(said, line.Text)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return slices.Equal(said, []string{"hello"})
	})

	stop()
	d.close()
	first := mustFind(t, engine, app)[0]
	if err := engine.DeleteContainer(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	stop = runAgent(t, getenv)
	var second *deploykit.Container
	waitFor(t, "the app to be repaired without deploykit", func() bool {
		found := mustFind(t, engine, app)
		if len(found) == 1 {
			second = found[0]
		}
		return len(found) == 1 && second.Status == deploykit.ContainerRunning
	})
	stop()

	uninstalled := filepath.Join(root, stateDir)
	if err := os.RemoveAll(uninstalled); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(engine.StopContainer(t.Context(), second, 0), engine.StartContainer(t.Context(), second)); err != nil {
		t.Errorf("uninstalling the agent took an app's files with it: %v", err)
	}
}

func runAgent(t *testing.T, getenv func(string) string) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- run(ctx, []string{"deploykit-agent", "run"}, getenv, nil, io.Discard, io.Discard) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(stop)
	return stop
}

type testDeploykit struct {
	apps  deploykit.AppRunner
	join  string
	close func()
}

func newDeploykit(t *testing.T) *testDeploykit {
	t.Helper()
	db := sqlitetest.MustOpenDB(t)
	user := &deploykit.User{Name: "Jo", Email: "jo@example.com"}
	if err := sqlite.NewUserService(db).CreateUser(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	org := &deploykit.Organization{Name: "Northwind", Type: deploykit.OrganizationShared}
	if err := sqlite.NewOrganizationService(db).CreateOrganization(t.Context(), org, user.ID); err != nil {
		t.Fatal(err)
	}
	agents := ssh.NewAgentService(deploykit.Keyring{Current: deploykit.NewKey()}, sqlite.NewServerService(db), sqlite.NewServerAgentService(db), sqlite.NewJobService(db), sqlite.NewMetricService(db))
	agents.Version = "1.0.0"
	agents.Keepalive = time.Hour
	agents.Builds = map[string]*io.SectionReader{runtime.GOARCH: io.NewSectionReader(strings.NewReader("build"), 0, 5)}
	agents.Client = func(r *http.Request) string { return r.RemoteAddr }
	srv := httptest.NewServer(agents.Handler())
	agents.URL = srv.URL
	if err := agents.Open(); err != nil {
		t.Fatal(err)
	}
	closed := false
	closeAll := func() {
		if closed {
			return
		}
		closed = true
		agents.Close()
		srv.CloseClientConnections()
		srv.Close()
	}
	t.Cleanup(closeAll)
	server := &deploykit.Server{Name: "web-1", Status: deploykit.ServerRunning}
	if err := agents.CreateServer(t.Context(), org.ID, server); err != nil {
		t.Fatal(err)
	}
	install, err := agents.Install(server, "")
	if err != nil {
		t.Fatal(err)
	}
	return &testDeploykit{apps: agents.Apps(org.ID, server.ID), join: install.Join, close: closeAll}
}

func mustOpenEngine(t *testing.T, host string) *docker.Engine {
	t.Helper()
	if testing.Short() {
		t.Skip("starts containers")
	}
	engine := docker.NewEngine(host, t.TempDir())
	if err := engine.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { engine.Close() })
	if err := engine.Ping(t.Context()); err != nil {
		t.Skip("Docker isn't running")
	}
	return engine
}

func mustFind(t *testing.T, engine *docker.Engine, app *deploykit.AppSpec) []*deploykit.Container {
	t.Helper()
	found, err := engine.FindContainers(context.Background(), app.AppID)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func newID[K deploykit.IDKind]() deploykit.ID[K] {
	return deploykit.NewID[K](&deploykit.IDGenerator{}, time.Now())
}
