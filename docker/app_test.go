package docker_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
)

func TestApp(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("starts containers")
	}
	if err := exec.Command("docker", "compose", "ls").Run(); err != nil {
		t.Skip("Docker isn't running")
	}

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		app, logs := newApp(t, newNotes("docker-test-ok"))
		if err := app.Open(t.Context()); err != nil {
			t.Fatalf("%v\n%s", err, logs)
		}
		url := app.URL("web")
		want := "Mine " + url + " " + app.Value("ADMIN_PASSWORD") + " ${TITLE}\nprice=$5 footer=unset\n"
		if got := get(t, url); got != want {
			t.Errorf("page=%q, want %q", got, want)
		}

		second, _ := newApp(t, newNotes("docker-test-ok"))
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
		mustLeaveNothing(t, app)
	})

	t.Run("ErrServiceFails", func(t *testing.T) {
		t.Parallel()
		notes := newNotes("docker-test-fails")
		notes.Containers[0].Command = []string{"sh", "-c", "echo it broke; exit 3"}
		app, logs := newApp(t, notes)
		if err := app.Open(t.Context()); err == nil {
			t.Error("a failed migration passed")
		}
		if !strings.Contains(logs.String(), "[migrate] it broke\n") {
			t.Errorf("the failed service's logs aren't shown:\n%s", logs)
		}
		if err := app.Close(); err != nil {
			t.Fatal(err)
		}
		mustLeaveNothing(t, app)
	})

	t.Run("ErrDomainPortWrong", func(t *testing.T) {
		t.Parallel()
		notes := newNotes("docker-test-port")
		notes.Domains[0].Port = 9999
		notes.Needs = nil
		notes.Containers = notes.Containers[1:]
		notes.Containers[0].DependsOn = nil
		app, _ := newApp(t, notes)
		const problem = "the domain web goes to port 9999 of web, and nothing answers on it"
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		app.Stage = func(stage string) {
			if stage == "Waiting for web, port 9999 doesn't answer yet" {
				cancel()
			}
		}
		err := app.Open(ctx)
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("err=%v", err)
		}
	})

	t.Run("ErrStartTimeout", func(t *testing.T) {
		t.Parallel()
		app, _ := newApp(t, newNotes("docker-test-timeout"))
		app.StartTimeout = time.Nanosecond
		err := app.Open(t.Context())
		var failed *docker.StartError
		if !errors.As(err, &failed) || !failed.TimedOut || err.Error() != "Notes didn't start: its services didn't get ready within 1ns" {
			t.Errorf("err=%v", err)
		}
	})
}

func newNotes(slug string) *deploykit.Template {
	return &deploykit.Template{
		Slug:    slug,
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
					exec httpd -f -p 8080 -h /tmp`},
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

func newApp(tb testing.TB, t *deploykit.Template) (*docker.App, *strings.Builder) {
	tb.Helper()
	app := docker.NewApp(t, map[string]string{"TITLE": "Mine"})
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

func mustLeaveNothing(tb testing.TB, app *docker.App) {
	tb.Helper()
	filter := "label=com.docker.compose.project=" + app.Project()
	for _, args := range [][]string{
		{"ps", "--all", "--quiet", "--filter", filter},
		{"volume", "ls", "--quiet", "--filter", filter},
		{"network", "ls", "--quiet", "--filter", filter},
	} {
		out, err := exec.Command("docker", args...).Output()
		if err != nil {
			tb.Fatal(err)
		}
		if len(out) > 0 {
			tb.Errorf("docker %s still lists:\n%s", args[0], out)
		}
	}
}
