package deploykit

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"sync"
	"time"
)

const FixBaselineCommand = "fix-baseline"

const MaxBaselineOutput = 4 << 10

type BaselineKeeper struct {
	CheckInterval time.Duration
	BusyInterval  time.Duration
	RetryDelay    time.Duration
	MaxRetryDelay time.Duration
	AttachDelay   time.Duration

	Logger *slog.Logger

	checker BaselineChecker
	fixes   JobRunner
	store   BaselineStore
	bin     string
	ids     IDGenerator

	ctx     context.Context
	cancel  context.CancelFunc
	task    sync.WaitGroup
	changed chan struct{}

	mu     sync.Mutex
	record BaselineRecord
	news   chan struct{}
}

var _ BaselineRunner = (*BaselineKeeper)(nil)

func NewBaselineKeeper(checker BaselineChecker, fixes JobRunner, store BaselineStore, bin string) *BaselineKeeper {
	return &BaselineKeeper{
		CheckInterval: 10 * time.Minute,
		BusyInterval:  30 * time.Second,
		RetryDelay:    time.Minute,
		MaxRetryDelay: time.Hour,
		AttachDelay:   5 * time.Second,
		Logger:        slog.New(slog.DiscardHandler),
		checker:       checker,
		fixes:         fixes,
		store:         store,
		bin:           bin,
		changed:       make(chan struct{}, 1),
		news:          make(chan struct{}),
	}
}

func (k *BaselineKeeper) Open() error {
	if k.cancel != nil {
		return errors.New("baseline keeper: already opened")
	}
	record, err := k.store.LoadBaseline()
	if err != nil {
		k.Logger.Error("saved baseline not read", "err", err)
	}
	if record != nil {
		k.record = *record
	}
	if k.record.Reports == nil {
		k.record.Reports = map[BaselineItem]*BaselineReport{}
	}
	if k.record.Failures == nil {
		k.record.Failures = map[BaselineItem]int{}
	}
	k.ctx, k.cancel = context.WithCancel(context.Background())
	k.task.Go(k.run)
	return nil
}

func (k *BaselineKeeper) Close() error {
	if k.cancel == nil {
		return nil
	}
	k.cancel()
	k.task.Wait()
	return nil
}

func (k *BaselineKeeper) ApplyBaseline(baseline Baseline) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if maps.Equal(k.record.Baseline, baseline) {
		return nil
	}
	before := k.record.Baseline
	k.record.Baseline = maps.Clone(baseline)
	if err := k.saveLocked(); err != nil {
		k.record.Baseline = before
		return err
	}
	select {
	case k.changed <- struct{}{}:
	default:
	}
	return nil
}

func (k *BaselineKeeper) IsFixing() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.record.Fix != nil
}

func (k *BaselineKeeper) WatchBaseline(ctx context.Context, report func([]*BaselineReport) error) error {
	for {
		reports, news := k.reports()
		if err := report(reports); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-news:
		}
	}
}

func (k *BaselineKeeper) reports() ([]*BaselineReport, <-chan struct{}) {
	k.mu.Lock()
	defer k.mu.Unlock()
	reports := []*BaselineReport{}
	for _, item := range k.record.Baseline.items() {
		if r := k.record.Reports[item]; r != nil {
			reports = append(reports, r)
		}
	}
	return reports, k.news
}

func (k *BaselineKeeper) run() {
	k.finishInterruptedFixes()
	for k.ctx.Err() == nil {
		wait := k.checkAll()
		select {
		case <-k.ctx.Done():
		case <-k.changed:
		case <-time.After(wait):
		}
	}
}

func (k *BaselineKeeper) finishInterruptedFixes() {
	k.mu.Lock()
	fix := k.record.Fix
	k.mu.Unlock()
	if fix != nil {
		k.finish(fix)
	}
	left, err := k.fixes.FindJobs(k.ctx)
	if err != nil {
		k.Logger.Error("fixes left behind not listed", "err", err)
	}
	for _, id := range left {
		k.attach(id)
		k.forget(id)
	}
}

func (k *BaselineKeeper) checkAll() (wait time.Duration) {
	k.mu.Lock()
	items := k.record.Baseline.items()
	k.mu.Unlock()

	wait = k.CheckInterval
	for _, item := range items {
		if k.ctx.Err() != nil {
			return 0
		}
		wait = min(wait, k.keep(item))
	}
	return wait
}

func (k *BaselineKeeper) keep(item BaselineItem) (wait time.Duration) {
	k.mu.Lock()
	want := k.record.Baseline[item]
	last := k.record.Reports[item]
	k.mu.Unlock()

	finding, err := k.check(item, want)
	if k.ctx.Err() != nil {
		return 0
	}
	switch finding {
	case BaselineOK, BaselineNotNeeded, BaselineUnsupported:
		k.settled(item, want, finding)
		return k.CheckInterval
	}
	if last != nil && last.State == BaselineFailed && last.Want == want {
		if wait := time.Until(last.NextAttemptAt); 0 < wait && wait <= k.MaxRetryDelay {
			return wait
		}
	}
	if err != nil {
		k.Logger.Warn("baseline not checked", "item", item, "err", err)
		k.failed(item, want, BaselineCheckFailed, err.Error())
		return k.untilRetry(item)
	}
	if finding == BaselineWaiting {
		k.update(func(r *BaselineRecord) {
			r.set(&BaselineReport{Item: item, Want: want, State: BaselineWaiting})
		})
		return k.BusyInterval
	}
	return k.fix(item, want)
}

