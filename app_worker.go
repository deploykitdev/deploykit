package deploykit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

type appWorker struct {
	r       *Reconciler
	engine  *changeCounter
	id      AppID
	wakeups chan struct{}

	spec      *AppSpec
	interrupt context.CancelFunc

	loggedErr string

	record        *AppRecord
	recordUnsaved bool
	waitingSince  time.Time
	pullFailedAt  time.Time

	hashedSpec *AppSpec
	hashes     map[string]string
}

func newAppWorker(r *Reconciler, app *AppSpec) *appWorker {
	return &appWorker{r: r, engine: &changeCounter{ContainerEngine: r.engine}, id: app.AppID, spec: app, wakeups: make(chan struct{}, 1)}
}

func (w *appWorker) wakeUp() {
	select {
	case w.wakeups <- struct{}{}:
	default:
	}
}

func (w *appWorker) run() {
	for {
		spec, ctx, done := w.begin()
		state, wait, err := w.step(ctx, spec)
		interrupted := ctx.Err() != nil
		done()
		if w.r.ctx.Err() != nil {
			return
		}
		if interrupted {
			continue
		}
		if err != nil {
			w.restartClock()
			state, wait = w.stateAfterError(spec, err), w.r.PollInterval
		}
		w.logOnce(err)
		w.r.report(state)
		if err == nil && state.Phase == AppRemoved && w.retire(spec) {
			return
		}
		select {
		case <-w.r.ctx.Done():
			return
		case <-w.wakeups:
		case <-time.After(wait):
		}
	}
}

func (w *appWorker) logOnce(err error) {
	said := ""
	if err != nil {
		said = err.Error()
	}
	if said != "" && said != w.loggedErr {
		w.r.Logger.Warn("app not reconciled", "app", w.id, "err", err)
	}
	w.loggedErr = said
}

func (w *appWorker) begin() (*AppSpec, context.Context, context.CancelFunc) {
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	ctx, cancel := context.WithCancel(w.r.ctx)
	w.interrupt = cancel
	return w.spec, ctx, cancel
}

func (w *appWorker) retire(removed *AppSpec) bool {
	w.r.applying.Lock()
	defer w.r.applying.Unlock()
	if w.spec != removed {
		return false
	}
	if err := w.r.specs.DeleteAppSpec(w.id); err != nil {
		w.r.Logger.Error("removed app's spec not deleted", "app", w.id, "err", err)
	}
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	delete(w.r.workers, w.id)
	return true
}

func (w *appWorker) stateAfterError(spec *AppSpec, err error) *AppState {
	state := &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppStarting}
	switch spec.Want {
	case WantStopped:
		state.Phase = AppStopped
	case WantRemoved:
		state.Phase = AppRemoving
	}
	if last := w.r.lastReport(spec.AppID); last != nil && last.DeploymentID == spec.DeploymentID {
		copied := *last
		state = &copied
	}
	if !errors.As(err, &state.Problem) {
		state.Problem = &AppProblem{Code: ProblemNoEngine, Detail: err.Error()}
	}
	return state
}

func (w *appWorker) step(ctx context.Context, spec *AppSpec) (*AppState, time.Duration, error) {
	switch spec.Want {
	case WantRemoved:
		return w.remove(ctx, spec)
	case WantStopped:
		return w.stop(ctx, spec)
	}
	return w.keepRunning(ctx, spec)
}

