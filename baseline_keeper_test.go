package deploykit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

var everythingOn = deploykit.Baseline{
	deploykit.BaselineDocker:          deploykit.BaselineOn,
	deploykit.BaselineSecurityUpdates: deploykit.BaselineOn,
	deploykit.BaselineTimeSync:        deploykit.BaselineOn,
}

func TestBaselineKeeper_PutsRightWhatIsWrong(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.find(deploykit.BaselineTimeSync, deploykit.BaselineOK)
		f.apply(everythingOn)
		f.mustBe("docker fixing")
		time.Sleep(fixTime)
		f.mustBe("docker ok, security_updates fixing")
		time.Sleep(fixTime)
		f.mustBe("docker ok, security_updates ok, time_sync ok")
		f.mustHaveFixed("docker on", "security_updates on")
	})
}

func TestBaselineKeeper_LeavesAloneWhatIsRight(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.find(deploykit.BaselineDocker, deploykit.BaselineOK)
		f.find(deploykit.BaselineSecurityUpdates, deploykit.BaselineUnsupported)
		f.find(deploykit.BaselineTimeSync, deploykit.BaselineNotNeeded)
		f.apply(everythingOn)
		time.Sleep(24 * time.Hour)
		f.mustBe("docker ok, security_updates unsupported, time_sync not_needed")
		f.mustHaveFixed()
	})
}

func TestBaselineKeeper_TouchesNothingUntilTold(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		time.Sleep(24 * time.Hour)
		f.mustBe("")
		f.mustHaveFixed()
	})
}

func TestBaselineKeeper_UndoesAChangeMadeByHand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.find(deploykit.BaselineDocker, deploykit.BaselineOK)
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		f.mustBe("docker ok")
		f.find(deploykit.BaselineDocker, deploykit.BaselineWrong)
		time.Sleep(f.keeper.CheckInterval + fixTime)
		f.mustBe("docker ok")
		f.mustHaveFixed("docker on")
	})
}

func TestBaselineKeeper_FollowsAChangedSetting(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.find(deploykit.BaselineSecurityUpdates, deploykit.BaselineOK)
		f.apply(deploykit.Baseline{deploykit.BaselineSecurityUpdates: deploykit.BaselineOn})
		f.mustBe("security_updates ok")

		f.find(deploykit.BaselineSecurityUpdates, deploykit.BaselineWrong)
		f.apply(deploykit.Baseline{deploykit.BaselineSecurityUpdates: deploykit.BaselineOff})
		f.mustBe("security_updates fixing")
		time.Sleep(fixTime)
		f.mustBe("security_updates ok")
		f.mustHaveFixed("security_updates off")

		f.apply(deploykit.Baseline{})
		f.mustBe("")
	})
}

func TestBaselineKeeper_RetriesLessAndLessOften(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.exitCode, f.output = 12, "No space left on device\n" })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		for _, wait := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
			time.Sleep(fixTime)
			f.mustBe("docker failed no_space")
			f.mustHaveFixed("docker on")
			if r := f.reports()[0]; r.Output != "No space left on device" || time.Until(r.NextAttemptAt) != wait*time.Minute {
				t.Fatalf("report=%+v, want the next try in %d minutes", r, wait)
			}
			time.Sleep(wait*time.Minute - time.Millisecond)
			f.mustBe("docker failed no_space")
			f.mustHaveFixed()
			time.Sleep(time.Millisecond)
		}
		f.set(func() { f.exitCode = 0 })
		time.Sleep(fixTime + time.Hour + fixTime)
		f.mustBe("docker ok")
	})
}

