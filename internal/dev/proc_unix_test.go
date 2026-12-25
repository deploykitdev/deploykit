//go:build unix

package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestProc_StopKillsGroup(t *testing.T) {
	t.Parallel()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	cmd := exec.Command("sh", "-c", `trap "" TERM; sleep 3600 & echo ready >&3; wait`)
	cmd.ExtraFiles = []*os.File{w}
	p, err := startProc(cmd, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { kill(cmd) })
	w.Close()
	heldByGroup := bufio.NewReader(r)
	if line, err := heldByGroup.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("read %q, %v; want ready", line, err)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("exited before stop: %v", err)
	}
	p.stop(10 * time.Millisecond)
	if p.running() {
		t.Fatal("still running after stop")
	}
	if !p.stopping.Load() {
		t.Fatal("stopping not set")
	}
	r.SetReadDeadline(time.Now().Add(time.Minute))
	if _, err := heldByGroup.ReadByte(); err != io.EOF {
		t.Fatalf("a process of the group survived: %v", err)
	}
}

func TestProc_StopExited(t *testing.T) {
	t.Parallel()

	p, err := startProc(exec.Command("true"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	<-p.done
	p.stop(time.Hour)
}

func TestChildren_Reap(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := newChildren(dir + "/children")
	ours := exec.Command("sleep", "3600")
	ours.Args[0] = "vite"
	setProcessGroup(ours)
	other := exec.Command("sleep", "3600")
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
