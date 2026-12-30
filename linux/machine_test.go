//go:build unix

package linux_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/linux"
)

func TestMachine_Exec(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		m := linux.NewMachine()
		m.WaitDelay = time.Hour
		var out, errOut bytes.Buffer
		code, err := m.Exec(context.Background(), []string{"sh", "-c", "echo hi; echo oops >&2; exit 3"}, &out, &errOut)
		if err != nil {
			t.Fatal(err)
		}
		if code != 3 || out.String() != "hi\n" || errOut.String() != "oops\n" {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
		}
	})

	t.Run("MinusOneWhenASignalEndsIt", func(t *testing.T) {
		t.Parallel()
		code, err := linux.NewMachine().Exec(context.Background(), []string{"sh", "-c", "kill -KILL $$"}, io.Discard, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if code != -1 {
			t.Fatalf("exit %d, want -1", code)
		}
	})

	t.Run("CancelKillsTheGroup", func(t *testing.T) {
		t.Parallel()
		m := linux.NewMachine()
		m.KillDelay = time.Hour
		mustEndOnCancel(t, m, "sleep 3600 & echo ready; wait")
	})

	t.Run("CancelKillsWhatIgnoresIt", func(t *testing.T) {
		t.Parallel()
		m := linux.NewMachine()
		m.KillDelay = 10 * time.Millisecond
		mustEndOnCancel(t, m, `trap "" TERM; sleep 3600 & echo ready; wait`)
	})

	t.Run("ReturnsWhenAChildKeepsItsOutput", func(t *testing.T) {
		t.Parallel()
		m := linux.NewMachine()
		m.WaitDelay = 200 * time.Millisecond
		pidFile := filepath.Join(t.TempDir(), "pid")
		var out bytes.Buffer
		if _, err := m.Exec(context.Background(), []string{"sh", "-c", `sleep 3600 & echo $! > "$1"`, "sh", pidFile}, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(pidFile)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatalf("the command's child didn't keep its output open: %v", err)
		}
	})

	t.Run("ErrNotStarted", func(t *testing.T) {
		t.Parallel()
		_, err := linux.NewMachine().Exec(context.Background(), []string{"/nonexistent/command"}, io.Discard, io.Discard)
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
	})
}

func mustEndOnCancel(t *testing.T, m *linux.Machine, script string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := m.Exec(ctx, []string{"sh", "-c", script}, w, io.Discard)
		w.Close()
		done <- err
	}()
	heldByGroup := bufio.NewReader(r)
	if line, err := heldByGroup.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("read %q, %v; want ready", line, err)
	}
	cancel()
	r.SetReadDeadline(time.Now().Add(time.Minute))
	if _, err := heldByGroup.ReadByte(); err != io.EOF {
		t.Fatalf("the command or its child outlived the cancel: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestMachine_Put(t *testing.T) {
	t.Parallel()

	upload := func(path string, b []byte) *deploykit.Upload {
		sum := sha256.Sum256(b)
		return &deploykit.Upload{Path: path, Mode: 0o600, Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Body: bytes.NewReader(b)}
	}

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "f")
		if err := linux.NewMachine().Put(context.Background(), upload(path, []byte("hello"))); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := fi.Mode().Perm(), os.FileMode(0o600); got != want {
			t.Fatalf("mode %v, want %v", got, want)
		}
	})

	t.Run("ErrMismatchLeavesTheOldFile", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "f")
		os.WriteFile(path, []byte("old"), 0o644)
		for name, u := range map[string]*deploykit.Upload{
			"hash":  {Path: path, Size: 3, SHA256: strings.Repeat("0", 64), Body: strings.NewReader("new")},
			"short": {Path: path, Size: 4, SHA256: upload(path, []byte("new!")).SHA256, Body: strings.NewReader("new")},
			"long":  {Path: path, Size: 2, SHA256: upload(path, []byte("ne")).SHA256, Body: strings.NewReader("new")},
		} {
			if err := linux.NewMachine().Put(context.Background(), u); deploykit.ErrorCode(err) != deploykit.EINVALID {
				t.Errorf("%s: %v, want EINVALID", name, err)
			}
		}
		if b, _ := os.ReadFile(path); string(b) != "old" {
			t.Errorf("file holds %q, want the old content", b)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("%d files left, want the old one alone", len(entries))
		}
	})

	t.Run("ErrRelativePath", func(t *testing.T) {
		t.Parallel()
		err := linux.NewMachine().Put(context.Background(), upload("f", []byte("x")))
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
	})
}

func TestMachine_Info(t *testing.T) {
	t.Parallel()
	m := linux.NewMachine()
	m.Root = t.TempDir()
	mustWriteUnder(t, m.Root, "etc/os-release", "NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\n")
	mustWriteUnder(t, m.Root, "proc/sys/kernel/osrelease", "6.8.0-51-generic\n")
	m.DockerVersion = func(context.Context) (string, error) { return "29.1.0", nil }
	info, err := m.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.OS != "Ubuntu 24.04.5 LTS" || info.Kernel != "6.8.0-51-generic" || info.Docker != "29.1.0" || info.Hostname == "" || info.Arch == "" {
		t.Fatalf("info %+v", info)
	}

	m.DockerVersion = func(context.Context) (string, error) { return "", errors.New("connection refused") }
	if info, err := m.Info(context.Background()); err != nil || info.Docker != "" || info.Hostname == "" {
		t.Errorf("without Docker: info=%+v err=%v", info, err)
	}
}
