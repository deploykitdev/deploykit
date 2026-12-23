package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const testCatalog = "testdata/catalog"

func runCommand(tb testing.TB, args ...string) (string, error) {
	tb.Helper()
	var stdout bytes.Buffer
	err := run(tb.Context(), append([]string{"deployctl"}, args...), func(string) string { return "" }, strings.NewReader(""), &stdout, io.Discard)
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
		if testing.Short() {
			t.Skip("starts containers")
		}
		if err := exec.Command("docker", "compose", "ls").Run(); err != nil {
			t.Skip("Docker isn't running")
		}
		out, err := runCommand(t, "catalog", "run", "--dir", testCatalog, "notes", "--set", "TITLE=Mine", "--test")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, want := range []string{"✓ Notes 1.0.0 is running\n", "web  http://localhost:", "Log in\nUse this password.\n", "ADMIN_PASSWORD  "} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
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

  Add to your command: --set TITLE=<value> --set COLOR=<value>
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