func (w *appWorker) remove(ctx context.Context, spec *AppSpec) (*AppState, time.Duration, error) {
	found, err := w.findContainers(ctx)
	if err != nil {
		return nil, 0, err
	}
	w.r.report(&AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppRemoving})
	if err := w.stopAll(ctx, spec, found); err != nil {
		return nil, 0, err
	}
	if err := w.deleteAll(ctx, found); err != nil {
		return nil, 0, err
	}
	if err := w.engine.DeleteNetworkAndFiles(ctx, spec.AppID); err != nil {
		return nil, 0, fmt.Errorf("delete network and files: %w", err)
	}
	if spec.DeleteVolumes {
		if err := w.engine.DeleteVolumes(ctx, spec.AppID); err != nil {
			return nil, 0, fmt.Errorf("delete volumes: %w", err)
		}
	}
	w.record = &AppRecord{}
	w.clearClocks()
	if err := w.r.records.DeleteAppRecord(spec.AppID); err != nil {
		return nil, 0, err
	}
	return &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppRemoved}, w.r.ResyncInterval, nil
}

func (w *appWorker) stop(ctx context.Context, spec *AppSpec) (*AppState, time.Duration, error) {
	if err := w.loadRecord(); err != nil {
		return nil, 0, err
	}
	found, err := w.findContainers(ctx)
	if err != nil {
		return nil, 0, err
	}
	w.clearClocks()
	if !w.record.Live.IsZero() || w.record.Problem != nil || w.record.Late != nil {
		w.record.Live, w.record.Problem, w.record.Late = DeploymentID{}, nil, nil
		w.saveRecordNowOrLater()
	}
	if err := w.stopAll(ctx, spec, found); err != nil {
		return nil, 0, err
	}
	return &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppStopped}, w.r.ResyncInterval, nil
}

func (w *appWorker) keepRunning(ctx context.Context, spec *AppSpec) (*AppState, time.Duration, error) {
	if err := w.loadRecord(); err != nil {
		return nil, 0, err
	}
	v, err := w.look(ctx, spec)
	if err != nil {
		return nil, 0, err
	}
	if w.recordUnsaved {
		w.saveRecordNowOrLater()
	}
	w.rememberDone(v)
	switch w.record.stageOf(spec.DeploymentID) {
	case stageLive:
		return w.keepLive(ctx, v)
	case stageFailed:
		return w.continueFailed(ctx, v)
	case stageLate:
		return w.continueLate(ctx, v)
	case stageNew:
		if err := w.beginRollout(ctx, v); err != nil {
			return nil, 0, err
		}
	}
	return w.rollOut(ctx, v)
}

func (w *appWorker) keepLive(ctx context.Context, v *appView) (*AppState, time.Duration, error) {
	w.clearClocks()
	if w.record.Late != nil {
		w.record.Late = nil
		w.saveRecordNowOrLater()
	}
	refused, err := splitRefusal(w.pullMissing(ctx, v))
	if err == nil && refused == nil {
		refused, err = splitRefusal(w.startMissing(ctx, v))
	}
	if err != nil {
		return nil, 0, err
	}
	if v, err = w.lookAgainIfChanged(ctx, v); err != nil {
		return nil, 0, err
	}
	if refused == nil && v.allReady() {
		return w.deleteOld(ctx, v)
	}
	if refused == nil {
		refused = v.firstProblem()
	}
	return v.state(AppDegraded, refused), w.r.MinUptime, nil
}

func (w *appWorker) findContainers(ctx context.Context) ([]*Container, error) {
	found, err := w.engine.FindContainers(ctx, w.id)
	if err != nil {
		return nil, fmt.Errorf("find containers: %w", err)
	}
	sortByAge(found)
	return found, nil
}

func (w *appWorker) look(ctx context.Context, spec *AppSpec) (*appView, error) {
	changes := w.engine.changes.Load()
	found, err := w.findContainers(ctx)
	if err != nil {
		return nil, err
	}
	v := newAppView(spec, found, w.hashesOf(spec), w.record, w.r.MinUptime)
	v.changesSeen = changes
	return v, nil
}

func (w *appWorker) lookAgainIfChanged(ctx context.Context, v *appView) (*appView, error) {
	if v.changesSeen == w.engine.changes.Load() {
		return v, nil
	}
	return w.look(ctx, v.spec)
}

