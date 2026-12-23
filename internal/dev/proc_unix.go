//go:build unix

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminate(cmd *exec.Cmd) { syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }

func kill(cmd *exec.Cmd) { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

// A recorded group whose
// processes are something else now, after the IDs were reused, is left
// alone.
func reapGroups(groups []int) int {
	if len(groups) == 0 {
		return 0
	}
	out, err := exec.Command("ps", "-axo", "pid=,pgid=,command=").Output()
	if err != nil {
		return 0
	}
	want := make(map[int]bool)
	for _, g := range groups {
		want[g] = true
	}
	n := 0
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		pgid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil || !want[pgid] || pid == os.Getpid() {
			continue
		}
		command := strings.Join(fields[2:], " ")
		if !isDevChild(command) {
			continue
		}
		if syscall.Kill(pid, syscall.SIGKILL) == nil {
			n++
		}
	}
	return n
}

func isDevChild(command string) bool {
	return strings.Contains(command, "pnpm") || strings.Contains(command, "vite") ||
		strings.Contains(command, "tsc") || strings.Contains(command, stateDir+"/bin/deploykit")
}

// lockCheckout takes a lock on path that only one dev loop per checkout
// can hold, released when the process exits however it exits.
func lockCheckout(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		pid, _ := os.ReadFile(path)
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("another dev loop is running in this checkout (pid %s); stop it first", bytes.TrimSpace(pid))
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	f.Truncate(0)
	f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return func() { f.Close() }, nil
}
