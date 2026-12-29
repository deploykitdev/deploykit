//go:build unix

package systemd_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/systemd"
)

var testJobID = deploykit.NewID[deploykit.Job](&deploykit.IDGenerator{}, time.Now())

func TestJobRunner_StartJob(t *testing.T) {
	t.Run("OnceWhenStartedAtOnce", func(t *testing.T) {
		calls := filepath.Join(t.TempDir(), "calls")
		t.Setenv("CALLS", calls)
		fakeBin(t, map[string]string{
			"systemd-run": `echo run >> "$CALLS"`,
			"systemctl":   `echo active`,
		})
		dir := filepath.Join(t.TempDir(), "jobs")
		r := systemd.NewJobRunner(fileMachine(t), dir, "/bin/true")
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				if err := r.StartJob(context.Background(), testJobID, []string{"true"}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		b, _ := os.ReadFile(calls)
		if n := strings.Count(string(b), "run"); n != 1 {
			t.Errorf("systemd-run ran %d times", n)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("the jobs directory holds %d entries, want the job's alone", len(entries))
		}
	})

	t.Run("NotLostWhileSystemdRunIsStartingIt", func(t *testing.T) {
		sd := t.TempDir()
		t.Setenv("FAKE_SD", sd)
		fakeBin(t, map[string]string{
			"systemd-run": `unit=
for a in "$@"; do case "$a" in --unit=*) unit=${a#--unit=};; esac; done
touch "$FAKE_SD/asked"
while [ ! -e "$FAKE_SD/release" ]; do sleep 0.01; done
touch "$FAKE_SD/$unit.active"
`,
			"systemctl": `for u in "$@"; do :; done; u=${u%.service}
if [ -e "$FAKE_SD/$u.active" ]; then echo active; else echo inactive; fi
`,
		})
		r := systemd.NewJobRunner(fileMachine(t), filepath.Join(t.TempDir(), "jobs"), "/bin/true")
		ctx := context.Background()
		first := make(chan error, 1)
		go func() { first <- r.StartJob(ctx, testJobID, []string{"true"}) }()
		release := func() { os.WriteFile(filepath.Join(sd, "release"), nil, 0o600) }
		defer release()
		waitForFile(t, filepath.Join(sd, "asked"))
		if err := r.StartJob(ctx, testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		st, err := r.AttachJob(ctx, testJobID, 0, false, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		if st.State != deploykit.JobRunning {
			t.Errorf("while systemd-run was starting it, the job read as %q", st.State)
		}
	})
}

func TestJobRunner_AttachJob(t *testing.T) {
	t.Run("ErrWhenSystemdCantBeAsked", func(t *testing.T) {
		fakeBin(t, map[string]string{
			"systemd-run": `exit 0`,
			"systemctl":   `exit 1`,
		})
		r := systemd.NewJobRunner(fileMachine(t), filepath.Join(t.TempDir(), "jobs"), "/bin/true")
		ctx := context.Background()
		if err := r.StartJob(ctx, testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		st, err := r.AttachJob(ctx, testJobID, 0, false, io.Discard)
		if err == nil {
			t.Fatalf("with systemctl failing the job reads as %q, want an error", st.State)
		}
	})

	t.Run("CopiesOutputWrittenAsTheJobEnds", func(t *testing.T) {
		r := endingWhileSystemdIsAsked(t)
		var out bytes.Buffer
		if _, err := r.AttachJob(context.Background(), testJobID, 0, true, &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != "first\nlast\n" {
			t.Errorf("output %q, want the last line the job wrote too", out.String())
		}
	})

	t.Run("AsksSystemdRarelyWhileFollowing", func(t *testing.T) {
		calls := filepath.Join(t.TempDir(), "calls")
		t.Setenv("CALLS", calls)
		fakeBin(t, map[string]string{
			"systemd-run": `exit 0`,
			"systemctl":   `echo asked >> "$CALLS"; echo active`,
		})
		dir := filepath.Join(t.TempDir(), "jobs")
		r := systemd.NewJobRunner(fileMachine(t), dir, "/bin/true")
		if err := r.StartJob(context.Background(), testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			ended := time.AfterFunc(500*time.Millisecond, func() {
				os.WriteFile(filepath.Join(dir, testJobID.String(), "log"), []byte("last\n"), 0o600)
				os.WriteFile(filepath.Join(dir, testJobID.String(), "exit"), []byte("0\n"), 0o600)
			})
			defer ended.Stop()

			var out bytes.Buffer
			start := time.Now()
			st, err := r.AttachJob(t.Context(), testJobID, 0, true, &out)
			if err != nil {
				t.Fatal(err)
			}
			if st.State != deploykit.JobSucceeded || out.String() != "last\n" {
				t.Errorf("state=%q output=%q, want succeeded and its last line", st.State, out.String())
			}
			if took := time.Since(start); took > 1500*time.Millisecond {
				t.Errorf("noticed the exit after %v, want it well before systemd is asked again", took)
			}
		})
		b, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), "asked"); n != 1 {
			t.Errorf("ran systemctl %d times in half a second of following, want 1", n)
		}
	})

	t.Run("SaysWhatItsLogLeftOut", func(t *testing.T) {
		r := endingWhileSystemdIsAsked(t)
		os.WriteFile(filepath.Join(os.Getenv("JOB"), "omitted"), []byte("1234\n"), 0o600)
		st, err := r.AttachJob(context.Background(), testJobID, 0, true, io.Discard)
		if err != nil || st.OutputOmitted != 1234 {
			t.Fatalf("got %+v, %v; want 1234 bytes left out", st, err)
		}
	})

	t.Run("EndedWhileSystemdWasAsked", func(t *testing.T) {
		r := endingWhileSystemdIsAsked(t)
		st, err := r.AttachJob(context.Background(), testJobID, 0, false, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != deploykit.JobSucceeded || st.ExitCode == nil || *st.ExitCode != 0 {
			t.Errorf("a job that ended as systemd was asked reads as %q", st.State)
		}
	})

	t.Run("LostWhenItsUnitIsGoneWithoutAnExitCode", func(t *testing.T) {
		fakeBin(t, map[string]string{"systemd-run": `exit 0`, "systemctl": `echo inactive`})
		r := systemd.NewJobRunner(fileMachine(t), filepath.Join(t.TempDir(), "jobs"), "/bin/true")
		if err := r.StartJob(context.Background(), testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		st, err := r.AttachJob(context.Background(), testJobID, 0, false, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != deploykit.JobLost || st.ExitCode != nil {
			t.Errorf("state=%q exit code=%v, want lost without one", st.State, st.ExitCode)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		r := systemd.NewJobRunner(fileMachine(t), t.TempDir(), "/bin/true")
		_, err := r.AttachJob(context.Background(), testJobID, 0, false, io.Discard)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestJobRunner_CancelJob(t *testing.T) {
	setup := func(t *testing.T, stop string) (*systemd.JobRunner, string) {
		dir := filepath.Join(t.TempDir(), "jobs")
		jobDir := filepath.Join(dir, testJobID.String())
		t.Setenv("JOB", jobDir)
		t.Setenv("FAKE_SD", t.TempDir())
		fakeBin(t, map[string]string{
			"systemd-run": `exit 0`,
			"systemctl": `for u in "$@"; do :; done
if [ "$1" = stop ]; then ` + stop + `; exit; fi
if [ -e "$FAKE_SD/$u.stopped" ]; then echo inactive; else echo active; fi
`,
		})
		r := systemd.NewJobRunner(fileMachine(t), dir, "/bin/true")
		if err := r.StartJob(context.Background(), testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		return r, jobDir
	}
	mustEndAs := func(t *testing.T, r *systemd.JobRunner, jobDir, exit string, want deploykit.JobState) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(jobDir, "exit"), []byte(exit), 0o600); err != nil {
			t.Fatal(err)
		}
		if st, err := r.AttachJob(context.Background(), testJobID, 0, false, io.Discard); err != nil || st.State != want {
			t.Errorf("ended with %q as %+v, %v; want %q", exit, st, err, want)
		}
	}

	t.Run("OK", func(t *testing.T) {
		r, _ := setup(t, `echo 143 > "$JOB/exit"; touch "$FAKE_SD/$u.stopped"`)
		st, err := r.CancelJob(context.Background(), testJobID)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != deploykit.JobCancelled || st.ExitCode == nil || *st.ExitCode != 143 {
			t.Errorf("state=%q exit code=%v, want cancelled with 143", st.State, st.ExitCode)
		}
	})

	t.Run("StoppedWithoutAnExitCode", func(t *testing.T) {
		r, _ := setup(t, `touch "$FAKE_SD/$u.stopped"`)
		st, err := r.CancelJob(context.Background(), testJobID)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != deploykit.JobCancelled || st.ExitCode != nil {
			t.Errorf("state=%q exit code=%v, want cancelled without one", st.State, st.ExitCode)
		}
	})

	t.Run("EndedBefore", func(t *testing.T) {
		r, jobDir := setup(t, `exit 0`)
		mustEndAs(t, r, jobDir, "0\n", deploykit.JobSucceeded)
		if st, err := r.CancelJob(context.Background(), testJobID); err != nil || st.State != deploykit.JobSucceeded {
			t.Errorf("got %+v, %v; want it still succeeded", st, err)
		}
	})

	t.Run("ErrNotStoppedGoesOn", func(t *testing.T) {
		r, jobDir := setup(t, `exit 1`)
		if st, err := r.CancelJob(context.Background(), testJobID); err == nil {
			t.Fatalf("systemd refused to stop the job, but it reads as %q", st.State)
		}
		mustEndAs(t, r, jobDir, "0\n", deploykit.JobSucceeded)
	})

	t.Run("ErrInterruptedWhileStopping", func(t *testing.T) {
		r, jobDir := setup(t, `touch "$FAKE_SD/stopping"; exec sleep 3600`)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := r.CancelJob(ctx, testJobID)
			done <- err
		}()
		waitForFile(t, filepath.Join(os.Getenv("FAKE_SD"), "stopping"))
		cancel()
		if err := <-done; err == nil {
			t.Fatal("interrupted without an error")
		}
		mustEndAs(t, r, jobDir, "143\n", deploykit.JobCancelled)
	})
}

func endingWhileSystemdIsAsked(t *testing.T) *systemd.JobRunner {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "jobs")
	jobDir := filepath.Join(dir, testJobID.String())
	t.Setenv("JOB", jobDir)
	fakeBin(t, map[string]string{
		"systemd-run": `exit 0`,
		"systemctl": `if [ ! -e "$JOB/exit" ]; then echo last >> "$JOB/log"; echo 0 > "$JOB/exit"; fi
echo inactive
`,
	})
	r := systemd.NewJobRunner(fileMachine(t), dir, "/bin/true")
	if err := r.StartJob(context.Background(), testJobID, []string{"true"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "log"), []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRunJob(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "argv"), []byte(`["sh","-c","echo out; echo err >&2; exit 4"]`), 0o600)
	if err := systemd.RunJob(context.Background(), fileMachine(t), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "log")); string(b) != "out\nerr\n" {
		t.Errorf("log %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "exit")); !bytes.Equal(b, []byte("4\n")) {
		t.Errorf("exit %q, want 4", b)
	}
}

func TestRunJob_RecordsTheSignalThatKilledIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "argv"), []byte(`["sh","-c","kill -TERM $$"]`), 0o600)
	if err := systemd.RunJob(context.Background(), fileMachine(t), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "exit")); string(b) != "143\n" {
		t.Errorf("exit %q, want 128 and SIGTERM's 15", b)
	}
}

func TestRunJob_KeepsTheStartAndEndOfItsLog(t *testing.T) {
	t.Parallel()
	const head, most = deploykit.JobOutputHead, deploykit.MaxJobOutput
	const omitted = head / 3
	dir := t.TempDir()
	output := numberedLines(most + omitted)
	in := filepath.Join(t.TempDir(), "output")
	if err := os.WriteFile(in, output, 0o600); err != nil {
		t.Fatal(err)
	}
	argv, _ := json.Marshal([]string{"sh", "-c", `cat "$1"; exit 3`, "sh", in})
	os.WriteFile(filepath.Join(dir, "argv"), argv, 0o600)
	if err := systemd.RunJob(context.Background(), fileMachine(t), dir); err != nil {
		t.Fatal(err)
	}

	want := slices.Concat(output[:head], output[head+omitted:])
	if log, err := os.ReadFile(filepath.Join(dir, "log")); err != nil || !bytes.Equal(log, want) {
		t.Errorf("the log holds %d bytes (%v), want the %d of its start and end", len(log), err, len(want))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "omitted")); string(b) != strconv.Itoa(omitted)+"\n" {
		t.Errorf("omitted %q, want %d", b, omitted)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "exit")); string(b) != "3\n" {
		t.Errorf("exit %q, want the job's own 3", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "log.end")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the end is still kept apart: %v", err)
	}
}