func TestBaselineKeeper_ForgetsItsFailuresOnceItIsRight(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.exitCode = 10 })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(fixTime)
		f.mustBe("docker failed install_failed")
		f.find(deploykit.BaselineDocker, deploykit.BaselineOK)
		time.Sleep(f.keeper.RetryDelay)
		f.mustBe("docker ok")
		f.find(deploykit.BaselineDocker, deploykit.BaselineWrong)
		time.Sleep(f.keeper.CheckInterval + fixTime)
		f.mustBe("docker failed install_failed")
		if wait := time.Until(f.reports()[0].NextAttemptAt); wait != f.keeper.RetryDelay {
			t.Errorf("tries again in %s, want %s", wait, f.keeper.RetryDelay)
		}
	})
}

func TestBaselineKeeper_TriesAgainAfterTheClockWasSetBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.keeper.Close()
		failedAhead := &deploykit.BaselineReport{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineFailed, Problem: deploykit.BaselineInstallFailed, NextAttemptAt: time.Now().Add(100 * 24 * time.Hour)}
		if err := f.SaveBaseline(&deploykit.BaselineRecord{
			Baseline: deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn},
			Reports:  map[deploykit.BaselineItem]*deploykit.BaselineReport{deploykit.BaselineDocker: failedAhead},
		}); err != nil {
			t.Fatal(err)
		}
		f.open()
		time.Sleep(fixTime)
		f.mustBe("docker ok")
	})
}

func TestBaselineKeeper_NoticesARepairMadeByHandBeforeItsNextTry(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.exitCode = 10 })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(3 * time.Hour)
		f.mustBe("docker failed install_failed")
		f.fixes.forgetDone()
		f.find(deploykit.BaselineDocker, deploykit.BaselineOK)
		time.Sleep(f.keeper.CheckInterval)
		f.mustBe("docker ok")
	})
}

func TestBaselineKeeper_WaitsForOtherWork(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.find(deploykit.BaselineDocker, deploykit.BaselineWaiting)
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(time.Hour)
		f.mustBe("docker waiting")
		f.mustHaveFixed()
		f.find(deploykit.BaselineDocker, deploykit.BaselineWrong)
		time.Sleep(f.keeper.BusyInterval + fixTime)
		f.mustBe("docker ok")
	})
}

func TestBaselineKeeper_WorkInBetweenDoesNotShortenTheWaitForARetry(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.exitCode = 11 })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(fixTime)
		f.find(deploykit.BaselineDocker, deploykit.BaselineWaiting)
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn, deploykit.BaselineTimeSync: "?"})
		f.mustBe("docker failed start_failed, time_sync unsupported")
		f.find(deploykit.BaselineDocker, deploykit.BaselineWrong)
		time.Sleep(f.keeper.RetryDelay - time.Second)
		f.mustHaveFixed("docker on")
	})
}

func TestBaselineKeeper_SkipsWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn, "firewall": deploykit.BaselineOn, deploykit.BaselineSecurityUpdates: "sundays"})
		time.Sleep(fixTime)
		f.mustBe("docker ok, security_updates unsupported, firewall unsupported")
		f.mustHaveFixed("docker on")
	})
}

func TestBaselineKeeper_SaysWhenItCannotCheck(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.checkErr = errors.New("systemctl: timed out") })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		f.mustBe("docker failed check_failed")
		f.set(func() { f.checkErr = nil })
		time.Sleep(f.keeper.RetryDelay + fixTime)
		f.mustBe("docker ok")
	})
}

func TestBaselineKeeper_AFixThatChangedNothingHasFailed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.stillWrong = true })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(fixTime)
		f.mustBe("docker failed config_failed")
	})
}

func TestBaselineKeeper_AFixThatCannotStartIsNotUnderWay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.startErr = errors.New("systemd-run: refused") })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		f.mustBe("docker failed install_failed")
		if got, want := f.reports()[0].Output, "systemd-run: refused"; got != want {
			t.Errorf("output=%q, want %q", got, want)
		}
		if f.keeper.IsFixing() {
			t.Error("still fixing")
		}
	})
}

