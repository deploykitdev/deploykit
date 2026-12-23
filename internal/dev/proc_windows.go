package main

import (
	"os/exec"
	"strconv"
)

func setProcessGroup(cmd *exec.Cmd) {}

// terminate stops the whole process tree: killing pnpm alone would leave
// the node process running Vite.
func terminate(cmd *exec.Cmd) {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

func kill(cmd *exec.Cmd) { terminate(cmd) }

// reapGroups does nothing on Windows, where a process's tree can't be
// found again once its parent is gone.
func reapGroups(groups []int) int { return 0 }

func lockCheckout(path string) (func(), error) { return func() {}, nil }
