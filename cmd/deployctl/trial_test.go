package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
	"github.com/deploykitdev/deploykit/internal/enginetest"
)

func TestTrial(t *testing.T) {
	t.Parallel()
	engine := mustOpenEngine(t)
	enginetest.HoldNetworkSlot(t)
	notes := newNotes()
	app, logs := mustTrial(t, engine, notes)
	if err := app.Open(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, logs)
	}
	url := app.URL("web")
	want := "Mine " + url + " " + app.Value("ADMIN_PASSWORD") + " ${TITLE}\nprice=$5 footer=unset\n"
	if got := get(t, url); got != want {
		t.Errorf("page=%q, want %q", got, want)
	}

	second, _ := mustTrial(t, engine, notes)
	if err := second.Open(t.Context()); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("second run: err=%v", err)
	}
	if err := second.Close(); err != nil {
		t.Error(err)
	}
	get(t, url)

	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	mustLeaveNothing(t, engine, app)
}

func TestTrial_ErrServiceFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		notes := newNotes()
		notes.Needs = nil
		engine := &fakeEngine{
			logs:    []*deploykit.LogLine{{Container: "migrate", Text: "it broke"}},
			started: func(c *deploykit.Container) { c.Status, c.ExitCode = deploykit.ContainerExited, new(3) },
		}
		app, logs := mustTrial(t, engine, notes)
		if err := app.Open(t.Context()); err == nil || err.Error() != "Notes didn't start: migrate ended with code 3" {
			t.Errorf("err=%v", err)
		}
		if got := logs.String(); got != "[migrate] it broke\n" {
			t.Errorf("logs=%q, want the failed service's", got)
		}
	})
}

func TestTrial_ErrDomainDoesNotAnswer(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		listen      bool
		stage, want string
	}{
		"NobodyListens": {false, "Waiting for web, port 8080 doesn't answer yet", "the domain web goes to port 8080 of web, and nothing answers on it"},
		"ServerError":   {true, "Waiting for web, port 8080 answers with 502 Bad Gateway", "the domain web goes to port 8080 of web, and it answers with 502 Bad Gateway"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			notes := newNotes()
			notes.Needs, notes.Containers = nil, notes.Containers[1:]
			notes.Containers[0].DependsOn = nil
			engine := &fakeEngine{}
			app, _ := mustTrial(t, engine, notes)
			engine.started = func(c *deploykit.Container) {
				c.Status = deploykit.ContainerHealthy
				if tt.listen {
					answerWith(t, app.URL("web"), http.StatusBadGateway)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			app.Stage = func(stage string) {
				if stage == tt.stage {
					cancel()
				}
			}
			if err := app.Open(ctx); err == nil || err.Error() != tt.want {
				t.Errorf("err=%v, want %q", err, tt.want)
			}
		})
	}
}

func answerWith(tb testing.TB, url string, status int) {
	l, err := net.Listen("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		tb.Error(err)
		return
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	tb.Cleanup(srv.Close)
}

func TestTrial_ErrMigrationStuck(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		notes := newNotes()
		notes.Needs = nil
		app, _ := mustTrial(t, &fakeEngine{}, notes)
		mustTimeOut(t, app, "Notes didn't start: migrate didn't get ready within 3m", 3*time.Minute+stuckMigrationGrace)
	})
}

func TestTrial_ErrStartTimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		app, _ := mustTrial(t, &fakeEngine{}, newNotes())
		mustTimeOut(t, app, "Notes didn't start: deploykit-db didn't get ready within 3m", 3*time.Minute)
	})
}

func mustTimeOut(tb testing.TB, app *trial, want string, after time.Duration) {
	tb.Helper()
	app.StartTimeout = 3 * time.Minute
	started := time.Now()
	err := app.Open(tb.Context())
	var failed *startError
	if !errors.As(err, &failed) || !failed.timedOut || err.Error() != want {
		tb.Errorf("err=%v, want %q", err, want)
	}
	if took := time.Since(started); took != after {
		tb.Errorf("gave up after %s, want %s", took, after)
	}
}

func TestTrial_ReservesItsPorts(t *testing.T) {
	t.Parallel()
	const firstEphemeralPortOnLinux = 32768
	notes := newNotes()
	notes.Ports = []deploykit.TemplatePort{
		{Name: "game", Container: "web", Port: 8081, Protocol: deploykit.ProtocolTCP},
		{Name: "voice", Container: "web", Port: 8082, Protocol: deploykit.ProtocolUDP},
	}
	app, _ := mustTrial(t, &fakeEngine{}, notes)
	if _, err := app.newFacts(); err != nil {
		t.Fatal(err)
	}
	for port, heldBy := range map[string]deploykit.Protocol{
		app.Port("game"):  deploykit.ProtocolUDP,
		app.Port("voice"): deploykit.ProtocolTCP,
		strings.TrimPrefix(app.URL("web"), "http://localhost:"): deploykit.ProtocolUDP,
	} {
		n, err := strconv.Atoi(port)
		if err != nil || n >= firstEphemeralPortOnLinux {
			t.Errorf("port %q may be given to an outgoing connection", port)
		}
		if second, err := listen(heldBy, n); !errors.Is(err, syscall.EADDRINUSE) {
			t.Errorf("port %d can be given to another trial: err=%v", n, err)
			second.Close()
		}
	}
	if err := app.Close(); err != nil || len(app.reservations) != 0 {
		t.Errorf("%d ports are still reserved, err=%v", len(app.reservations), err)
	}
}