func TestBaselineKeeper_AFixThatARebootEndedIsNotUnderWay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.rebooted = true })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(fixTime)
		f.mustBe("docker failed interrupted")
		if f.keeper.IsFixing() {
			t.Error("still fixing")
		}
	})
}

func TestBaselineKeeper_FollowsTheSameFixAfterLosingSightOfIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() { f.attachErr = errors.New("systemctl: timed out") })
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		f.mustBe("docker fixing")
		f.set(func() { f.attachErr = nil })
		time.Sleep(f.keeper.AttachDelay + fixTime)
		f.mustBe("docker ok")
		if n := f.fixes.started()[deploykit.BaselineDocker]; n != 1 {
			t.Errorf("started %d fixes, want 1", n)
		}
	})
}

func TestBaselineKeeper_KeepsTheEndOfALongOutput(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.set(func() {
			f.exitCode, f.output = 10, strings.Repeat("unpacking docker\n", 1000)+"no installation candidate\n"
		})
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		time.Sleep(fixTime)
		got := f.reports()[0].Output
		if len(got) > deploykit.MaxBaselineOutput || !strings.HasPrefix(got, "unpacking docker\n") || !strings.HasSuffix(got, "\nno installation candidate") {
			t.Errorf("output of %d bytes=%q, want whole lines up to the last in at most %d", len(got), got, deploykit.MaxBaselineOutput)
		}
	})
}

func TestBaselineKeeper_KeepsTheLastBaselineWhenANewOneCannotBeSaved(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newBaselineFixture(t)
		f.find(deploykit.BaselineDocker, deploykit.BaselineOK)
		f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		f.mustBe("docker ok")
		full := errors.New("no space left on device")
		f.set(func() { f.saveErr = full })
		if err := f.keeper.ApplyBaseline(everythingOn); !errors.Is(err, full) {
			t.Fatalf("err=%v, want %v", err, full)
		}
		f.mustBe("docker ok")
		f.set(func() { f.saveErr = nil })
		if err := f.keeper.ApplyBaseline(everythingOn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		f.mustBe("docker ok, security_updates ok, time_sync ok")
	})
}

func TestBaselineKeeper_InterruptedAtEveryStep(t *testing.T) {
	t.Parallel()
	for step := 1; ; step++ {
		interrupted := false
		t.Run(fmt.Sprint(step), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newBaselineFixture(t)
				f.apply(everythingOn)
				f.keeper.Close()
				f.forgetEverythingBut(everythingOn)
				steps, killed := 0, false
				killAtStep := func(done bool) {
					if killed {
						runtime.Goexit()
					}
					if !done {
						return
					}
					if steps++; steps == step {
						interrupted, killed = true, true
						runtime.Goexit()
					}
				}
				f.set(func() { f.step = killAtStep })
				f.open()
				time.Sleep(time.Hour)
				f.set(func() { f.step = nil })
				f.keeper.Close()
				f.open()
				time.Sleep(time.Hour)
				f.mustBe("docker ok, security_updates ok, time_sync ok")
				for item, n := range f.fixes.started() {
					if n > 1 {
						t.Errorf("%s was fixed %d times", item, n)
					}
				}
				if f.fixes.atOnce > 1 {
					t.Errorf("%d fixes ran at once", f.fixes.atOnce)
				}
				if left, _ := f.fixes.FindJobs(t.Context()); len(left) != 0 || f.keeper.IsFixing() {
					t.Errorf("left %v behind, fixing=%v", left, f.keeper.IsFixing())
				}
			})
		})
		if !interrupted {
			if step < 10 {
				t.Fatalf("only %d steps, so nothing was interrupted", step)
			}
			return
		}
	}
}

