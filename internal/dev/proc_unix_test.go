//go:build unix

package main

import (
	"bytes"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestProc_StopKillsGroup(t *testing.T) {
	t.Parallel()

	cmd := exec.Command("sh", "-c", `trap "" TERM; sleep 60 & wait`)
	var out bytes.Buffer
	p, err := startProc(cmd, &out)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	p.stop(300 * time.Millisecond)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("stop took %v", d)
	}
	if p.running() {
		t.Fatal("still running after stop")
	}
	if !p.stopping.Load() {
		t.Fatal("stopping not set")
	}
	if exec.Command("pgrep", "-g", strconv.Itoa(cmd.Process.Pid)).Run() == nil {
		t.Fatal("a process of the group survived")
	}
}

func TestProc_StopExited(t *testing.T) {
	t.Parallel()

	p, err := startProc(exec.Command("true"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	<-p.done
	done := make(chan struct{})
	go func() { p.stop(time.Hour); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stop of an exited process blocked")
	}
}

func TestChildren_Reap(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := newChildren(dir + "/children")
	ours := exec.Command("sleep", "60")
	ours.Args[0] = "vite"
	setProcessGroup(ours)
	other := exec.Command("sleep", "60")
	setProcessGroup(other)
	for _, cmd := range []*exec.Cmd{ours, other} {
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cmd.Process.Kill()
			cmd.Wait() // so no zombie outlives the test
		})
		c.add(cmd.Process.Pid)
	}
	if n := newChildren(dir + "/children").reap(); n != 1 {
		t.Fatalf("reaped %d, want 1", n)
	}
	if err := ours.Wait(); err == nil {
		t.Fatal("dev's child wasn't killed")
	}
	if err := other.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("an unrelated process was killed: %v", err)
	}
}