const serveUntilStopped = "{ trap exit TERM; httpd -f -p 8080 -h /tmp & wait; }"

func newNotes() *deploykit.Template {
	return &deploykit.Template{
		Slug:    newSlug(),
		Name:    "Notes",
		Domains: []deploykit.TemplateDomain{{Name: "web", Container: "web", Port: 8080}},
		Needs: []deploykit.TemplateNeed{{
			Name: "db", Engine: deploykit.EnginePostgres, Version: "17",
			Extensions: []string{"pg_stat_statements"}, Locale: "C",
		}},
		Variables: []deploykit.TemplateVariable{
			{Name: "URL", From: "domains.web.url"},
			{Name: "DATABASE_URL", From: "needs.db.url"},
			{Name: "ADMIN_PASSWORD", Generate: &deploykit.TemplateSecret{Kind: deploykit.SecretPassword}},
			{Name: "TITLE", Ask: &deploykit.TemplateQuestion{Label: "Title"}},
			{Name: "FOOTER", Ask: &deploykit.TemplateQuestion{Label: "Footer", Optional: true}},
		},
		Containers: []deploykit.TemplateContainer{
			{
				Name:    "migrate",
				Image:   "postgres:17-alpine",
				RunOnce: true,
				Command: []string{
					"sh", "-c", `exec psql "$DATABASE_URL" -v ON_ERROR_STOP=1 "$@"`, "psql",
					"-c", "create table notes (id int)",
					"-c", "select count(*) from pg_stat_statements",
					"-c", "select 1 / count(*) as locale_is_c from pg_database where datname = current_database() and datcollate = 'C'",
				},
				Environment: []deploykit.TemplateEnv{{Name: "DATABASE_URL"}},
			},
			{
				Name:  "web",
				Image: "busybox:1.37",
				Command: []string{"sh", "-c", `cp /etc/notes/index.html /tmp/ &&
					echo "price=$PRICE footer=${FOOTER-unset}" >> /tmp/index.html &&
					` + serveUntilStopped},
				Environment: []deploykit.TemplateEnv{{Name: "PRICE", Value: new("$$5")}, {Name: "FOOTER"}},
				Mounts:      []deploykit.TemplateMount{{File: "templates/index.html", Path: "/etc/notes/index.html", ReadOnly: true}},
				DependsOn:   []deploykit.TemplateDependency{{Container: "migrate", Condition: deploykit.DependencyCompleted}},
				HealthCheck: &deploykit.TemplateHealthCheck{
					Test:     []string{"CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/"},
					Interval: time.Second,
				},
			},
		},
		Files: []deploykit.TemplateFile{{
			Path:    "templates/index.html",
			Content: []byte("${TITLE} ${URL} ${ADMIN_PASSWORD} $${TITLE}\n"),
		}},
	}
}

func newSlug() string { return "notes-" + strings.ToLower(rand.Text()) }

func mustOpenEngine(tb testing.TB) *docker.Engine {
	tb.Helper()
	if testing.Short() {
		tb.Skip("starts containers")
	}
	engine, err := openEngine(tb.Context(), withOwnCache(tb))
	enginetest.SkipWithoutDocker(tb, err)
	tb.Cleanup(func() { engine.Close() })
	return engine
}

func withOwnCache(tb testing.TB) (getenv func(string) string) {
	tb.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		tb.Fatal(err)
	}
	cache, err := os.MkdirTemp(home, ".deploykit-test-")
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { os.RemoveAll(cache) })
	return func(key string) string {
		if key == "XDG_CACHE_HOME" {
			return cache
		}
		return os.Getenv(key)
	}
}

func mustTrial(tb testing.TB, engine trialEngine, t *deploykit.Template) (*trial, *strings.Builder) {
	tb.Helper()
	app := newTrial(engine, t, map[string]string{"TITLE": "Mine"})
	var logs strings.Builder
	app.Logs = func(services []string, s string) { fmt.Fprintln(&logs, services, s) }
	tb.Cleanup(func() {
		if err := app.Close(); err != nil {
			tb.Error(err)
		}
	})
	return app, &logs
}

func get(tb testing.TB, url string) string {
	tb.Helper()
	res, err := http.Get(url)
	if err != nil {
		tb.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}

func mustLeaveNothing(tb testing.TB, engine trialEngine, app *trial) {
	tb.Helper()
	if left, err := isLeft(tb.Context(), engine, app.id); err != nil || left {
		tb.Errorf("left=%t err=%v", left, err)
	}
}