func TestBaselineExitCode(t *testing.T) {
	t.Parallel()
	seen := map[int]bool{}
	for _, p := range []deploykit.BaselineProblem{deploykit.BaselineInstallFailed, deploykit.BaselineStartFailed, deploykit.BaselineNoSpace, deploykit.BaselineConfigFailed} {
		code, ok := deploykit.BaselineExitCode(fmt.Errorf("fix: %w", &deploykit.BaselineFixError{Problem: p, Err: io.EOF}))
		if !ok || code < 10 || seen[code] {
			t.Errorf("%s: code=%d ok=%v", p, code, ok)
		}
		seen[code] = true
	}
	if _, ok := deploykit.BaselineExitCode(io.EOF); ok {
		t.Error("another error has a baseline exit code")
	}
}

const fixTime = 5 * time.Second

type baselineFixture struct {
	t      *testing.T
	keeper *deploykit.BaselineKeeper
	fixes  *pretendFixes

	mu         sync.Mutex
	step       func(done bool)
	finding    map[deploykit.BaselineItem]deploykit.BaselineState
	checkErr   error
	exitCode   int
	output     string
	stillWrong bool
	startErr   error
	attachErr  error
	rebooted   bool
	saved      []byte
	saveErr    error
}

func newBaselineFixture(t *testing.T) *baselineFixture {
	f := &baselineFixture{t: t, finding: map[deploykit.BaselineItem]deploykit.BaselineState{}}
	f.fixes = &pretendFixes{f: f, jobs: map[deploykit.JobID]*pretendFix{}}
	f.open()
	t.Cleanup(func() { f.keeper.Close() })
	return f
}

func (f *baselineFixture) open() {
	f.t.Helper()
	f.keeper = deploykit.NewBaselineKeeper(f, f.fixes, f, "/agent")
	if err := f.keeper.Open(); err != nil {
		f.t.Fatal(err)
	}
}

func (f *baselineFixture) reachStep(done bool) {
	f.mu.Lock()
	step := f.step
	f.mu.Unlock()
	if step != nil {
		step(done)
	}
}

func (f *baselineFixture) aStep() (done func()) {
	f.reachStep(false)
	return func() { f.reachStep(true) }
}

func (f *baselineFixture) forgetEverythingBut(baseline deploykit.Baseline) {
	f.t.Helper()
	f.finding = map[deploykit.BaselineItem]deploykit.BaselineState{}
	f.fixes.jobs = map[deploykit.JobID]*pretendFix{}
	f.fixes.counts, f.fixes.atOnce = nil, 0
	if err := f.SaveBaseline(&deploykit.BaselineRecord{Baseline: baseline}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *baselineFixture) CheckBaseline(ctx context.Context, item deploykit.BaselineItem, want deploykit.BaselineWant) (deploykit.BaselineState, error) {
	defer f.aStep()()
	f.mu.Lock()
	defer f.mu.Unlock()
	if finding := f.finding[item]; finding != "" {
		return finding, f.checkErr
	}
	return deploykit.BaselineWrong, f.checkErr
}

func (f *baselineFixture) LoadBaseline() (*deploykit.BaselineRecord, error) {
	if f.saved == nil {
		return nil, nil
	}
	var record deploykit.BaselineRecord
	return &record, json.Unmarshal(f.saved, &record)
}

func (f *baselineFixture) SaveBaseline(record *deploykit.BaselineRecord) error {
	defer f.aStep()()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	b, err := json.Marshal(record)
	f.saved = b
	return err
}

func (f *baselineFixture) apply(baseline deploykit.Baseline) {
	f.t.Helper()
	if err := f.keeper.ApplyBaseline(baseline); err != nil {
		f.t.Fatal(err)
	}
}

func (f *baselineFixture) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *baselineFixture) find(item deploykit.BaselineItem, finding deploykit.BaselineState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finding[item] = finding
}

func (f *baselineFixture) reports() (reports []*deploykit.BaselineReport) {
	f.t.Helper()
	synctest.Wait()
	enough := errors.New("enough")
	if err := f.keeper.WatchBaseline(f.t.Context(), func(r []*deploykit.BaselineReport) error {
		reports = r
		return enough
	}); !errors.Is(err, enough) {
		f.t.Fatal(err)
	}
	return reports
}

