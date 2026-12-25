package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const runningPollPeriod = 100 * time.Millisecond

var errRunning = errors.New("another process runs this app")

func runningFile(getenv func(string) string, slug string) (string, error) {
	dir, err := cacheDir(getenv)
	return filepath.Join(dir, "running", slug), err
}

func holdRun(file string) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errRunning
		}
		return nil, fmt.Errorf("lock %s: %w", file, err)
	}
	if err := errors.Join(f.Truncate(0), writePID(f)); err != nil {
		f.Close()
		return nil, err
	}
	return func() { unlock(f) }, nil
}

func unlock(f *os.File) {
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	f.Close()
}

func writePID(f *os.File) error {
	_, err := f.WriteString(strconv.Itoa(os.Getpid()))
	return err
}

func findRun(file string) (pid int, err error) {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		return 0, syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		return 0, fmt.Errorf("lock %s: %w", file, err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(bytes.TrimSpace(b)))
}

func interruptRun(ctx context.Context, file string) (interrupted bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()
	for {
		pid, err := findRun(file)
		if err != nil || pid == 0 {
			return interrupted, err
		}
		if !interrupted {
			if err := syscall.Kill(pid, syscall.SIGINT); err != nil && !errors.Is(err, syscall.ESRCH) {
				return false, err
			}
			interrupted = true
		}
		select {
		case <-ctx.Done():
			return true, fmt.Errorf("the run in process %d doesn't stop: %w", pid, ctx.Err())
		case <-time.After(runningPollPeriod):
		}
	}
}
