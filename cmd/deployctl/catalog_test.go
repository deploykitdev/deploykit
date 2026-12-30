package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/enginetest"
)

const testCatalog = "testdata/catalog"

func runCommand(tb testing.TB, args ...string) (string, error) {
	tb.Helper()
	return runCommandIn(tb, func(string) string { return "" }, args...)
}

func runCommandIn(tb testing.TB, getenv func(string) string, args ...string) (string, error) {
	tb.Helper()
	var stdout bytes.Buffer
	err := run(tb.Context(), append([]string{"deployctl"}, args...), getenv, strings.NewReader(""), &stdout, io.Discard)
	return stdout.String(), err
}

func TestCatalogCheck(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		out, err := runCommand(t, "catalog", "check", "--dir", testCatalog)
		if err != nil || out != "✓ notes\n" {
			t.Fatalf("output=%q, err=%v", out, err)
		}
	})

	t.Run("ErrListsEveryProblem", func(t *testing.T) {
		t.Parallel()
		out, err := runCommand(t, "catalog", "check", "--dir", brokenCatalog(t))
		if err == nil {
			t.Fatal("a broken app passed")
		}
		for _, want := range []string{"✗ notes\n", " services.web.image\n", " services.web.volumes\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("ErrAppUnknown", func(t *testing.T) {
		t.Parallel()
		if out, err := runCommand(t, "catalog", "check", "nope", "--dir", testCatalog); err == nil || !strings.Contains(out, "The catalog has no app with this name.\n") {
			t.Fatalf("err=%v, output:\n%s", err, out)
		}
	})
}

func TestCatalogRun(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		mustOpenEngine(t)
		enginetest.HoldNetworkSlot(t)
		dir, slug := catalogOfItsOwn(t)
		out, err := runCommandIn(t, withOwnCache(t), "catalog", "run", "--dir", dir, slug, "--set", "TITLE=Mine", "--test")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, want := range []string{"✓ Notes 1.0.0 is running\n", "web  http://localhost:", "Log in\nUse this password.\n", "ADMIN_PASSWORD  "} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("ErrNotRunning", func(t *testing.T) {
		t.Parallel()
		mustOpenEngine(t)
		getenv := withOwnCache(t)
		for _, command := range []string{"logs", "stop"} {
			if _, err := runCommandIn(t, getenv, "catalog", command, "never-started"); err == nil || !strings.Contains(shown(err), "Never-started isn't running on this computer") {
				t.Errorf("%s: err=%v", command, err)
			}
		}
	})

	t.Run("ErrAlreadyRunning", func(t *testing.T) {
		t.Parallel()
		getenv := newComputer(t).with("DOCKER_HOST", "unix:///nonexistent.sock").getenv
		file, err := runningFile(getenv, "notes")
		if err != nil {
			t.Fatal(err)
		}
		release, err := holdRun(file)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = runCommandIn(t, getenv, "catalog", "run", "--dir", testCatalog, "notes", "--set", "TITLE=Mine")
		if err == nil || !strings.Contains(shown(err), "Notes is already running, or was left behind") {
			t.Errorf("err=%v", err)
		}
	})

	t.Run("ErrAnswers", func(t *testing.T) {
		t.Parallel()
		_, err := runCommand(t, "catalog", "run", "--dir", testCatalog, "notes", "--set", "COLOR=pink")
		if err == nil {
			t.Fatal("an app started without its answers")
		}
		want := `✗ Some answers for Notes are missing or wrong

  TITLE  Enter a value.
  COLOR  Choose one of the options.
         red, blue

  Answer with --set NAME=value
`
		if got := shown(err); got != want {
			t.Errorf("shown=\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("ErrAnswerUnknown", func(t *testing.T) {
		t.Parallel()
		_, err := runCommand(t, "catalog", "run", "--dir", testCatalog, "notes", "--set", "TITLE=Mine", "--set", "COLOUR=red")
		if err == nil {
			t.Fatal("an answer to no question was accepted")
		}
		if got := shown(err); !strings.Contains(got, "  COLOUR  ") || strings.Contains(got, "--set") {
			t.Errorf("shown=\n%s", got)
		}
	})

	t.Run("ErrAppBroken", func(t *testing.T) {
		t.Parallel()
		out, err := runCommand(t, "catalog", "run", "--dir", brokenCatalog(t), "notes")
		if err == nil || !strings.Contains(out, " services.web.image\n") {
			t.Fatalf("err=%v, output:\n%s", err, out)
		}
	})

	t.Run("ErrUsage", func(t *testing.T) {
		t.Parallel()
		for _, apps := range [][]string{nil, {"notes", "notes"}} {
			_, err := runCommand(t, append([]string{"catalog", "run", "--dir", testCatalog}, apps...)...)
			if err == nil || !strings.Contains(shown(err), "deployctl catalog run <app>") {
				t.Errorf("%d apps: err=%v", len(apps), err)
			}
		}
	})
}

func TestCatalogLogsAndStop_AfterACrash(t *testing.T) {
	t.Parallel()
	engine := mustOpenEngine(t)
	enginetest.HoldNetworkSlot(t)
	const webLines = followedLogLines + 50
	notes := newNotes()
	notes.Needs = nil
	migrate, web := &notes.Containers[0], &notes.Containers[1]
	migrate.Command = []string{"echo", "migrated"}
	migrate.Environment = nil
	web.Command = []string{"sh", "-c", fmt.Sprintf("seq %d; cp /etc/notes/index.html /tmp/ && "+serveUntilStopped, webLines)}
	app, logs := mustTrial(t, engine, notes)
	if err := app.Open(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, logs)
	}
	mustLog(t, engine, app, webLines+1)
	if err := app.runner.Close(); err != nil {
		t.Fatal(err)
	}

	var fromWeb strings.Builder
	for i := range webLines {
		fmt.Fprintf(&fromWeb, "web  %d\n", i+1)
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{nil, "migrate  migrated\n" + fromWeb.String()},
		{[]string{"--service", "web"}, fromWeb.String()},
	} {
		out, err := runCommandIn(t, withOwnCache(t), append([]string{"catalog", "logs", notes.Slug, "--no-follow"}, tt.args...)...)
		if err != nil || out != tt.want {
			t.Errorf("%q: err=%v, output:\n%s", tt.args, err, out)
		}
	}
	if _, err := runCommandIn(t, withOwnCache(t), "catalog", "logs", notes.Slug, "--no-follow", "--service", "nope"); err == nil || !strings.Contains(shown(err), "has no service nope") {
		t.Errorf("unknown service: err=%v", err)
	}

	if out, err := runCommandIn(t, withOwnCache(t), "catalog", "stop", notes.Slug); err != nil || out != "✓ Deleted "+notes.Slug+" and its data\n" {
		t.Errorf("stop: err=%v, output:\n%s", err, out)
	}
	mustLeaveNothing(t, engine, app)
}

func TestCatalogStop_EndsTheRunInAnotherProcess(t *testing.T) {
	t.Parallel()
	mustOpenEngine(t)
	getenv, slug := withOwnCache(t), newSlug()
	file, err := runningFile(getenv, slug)
	if err != nil {
		t.Fatal(err)
	}
	other := exec.Command(os.Args[0], "-test.run=^TestHelperHoldRun$")
	other.Env = append(os.Environ(), "DEPLOYCTL_TEST_HOLD_RUN="+file)
	stdin, err := other.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("read %q, %v; want ready", line, err)
	}
	if out, err := runCommandIn(t, getenv, "catalog", "stop", slug); err != nil || out != "✓ Deleted "+slug+" and its data\n" {
		t.Fatalf("err=%v, output:\n%s", err, out)
	}
	if pid, err := findRun(file); pid != 0 || err != nil {
		t.Errorf("deleted while the run in process %d was still deleting it, err=%v", pid, err)
	}
	if err := other.Wait(); err != nil {
		t.Errorf("the other run didn't end as with Ctrl-C: %v", err)
	}
}