func (f *baselineFixture) mustBe(want string) {
	f.t.Helper()
	var got []string
	for _, r := range f.reports() {
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s %s", r.Item, r.State, r.Problem)))
	}
	if s := strings.Join(got, ", "); s != want {
		f.t.Fatalf("reports %q, want %q", s, want)
	}
}

func (f *baselineFixture) mustHaveFixed(want ...string) {
	f.t.Helper()
	synctest.Wait()
	if done := f.fixes.forgetDone(); !slices.Equal(done, want) {
		f.t.Fatalf("fixed %q, want %q", done, want)
	}
}

type pretendFix struct {
	item deploykit.BaselineItem
	name string
	done chan struct{}
}

type pretendFixes struct {
	f      *baselineFixture
	mu     sync.Mutex
	jobs   map[deploykit.JobID]*pretendFix
	done   []string
	counts map[deploykit.BaselineItem]int
	atOnce int
}

var _ deploykit.JobRunner = (*pretendFixes)(nil)

func (p *pretendFixes) started() map[deploykit.BaselineItem]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.counts)
}

func (p *pretendFixes) forgetDone() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	done := p.done
	p.done = nil
	return done
}

func (p *pretendFixes) StartJob(ctx context.Context, id deploykit.JobID, argv []string) error {
	defer p.f.aStep()()
	if len(argv) != 4 || argv[0] != "/agent" || argv[1] != deploykit.FixBaselineCommand {
		p.f.t.Errorf("argv=%q", argv)
	}
	p.f.mu.Lock()
	refused := p.f.startErr
	p.f.mu.Unlock()
	if refused != nil {
		return refused
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	running := 1
	for _, job := range p.jobs {
		select {
		case <-job.done:
		default:
			running++
		}
	}
	p.atOnce = max(p.atOnce, running)
	item, done := deploykit.BaselineItem(argv[2]), make(chan struct{})
	p.jobs[id] = &pretendFix{item: item, name: argv[2] + " " + argv[3], done: done}
	if p.counts == nil {
		p.counts = map[deploykit.BaselineItem]int{}
	}
	p.counts[item]++
	time.AfterFunc(fixTime, func() {
		defer close(done)
		p.f.mu.Lock()
		defer p.f.mu.Unlock()
		if p.f.exitCode == 0 && !p.f.stillWrong && !p.f.rebooted {
			p.f.finding[item] = deploykit.BaselineOK
		}
	})
	return nil
}

func (p *pretendFixes) AttachJob(ctx context.Context, id deploykit.JobID, offset int64, follow bool, w io.Writer) (*deploykit.JobStatus, error) {
	defer p.f.aStep()()
	p.f.mu.Lock()
	lost := p.f.attachErr
	p.f.mu.Unlock()
	if lost != nil {
		return nil, lost
	}
	p.mu.Lock()
	job := p.jobs[id]
	p.mu.Unlock()
	if job == nil {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "The server has no record of the job.")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-job.done:
	}
	p.mu.Lock()
	p.done = append(p.done, job.name)
	p.mu.Unlock()
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	io.WriteString(w, p.f.output)
	if p.f.rebooted {
		return &deploykit.JobStatus{State: deploykit.JobLost}, nil
	}
	return &deploykit.JobStatus{State: deploykit.JobSucceeded, ExitCode: new(p.f.exitCode)}, nil
}

func (p *pretendFixes) CancelJob(context.Context, deploykit.JobID) (*deploykit.JobStatus, error) {
	panic("the keeper never interrupts a fix")
}

func (p *pretendFixes) FindJobs(context.Context) ([]deploykit.JobID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Collect(maps.Keys(p.jobs)), nil
}

func (p *pretendFixes) DeleteJob(ctx context.Context, id deploykit.JobID) error {
	defer p.f.aStep()()
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	delete(p.jobs, id)
	return nil
}
