package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestHoldRun(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "running", "shop")
	if pid, err := findRun(file); pid != 0 || err != nil {
		t.Errorf("pid=%d err=%v before any run", pid, err)
	}
	release, err := holdRun(file)
	if err != nil {
		t.Fatal(err)
	}
	if pid, err := findRun(file); pid != os.Getpid() || err != nil {
		t.Errorf("pid=%d err=%v, want this process", pid, err)
	}
	if _, err := holdRun(file); !errors.Is(err, errRunning) {
		t.Errorf("second run: err=%v", err)
	}
	release()
	if pid, err := findRun(file); pid != 0 || err != nil {
		t.Errorf("pid=%d err=%v after the run", pid, err)
	}
	if interrupted, err := interruptRun(t.Context(), file); interrupted || err != nil {
		t.Errorf("interrupted=%t err=%v with nothing running", interrupted, err)
	}
}
