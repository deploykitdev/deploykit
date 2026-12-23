package main

import (
	"io"
	"os/exec"
	"sync/atomic"
	"time"
)

// proc is a running child process, in a process group of its own so that
// stopping it stops what it started too (pnpm starts node, which runs
// Vite), and so the terminal's Ctrl-C reaches only dev, which stops its
// children in order.
type proc struct {
	cmd      *exec.Cmd
	done     chan struct{}
	err      error // why it exited; read after done
	stopping atomic.Bool
}

func startProc(cmd *exec.Cmd, out io.Writer) (*proc, error) {
	cmd.Stdout = out
	cmd.Stderr = out
	inGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &proc{cmd: cmd, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		if f, ok := out.(flusher); ok {
			f.flush()
		}
		close(p.done)
	}()
	return p, nil
}

// inGroup puts cmd in a process group of its own, stopped as a whole when
// its context is cancelled, and bounds how long Wait waits for output
// from anything in the group that outlives it.
func inGroup(cmd *exec.Cmd) {
	setProcessGroup(cmd)
	if cmd.Cancel != nil { // made by CommandContext
		cmd.Cancel = func() error {
			terminate(cmd)
			return nil
		}
	}
	cmd.WaitDelay = 2 * time.Second
}

func (p *proc) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// stop asks the process group to exit, and kills it if it hasn't within
// timeout.
func (p *proc) stop(timeout time.Duration) {
	p.stopping.Store(true)
	if !p.running() {
		return
	}
	terminate(p.cmd)
	select {
	case <-p.done:
	case <-time.After(timeout):
		kill(p.cmd)
		<-p.done
	}
}
