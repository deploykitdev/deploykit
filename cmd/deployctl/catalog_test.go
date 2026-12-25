package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