func (k *BaselineKeeper) check(item BaselineItem, want BaselineWant) (BaselineState, error) {
	if !item.Valid() || !want.Valid() {
		return BaselineUnsupported, nil
	}
	return k.checker.CheckBaseline(k.ctx, item, want)
}

func (k *BaselineKeeper) fix(item BaselineItem, want BaselineWant) (wait time.Duration) {
	fix := &BaselineFix{JobID: NewID[Job](&k.ids, time.Now()), Item: item, Want: want}
	k.Logger.Info("putting the server right", "item", item, "want", want)
	k.update(func(r *BaselineRecord) {
		r.Fix = fix
		r.set(&BaselineReport{Item: item, Want: want, State: BaselineFixing})
	})
	if err := k.fixes.StartJob(k.ctx, fix.JobID, []string{k.bin, FixBaselineCommand, string(item), string(want)}); err != nil && k.ctx.Err() == nil {
		k.Logger.Error("fix not started", "item", item, "err", err)
		k.failed(item, want, BaselineInstallFailed, err.Error())
		k.forget(fix.JobID)
		return k.untilRetry(item)
	}
	return k.finish(fix)
}

func (k *BaselineKeeper) finish(fix *BaselineFix) (wait time.Duration) {
	status, output := k.attach(fix.JobID)
	if k.ctx.Err() != nil {
		return 0
	}
	defer k.forget(fix.JobID)
	if status == nil || status.ExitCode == nil {
		k.failed(fix.Item, fix.Want, BaselineInterrupted, output)
		return k.untilRetry(fix.Item)
	}
	if *status.ExitCode != 0 {
		k.failed(fix.Item, fix.Want, baselineProblemOf(*status.ExitCode), output)
		return k.untilRetry(fix.Item)
	}
	finding, err := k.check(fix.Item, fix.Want)
	if err == nil && finding == BaselineWrong {
		k.failed(fix.Item, fix.Want, BaselineConfigFailed, output)
		return k.untilRetry(fix.Item)
	}
	k.Logger.Info("the server is right again", "item", fix.Item)
	k.settled(fix.Item, fix.Want, BaselineOK)
	return k.CheckInterval
}

func (k *BaselineKeeper) attach(id JobID) (*JobStatus, string) {
	for {
		output := &lastBytes{max: MaxBaselineOutput}
		status, err := k.fixes.AttachJob(k.ctx, id, 0, true, output)
		if err == nil || k.ctx.Err() != nil || ErrorCode(err) == ENOTFOUND {
			return status, output.String()
		}
		k.Logger.Warn("fix not followed", "job", id, "err", err)
		pause(k.ctx, k.AttachDelay)
	}
}

func (k *BaselineKeeper) forget(id JobID) {
	k.update(func(r *BaselineRecord) {
		if r.Fix != nil && r.Fix.JobID == id {
			r.Fix = nil
		}
	})
	if err := k.fixes.DeleteJob(k.ctx, id); err != nil && k.ctx.Err() == nil {
		k.Logger.Warn("fix not deleted", "job", id, "err", err)
	}
}

func (k *BaselineKeeper) settled(item BaselineItem, want BaselineWant, state BaselineState) {
	k.update(func(r *BaselineRecord) {
		delete(r.Failures, item)
		r.set(&BaselineReport{Item: item, Want: want, State: state})
	})
}

func (k *BaselineKeeper) failed(item BaselineItem, want BaselineWant, problem BaselineProblem, output string) {
	k.Logger.Warn("the server isn't as it should be", "item", item, "problem", problem, "output", output)
	k.update(func(r *BaselineRecord) {
		delay := k.RetryDelay
		for range r.Failures[item] {
			delay = min(delay*2, k.MaxRetryDelay)
		}
		r.Failures[item]++
		r.set(&BaselineReport{Item: item, Want: want, State: BaselineFailed, Problem: problem, Output: strings.TrimSpace(output), NextAttemptAt: time.Now().UTC().Add(delay)})
	})
}

func (k *BaselineKeeper) untilRetry(item BaselineItem) time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	return max(time.Until(k.record.Reports[item].NextAttemptAt), 0)
}

func (r *BaselineRecord) set(report *BaselineReport) {
	report.Since = time.Now().UTC()
	if last := r.Reports[report.Item]; last != nil && last.State == report.State && last.Want == report.Want {
		report.Since = last.Since
	}
	r.Reports[report.Item] = report
}

func (k *BaselineKeeper) update(change func(*BaselineRecord)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	before := k.record
	before.Reports, before.Failures = maps.Clone(k.record.Reports), maps.Clone(k.record.Failures)
	change(&k.record)
	if reflect.DeepEqual(before, k.record) {
		return
	}
	if err := k.saveLocked(); err != nil {
		k.Logger.Error("baseline not saved", "err", err)
	}
	if !reflect.DeepEqual(before.Reports, k.record.Reports) {
		close(k.news)
		k.news = make(chan struct{})
	}
}

func (k *BaselineKeeper) saveLocked() error { return k.store.SaveBaseline(&k.record) }

type lastBytes struct {
	max int
	b   []byte
}

func (l *lastBytes) Write(p []byte) (int, error) {
	l.b = append(l.b, p...)
	if past := len(l.b) - l.max; past > 0 {
		l.b = append(l.b[:0], l.b[past:]...)
		if _, rest, found := bytes.Cut(l.b, []byte("\n")); found {
			l.b = append(l.b[:0], rest...)
		}
	}
	return len(p), nil
}

func (l *lastBytes) String() string { return strings.ToValidUTF8(string(l.b), "") }