func TestHelperHoldRun(t *testing.T) {
	file := os.Getenv("DEPLOYCTL_TEST_HOLD_RUN")
	if file == "" {
		t.Skip("run by TestCatalogStop_EndsTheRunInAnotherProcess")
	}
	interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	release, err := holdRun(file)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	go func() {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(1)
	}()
	os.Stdout.WriteString("ready\n")
	<-interrupted.Done()
	const deletingTakes = time.Second
	time.Sleep(deletingTakes)
}

func mustLog(tb testing.TB, engine trialEngine, app *trial, lines int) {
	tb.Helper()
	errLogged := errors.New("logged")
	err := newReconciler(engine).FollowLogs(tb.Context(), app.id, deploykit.LogFilter{}, func(*deploykit.LogLine) error {
		if lines--; lines == 0 {
			return errLogged
		}
		return nil
	})
	if !errors.Is(err, errLogged) {
		tb.Fatalf("%d lines are missing: %v", lines, err)
	}
}

func TestPrintLogs(t *testing.T) {
	t.Parallel()
	id := trialID("notes")
	at := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	engine := &fakeEngine{
		containers: []*deploykit.Container{
			{ID: "db", AppID: id, Name: "db", CreatedAt: at},
			{ID: "web", AppID: id, Name: "web", CreatedAt: at.Add(time.Second)},
		},
		logs: []*deploykit.LogLine{
			{Time: at, Container: "db", Text: "starting"},
			{Time: at.Add(3 * time.Second), Container: "db", Text: "query failed"},
			{Time: at.Add(2 * time.Second), Container: "web", Text: "\x1b[31mwarn\bing\x1b[0m"},
			{Time: at.Add(2 * time.Second), Container: "web", Stderr: true, Text: "retrying"},
		},
	}
	for name, tt := range map[string]struct{ service, want string }{
		"ByTimeAcrossServices": {"", "db  starting\nweb  warning\nweb  retrying\ndb  query failed\n"},
		"OneService":           {"db", "db  starting\ndb  query failed\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := printLogs(t.Context(), engine, id, tt.service, newTerminal(&out, func(string) string { return "" }))
			if err != nil || out.String() != tt.want {
				t.Errorf("err=%v, output:\n%s\nwant\n%s", err, out.String(), tt.want)
			}
		})
	}
}

func catalogOfItsOwn(tb testing.TB) (dir, slug string) {
	tb.Helper()
	dir, slug = tb.TempDir(), newSlug()
	err := errors.Join(
		os.CopyFS(dir, os.DirFS(testCatalog)),
		os.Rename(filepath.Join(dir, "apps/notes"), filepath.Join(dir, "apps", slug)),
	)
	if err != nil {
		tb.Fatal(err)
	}
	return dir, slug
}

func brokenCatalog(tb testing.TB) string {
	tb.Helper()
	dir := tb.TempDir()
	if err := os.CopyFS(dir, os.DirFS(testCatalog)); err != nil {
		tb.Fatal(err)
	}
	path := filepath.Join(dir, "apps/notes/compose.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	broken := strings.NewReplacer("busybox:1.37", "busybox:latest", "./templates/index.html:", "/var/run/docker.sock:").Replace(string(b))
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		tb.Fatal(err)
	}
	return dir
}

func shown(err error) string {
	var b bytes.Buffer
	newTerminal(&b, func(string) string { return "" }).fail(err)
	return b.String()
}
