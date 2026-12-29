//go:build unix

package systemd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.JobRunner = (*JobRunner)(nil)

type JobRunner struct {
	machine deploykit.Machine
	dir     string
	bin     string

	mu       sync.Mutex
	starting map[deploykit.JobID]int
	deleted  map[deploykit.JobID]struct{}
}

func NewJobRunner(machine deploykit.Machine, dir, bin string) *JobRunner {
	return &JobRunner{
		machine:  machine,
		dir:      dir,
		bin:      bin,
		starting: map[deploykit.JobID]int{},
		deleted:  map[deploykit.JobID]struct{}{},
	}
}

func (r *JobRunner) StartJob(ctx context.Context, id deploykit.JobID, argv []string) error {
	if id.IsZero() || len(argv) == 0 {
		return deploykit.Errorf(deploykit.EINVALID, "Give the job an ID and a command.")
	}
	if !r.beginStart(id) {
		return nil
	}
	defer r.endStart(id)
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(r.path(id, "")); err == nil {
		return nil
	}
	tmp, err := os.MkdirTemp(r.dir, ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	b, err := json.Marshal(argv)
	if err != nil {
		return err
	}
	if err := put(ctx, r.machine, filepath.Join(tmp, "argv"), 0o600, b); err != nil {
		return err
	}
	// rename refuses a directory onto one that has argv in it, so of two
	// starts of one ID only one goes on to systemd-run.
	if err := os.Rename(tmp, r.path(id, "")); err != nil {
		if _, serr := os.Stat(r.path(id, "")); serr == nil {
			return nil
		}
		return err
	}
	out, err := exec.CommandContext(ctx, "systemd-run", "--unit="+unit(id), "--collect", "--quiet",
		"--property=TimeoutStopSec=10", "--", r.bin, "job-run", r.path(id, "")).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemd-run: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

const unitCheckInterval = 2 * time.Second

func (r *JobRunner) AttachJob(ctx context.Context, id deploykit.JobID, offset int64, follow bool, w io.Writer) (*deploykit.JobStatus, error) {
	st, err := r.status(ctx, id)
	if err != nil {
		return nil, err
	}
	unitChecked := time.Now()
	buf := make([]byte, 32<<10)
	for {
		if f, err := os.Open(r.path(id, "log")); err == nil {
			n, err := io.CopyBuffer(w, io.NewSectionReader(f, offset, 1<<62), buf)
			f.Close()
			offset += n
			if err != nil {
				return nil, err
			}
		}
		if st.State != deploykit.JobRunning || !follow {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		if r.readExit(id, st) || time.Since(unitChecked) < unitCheckInterval {
			continue
		}
		if st, err = r.status(ctx, id); err != nil {
			return nil, err
		}
		unitChecked = time.Now()
	}
	st.Offset = offset
	return st, nil
}

func (r *JobRunner) CancelJob(ctx context.Context, id deploykit.JobID) (*deploykit.JobStatus, error) {
	st, err := r.status(ctx, id)
	if err != nil || st.State != deploykit.JobRunning {
		return st, err
	}
	if err := os.WriteFile(r.path(id, "cancelled"), nil, 0o600); err != nil {
		return nil, err
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "stop", unit(id)+".service").CombinedOutput(); err != nil {
		if interrupted := ctx.Err() != nil; !interrupted {
			err = errors.Join(err, os.Remove(r.path(id, "cancelled")))
		}
		return nil, fmt.Errorf("systemctl stop: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return r.status(ctx, id)
}

func (r *JobRunner) FindJobs(ctx context.Context) ([]deploykit.JobID, error) {
	entries, err := os.ReadDir(r.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var ids []deploykit.JobID
	for _, e := range entries {
		if id, err := deploykit.ParseID[deploykit.Job](e.Name()); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (r *JobRunner) DeleteJob(ctx context.Context, id deploykit.JobID) error {
	if id.IsZero() {
		return errNoJob
	}
	st, err := r.status(ctx, id)
	if err != nil && !errors.Is(err, errNoJob) {
		return err
	}
	if st != nil && st.State == deploykit.JobRunning || !r.neverStartAgain(id) {
		return errJobRunning
	}
	return os.RemoveAll(r.path(id, ""))
}

var errJobRunning = deploykit.Errorf(deploykit.ECONFLICT, "The job is still running.")

var errNoJob = deploykit.Errorf(deploykit.ENOTFOUND, "The server has no record of the job.")

func (r *JobRunner) status(ctx context.Context, id deploykit.JobID) (*deploykit.JobStatus, error) {
	if id.IsZero() {
		return nil, errNoJob
	}
	argv, err := os.Stat(r.path(id, "argv"))
	if err != nil {
		return nil, errNoJob
	}
	st := &deploykit.JobStatus{State: deploykit.JobRunning, StartedAt: argv.ModTime().UTC()}
	if fi, err := os.Stat(r.path(id, "log")); err == nil {
		st.Offset = fi.Size()
	}
	if r.readExit(id, st) {
		return st, nil
	}
	active, err := unitActive(ctx, unit(id))
	if err != nil {
		return nil, err
	}
	if active || r.isStarting(id) {
		return st, nil
	}
	if r.readExit(id, st) {
		return st, nil
	}
	st.State = deploykit.JobLost
	if _, err := os.Stat(r.path(id, "cancelled")); err == nil {
		st.State = deploykit.JobCancelled
	}
	return st, nil
}

func (r *JobRunner) readExit(id deploykit.JobID, st *deploykit.JobStatus) bool {
	b, err := os.ReadFile(r.path(id, "exit"))
	if err != nil {
		return false
	}
	code, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	st.ExitCode = &code
	st.State = deploykit.JobFailed
	if code == 0 {
		st.State = deploykit.JobSucceeded
	}
	if _, err := os.Stat(r.path(id, "cancelled")); err == nil {
		st.State = deploykit.JobCancelled
	}
	if b, err := os.ReadFile(r.path(id, "omitted")); err == nil {
		st.OutputOmitted, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	if fi, err := os.Stat(r.path(id, "exit")); err == nil {
		st.EndedAt = fi.ModTime().UTC()
	}
	return true
}

func (r *JobRunner) beginStart(id deploykit.JobID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.deleted[id]; ok {
		return false
	}
	r.starting[id]++
	return true
}

func (r *JobRunner) endStart(id deploykit.JobID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.starting[id]--; r.starting[id] == 0 {
		delete(r.starting, id)
	}
}

func (r *JobRunner) neverStartAgain(id deploykit.JobID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.starting[id] > 0 {
		return false
	}
	r.deleted[id] = struct{}{}
	return true
}

func (r *JobRunner) isStarting(id deploykit.JobID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.starting[id] > 0
}

func (r *JobRunner) path(id deploykit.JobID, name string) string {
	return filepath.Join(r.dir, id.String(), name)
}

func unit(id deploykit.JobID) string { return "dk-job-" + id.String() }

func unitActive(ctx context.Context, unit string) (bool, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--property=ActiveState", "--value", unit+".service").Output()
	if err != nil {
		return false, fmt.Errorf("systemctl show %s: %w", unit, err)
	}
	switch strings.TrimSpace(string(out)) {
	case "active", "activating", "deactivating", "reloading":
		return true, nil
	}
	return false, nil
}

// It is a job's unit, so the caller keeps systemd's TERM, which
// reaches the job too, from ending it before the code is recorded.
func RunJob(ctx context.Context, machine deploykit.Machine, dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "argv"))
	if err != nil {
		return err
	}
	var argv []string
	if err := json.Unmarshal(b, &argv); err != nil || len(argv) == 0 {
		return errors.New("job-run: bad argv")
	}
	log, err := newCappedLog(dir)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(argv[0], argv[1:]...)
	code := 0
	if err := runLogged(cmd, log); err != nil {
		code = 127
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
			if code < 0 {
				code = 128 + int(exitSignal(exit))
			}
		}
	}
	omitted, logErr := log.finish()
	if omitted > 0 {
		logErr = errors.Join(logErr, put(ctx, machine, filepath.Join(dir, "omitted"), 0o600, []byte(strconv.FormatInt(omitted, 10)+"\n")))
	}
	return errors.Join(logErr, put(ctx, machine, filepath.Join(dir, "exit"), 0o600, []byte(strconv.Itoa(code)+"\n")))
}

const (
	backgroundOutputWait = 2 * time.Second
	maxPipeLen           = 1 << 20
)

func runLogged(cmd *exec.Cmd, log io.Writer) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	cmd.Stdout, cmd.Stderr = w, w
	err = cmd.Start()
	w.Close()
	if err != nil {
		return err
	}
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		io.Copy(log, r)
	}()
	err = cmd.Wait()
	r.SetReadDeadline(time.Now().Add(backgroundOutputWait))
	<-copied
	copyBuffered(log, r)
	return err
}

func copyBuffered(w io.Writer, pipe *os.File) {
	if err := pipe.SetReadDeadline(time.Time{}); err != nil {
		return
	}
	conn, err := pipe.SyscallConn()
	if err != nil {
		return
	}
	buf := make([]byte, 32<<10)
	for copied := 0; copied < maxPipeLen; {
		n := 0
		conn.Read(func(fd uintptr) bool {
			n, _ = syscall.Read(int(fd), buf)
			return true
		})
		if n <= 0 {
			return
		}
		w.Write(buf[:n])
		copied += n
	}
}

const jobLogTail = deploykit.MaxJobOutput - deploykit.JobOutputHead

type cappedLog struct {
	log  *os.File
	ring *os.File
	n    int64
	err  error
}

func newCappedLog(dir string) (*cappedLog, error) {
	log, err := os.OpenFile(filepath.Join(dir, "log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	ring, err := os.OpenFile(filepath.Join(dir, "log.end"), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		log.Close()
		return nil, err
	}
	return &cappedLog{log: log, ring: ring}, nil
}

func (l *cappedLog) Close() {
	l.log.Close()
	l.ring.Close()
}

func (l *cappedLog) Write(p []byte) (int, error) {
	for rest := p; len(rest) > 0 && l.err == nil; {
		var n int
		if l.n < deploykit.JobOutputHead {
			n, l.err = l.log.Write(rest[:min(int64(len(rest)), deploykit.JobOutputHead-l.n)])
		} else {
			at := (l.n - deploykit.JobOutputHead) % jobLogTail
			n, l.err = l.ring.WriteAt(rest[:min(int64(len(rest)), jobLogTail-at)], at)
		}
		l.n += int64(n)
		rest = rest[n:]
	}
	return len(p), nil
}

func (l *cappedLog) finish() (omitted int64, err error) {
	past := max(l.n-deploykit.JobOutputHead, 0)
	oldest := int64(0)
	if past > jobLogTail {
		omitted, oldest = past-jobLogTail, past%jobLogTail
	}
	end := io.MultiReader(
		io.NewSectionReader(l.ring, oldest, min(past, jobLogTail)-oldest),
		io.NewSectionReader(l.ring, 0, oldest),
	)
	_, err = io.Copy(l.log, end)
	return omitted, errors.Join(l.err, err, os.Remove(l.ring.Name()))
}

func exitSignal(exit *exec.ExitError) syscall.Signal {
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return ws.Signal()
	}
	return 0
}

func put(ctx context.Context, machine deploykit.Machine, path string, mode os.FileMode, b []byte) error {
	sum := sha256.Sum256(b)
	return machine.Put(ctx, &deploykit.Upload{Path: path, Mode: mode, Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Body: bytes.NewReader(b)})
}
