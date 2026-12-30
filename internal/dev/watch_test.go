package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestWatcher_Settled(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		write := func(name, data string) {
			t.Helper()
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write("a.go", "package a")
		write("skip/b.go", "package b")
		w := newWatcher(dir, func(path string, isDir bool) bool {
			return filepath.Base(path) != "skip"
		})

		if got, _ := w.settled(t.Context()); got != nil {
			t.Fatalf("no change: got %v", got)
		}
		write("a.go", "package a // changed")
		write("c.go", "package c")
		write("skip/b.go", "package b // changed")
		if got, _ := w.settled(t.Context()); !slices.Equal(got, []string{filepath.Join(dir, "a.go"), filepath.Join(dir, "c.go")}) {
			t.Fatalf("changed=%v, want a.go and c.go", got)
		}
		if got, _ := w.settled(t.Context()); got != nil {
			t.Fatalf("after reporting: got %v", got)
		}
		os.Remove(filepath.Join(dir, "c.go"))
		if got, _ := w.settled(t.Context()); !slices.Equal(got, []string{filepath.Join(dir, "c.go")}) {
			t.Fatalf("removed=%v, want c.go", got)
		}

		anotherTime := time.Now().Add(time.Hour)
		os.Chtimes(filepath.Join(dir, "a.go"), anotherTime, anotherTime)
		if got, _ := w.settled(t.Context()); got != nil {
			t.Fatalf("touch: got %v", got)
		}
	})
}

func TestWatcher_NewlyTrackedFileIsNoChange(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a"), 0o644)
	os.WriteFile(filepath.Join(dir, "schema.sql"), []byte("CREATE TABLE t (id TEXT);"), 0o644)
	w := newWatcher(dir, func(path string, isDir bool) bool {
		return isDir || filepath.Ext(path) == ".go"
	})

	w.setInclude(func(string, bool) bool { return true })
	if got, _ := w.settled(context.Background()); got != nil {
		t.Fatalf("a file watched from now on read as changed: %v", got)
	}
}

func TestWatcher_SettlesBursts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := newWatcher(dir, func(string, bool) bool { return true })
		write := func(i int) {
			if err := os.WriteFile(filepath.Join(dir, "a.go"), make([]byte, i), 0o644); err != nil {
				t.Error(err)
			}
		}
		write(1)
		start := time.Now()
		var last time.Time
		go func() {
			for i := 2; i <= 6; i++ {
				time.Sleep(settleFor * 7 / 10)
				write(i)
			}
			last = time.Now()
		}()
		got, seen := w.settled(t.Context())
		if got == nil {
			t.Fatal("missed the burst")
		}
		synctest.Wait()
		if !seen.Equal(start) || last.IsZero() || time.Since(last) < settleFor {
			t.Fatalf("reported %v after the burst began and %v after its last write", time.Since(seen), time.Since(last))
		}
		if got, _ := w.settled(t.Context()); got != nil {
			t.Fatalf("reported the burst twice: %v", got)
		}
	})
}

func TestIsAPISource(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		path  string
		isDir bool
		want  bool
	}{
		{".", true, true},
		{"http", true, true},
		{"sqlite/migrations", true, true},
		{".git", true, false},
		{".deploykit-dev", true, false},
		{"ui/node_modules", true, false},
		{"ui/dist", true, false},
		{"testdata", true, false},
		{"deploykit_data", true, false},
		{"internal/dev", true, false},
		{"http/http.go", false, true},
		{"http/http_test.go", false, false},
		{"sqlite/migrations/0001_users.sql", false, true},
		{"go.mod", false, true},
		{"go.sum", false, true},
		{"docs/deploying.md", false, false},
		{"ui/src/main.tsx", false, false},
	} {
		if got := isAPISource(filepath.FromSlash(tt.path), tt.isDir); got != tt.want {
			t.Errorf("isAPISource(%q, %v)=%v, want %v", tt.path, tt.isDir, got, tt.want)
		}
	}
}

func TestWatcher_Track(t *testing.T) {
	t.Chdir("../..")
	w := newWatcher(".", isAPISource)
	w.track()
	w.mu.Lock()
	include := w.include
	w.mu.Unlock()
	for _, tt := range []struct {
		path string
		want bool
	}{
		{"http/http.go", true},
		{"http/http_test.go", false},
		{"password.go", true},
		{"systemd/job.go", true},
		{"cmd/agentd/main.go", true},
		{"sqlite/migration/0001_create_users.sql", true},
		{"go.mod", true},
		{"internal/sqlitetest/sqlitetest.go", false}, // test helper, not in the build
		{"newpkg/x.go", false},                       // not imported
		{"ui/dist/index.html", false},
	} {
		if got := include(filepath.FromSlash(tt.path), false); got != tt.want {
			t.Errorf("include(%q)=%v, want %v", tt.path, got, tt.want)
		}
	}
	if _, ok := w.snapshot(nil)[filepath.FromSlash("sqlite/migration/0001_create_users.sql")]; !ok {
		t.Error("the migrations aren't watched")
	}
}