func (w *appWorker) hashesOf(spec *AppSpec) map[string]string {
	if w.hashedSpec != spec {
		w.hashedSpec, w.hashes = spec, spec.containerHashes()
	}
	return w.hashes
}

func (w *appWorker) restartClock() {
	if !w.waitingSince.IsZero() {
		w.waitingSince = time.Now()
	}
}

func (w *appWorker) clearClocks() {
	w.waitingSince, w.pullFailedAt = time.Time{}, time.Time{}
}

func (w *appWorker) loadRecord() error {
	if w.record != nil {
		return nil
	}
	record, err := w.r.records.LoadAppRecord(w.id)
	if err != nil {
		return &AppProblem{Code: ProblemNoRecord, Detail: "load: " + err.Error()}
	}
	if record == nil {
		record = &AppRecord{}
	}
	w.record = record
	return nil
}

func (w *appWorker) saveRecord(record *AppRecord) error {
	if err := w.r.records.SaveAppRecord(w.id, record); err != nil {
		return &AppProblem{Code: ProblemNoRecord, Detail: "save: " + err.Error()}
	}
	w.record, w.recordUnsaved = record, false
	return nil
}

func (w *appWorker) saveRecordNowOrLater() {
	err := w.r.records.SaveAppRecord(w.id, w.record)
	if w.recordUnsaved = err != nil; w.recordUnsaved {
		w.r.Logger.Error("app record not saved", "app", w.id, "err", err)
	}
}

func (w *appWorker) rememberDone(v *appView) {
	for _, x := range v.spec.Containers {
		if c := v.current[x.Name]; x.RunOnce && c != nil && c.endedWell() && !slices.Contains(w.record.Done, c.Hash) {
			w.record = w.record.withDone(c.Hash)
			w.saveRecordNowOrLater()
		}
	}
}

func (w *appWorker) rememberBegun(ctx context.Context, c *Container) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if slices.Contains(w.record.Begun, c.Hash) {
		return nil
	}
	return w.saveRecord(w.record.withBegun(c.Hash))
}

func (w *appWorker) forgetBegun(c *Container) {
	w.record = w.record.withoutBegun(c.Hash)
	w.saveRecordNowOrLater()
}

func (w *appWorker) stopContainer(ctx context.Context, c *Container) error {
	if err := w.engine.StopContainer(ctx, c, w.r.StopTimeout); err != nil {
		return fmt.Errorf("stop %s: %w", c.Name, err)
	}
	c.Status = ContainerExited
	return nil
}

func (w *appWorker) stopAll(ctx context.Context, spec *AppSpec, containers []*Container) error {
	byDepth := map[int][]*Container{}
	deepest := 0
	for _, c := range containers {
		if !c.Status.Up() {
			continue
		}
		depth := spec.dependencyDepth(c.Name)
		byDepth[depth] = append(byDepth[depth], c)
		deepest = max(deepest, depth)
	}
	for depth := deepest; depth >= 0; depth-- {
		if err := inParallel(byDepth[depth], func(c *Container) error { return w.stopContainer(ctx, c) }); err != nil {
			return err
		}
	}
	return nil
}

func (w *appWorker) deleteAll(ctx context.Context, containers []*Container) error {
	return inParallel(containers, func(c *Container) error {
		if err := w.engine.DeleteContainer(ctx, c); err != nil {
			return fmt.Errorf("delete %s: %w", c.Name, err)
		}
		return nil
	})
}

func splitRefusal(err error) (refused *AppProblem, outage error) {
	if errors.As(err, &refused) && refused.Code != ProblemNoRecord {
		return refused, nil
	}
	return nil, err
}

func sortByAge(containers []*Container) {
	slices.SortStableFunc(containers, func(a, b *Container) int { return a.CreatedAt.Compare(b.CreatedAt) })
}

func inParallel[T any](items []T, do func(T) error) error {
	errs := make([]error, len(items))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Go(func() { errs[i] = do(item) })
	}
	wg.Wait()
	return errors.Join(errs...)
}