func numberedLines(size int) []byte {
	var b []byte
	for i := 0; len(b) < size; i++ {
		b = fmt.Appendf(b, "line %d of a job's output\n", i)
	}
	return b[:size]
}

func TestRunJob_EndsWithoutItsBackgroundProcess(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	argv, _ := json.Marshal([]string{"sh", "-c", `echo out; sleep 3600 & echo $! > "$1"; exit 0`, "sh", pidFile})
	os.WriteFile(filepath.Join(dir, "argv"), argv, 0o600)
	if err := systemd.RunJob(context.Background(), fileMachine(t), dir); err != nil {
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
		t.Errorf("the job's background process ended with it: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "exit")); string(b) != "0\n" {
		t.Errorf("exit %q, want 0", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "log")); string(b) != "out\n" {
		t.Errorf("log %q", b)
	}
}

func TestJobRunner_DeleteJob(t *testing.T) {
	setup := func(t *testing.T, systemctl string) (*systemd.JobRunner, string) {
		fakeBin(t, map[string]string{"systemd-run": `echo run >> "$CALLS"`, "systemctl": systemctl})
		t.Setenv("CALLS", filepath.Join(t.TempDir(), "calls"))
		dir := filepath.Join(t.TempDir(), "jobs")
		r := systemd.NewJobRunner(fileMachine(t), dir, "/bin/true")
		if err := r.StartJob(context.Background(), testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		return r, filepath.Join(dir, testJobID.String())
	}
	ctx := context.Background()

	t.Run("OKAndNeverRunsAgain", func(t *testing.T) {
		r, dir := setup(t, "echo inactive")
		os.WriteFile(filepath.Join(dir, "exit"), []byte("0\n"), 0o600)
		if ids, err := r.FindJobs(ctx); err != nil || len(ids) != 1 || ids[0] != testJobID {
			t.Fatalf("jobs %v, %v; want the one", ids, err)
		}
		for range 2 {
			if err := r.DeleteJob(ctx, testJobID); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.StartJob(ctx, testJobID, []string{"true"}); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(os.Getenv("CALLS")); string(b) != "run\n" {
			t.Errorf("a late start ran the deleted job again: %q", b)
		}
		if ids, err := r.FindJobs(ctx); err != nil || len(ids) != 0 {
			t.Errorf("jobs %v, %v; want none", ids, err)
		}
	})

	t.Run("ErrRunning", func(t *testing.T) {
		r, dir := setup(t, "echo active")
		if err := r.DeleteJob(ctx, testJobID); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("err=%v, want ECONFLICT", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "argv")); err != nil {
			t.Error("the running job's folder is gone")
		}
	})

	t.Run("ErrWhenSystemdCantBeAsked", func(t *testing.T) {
		r, dir := setup(t, "exit 1")
		if err := r.DeleteJob(ctx, testJobID); err == nil {
			t.Fatal("deleted a job that may be running")
		}
		if _, err := os.Stat(filepath.Join(dir, "argv")); err != nil {
			t.Error("the job's folder is gone")
		}
	})

	t.Run("ErrNoID", func(t *testing.T) {
		r, dir := setup(t, "echo inactive")
		if err := r.DeleteJob(ctx, deploykit.JobID{}); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("err=%v, want ENOTFOUND", err)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Error("another job's folder is gone")
		}
	})
}

func TestJobRunner_FindJobs_BeforeAnyJob(t *testing.T) {
	r := systemd.NewJobRunner(fileMachine(t), filepath.Join(t.TempDir(), "jobs"), "/bin/true")
	if ids, err := r.FindJobs(context.Background()); err != nil || len(ids) != 0 {
		t.Fatalf("jobs %v, %v; want none", ids, err)
	}
}
