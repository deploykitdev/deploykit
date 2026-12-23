package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type children struct {
	path string
	mu   sync.Mutex
	pids []int
}

func newChildren(path string) *children {
	return &children{path: path}
}

func (c *children) add(pid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pids = append(c.pids, pid)
	c.save()
}

func (c *children) remove(pid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pids = slices.DeleteFunc(c.pids, func(p int) bool { return p == pid })
	c.save()
}

func (c *children) save() {
	var b strings.Builder
	for _, pid := range c.pids {
		fmt.Fprintln(&b, pid)
	}
	os.WriteFile(c.path, []byte(b.String()), 0o644)
}

// reap stops the process groups a previous run recorded and left
// running, and reports how many processes it stopped. Run it only while
// holding the checkout's lock, so the previous run is surely gone.
func (c *children) reap() int {
	b, err := os.ReadFile(c.path)
	if err != nil {
		return 0
	}
	var groups []int
	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && pid > 1 {
			groups = append(groups, pid)
		}
	}
	n := reapGroups(groups)
	os.Remove(c.path)
	return n
}
