package deploykit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"
)

type Reconciler struct {
	StartTimeout   time.Duration
	StopTimeout    time.Duration
	MinUptime      time.Duration
	PollInterval   time.Duration
	ResyncInterval time.Duration

	Logger *slog.Logger

	engine  ContainerEngine
	records AppRecordStore

	ctx    context.Context
	cancel context.CancelFunc
	tasks  sync.WaitGroup

	mu       sync.Mutex
	workers  map[AppID]*appWorker
	reports  map[AppID]appReport
	reported uint64
	news     chan struct{}
}

var _ AppRunner = (*Reconciler)(nil)

type appReport struct {
	number uint64
	state  *AppState
}

func NewReconciler(engine ContainerEngine, records AppRecordStore) *Reconciler {
	return &Reconciler{
		StartTimeout:   5 * time.Minute,
		StopTimeout:    10 * time.Second,
		MinUptime:      10 * time.Second,
		PollInterval:   time.Second,
		ResyncInterval: time.Minute,
		Logger:         slog.New(slog.DiscardHandler),
		engine:         engine,
		records:        records,
		workers:        map[AppID]*appWorker{},
		reports:        map[AppID]appReport{},
		news:           make(chan struct{}),
	}
}

func (r *Reconciler) Open() error {
	if r.cancel != nil {
		return errors.New("reconciler: already opened")
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.tasks.Go(r.watchEngine)
	return nil
}

func (r *Reconciler) Close() error {
	if r.cancel == nil {
		return nil
	}
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	r.tasks.Wait()
	return nil
}

func (r *Reconciler) watchEngine() {
	for r.ctx.Err() == nil {
		err := r.engine.WatchContainers(r.ctx, r.wake)
		if r.ctx.Err() != nil {
			return
		}
		r.Logger.Warn("container events lost", "err", err)
		pause(r.ctx, r.PollInterval)
	}
}

func (r *Reconciler) wake(id AppID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if w := r.workers[id]; w != nil {
		w.wakeUp()
	}
}

func (r *Reconciler) Apply(_ context.Context, spec *ServerSpec) error {
	for _, app := range spec.Apps {
		if err := app.Validate(); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx == nil || r.ctx.Err() != nil {
		return errors.New("reconciler: not open")
	}
	for _, app := range spec.Apps {
		w := r.workers[app.AppID]
		if w == nil {
			w = &appWorker{r: r, id: app.AppID, wakeups: make(chan struct{}, 1)}
			r.workers[app.AppID] = w
			w.spec = app
			r.tasks.Go(w.run)
			continue
		}
		if reflect.DeepEqual(w.spec, app) {
			continue
		}
		w.spec = app
		if w.interrupt != nil {
			w.interrupt()
		}
		w.wakeUp()
	}
	return nil
}

func (r *Reconciler) WatchApps(ctx context.Context, report func([]*AppState) error) error {
	var seen uint64
	for {
		states, latest, news := r.reportsAfter(seen)
		if len(states) > 0 {
			if err := report(states); err != nil {
				return err
			}
		}
		seen = latest
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-news:
		}
	}
}

func (r *Reconciler) reportsAfter(seen uint64) (states []*AppState, latest uint64, news <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.reports {
		if x.number > seen {
			states = append(states, x.state)
		}
	}
	return states, r.reported, r.news
}

func (r *Reconciler) report(state *AppState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if last, ok := r.reports[state.AppID]; ok && reflect.DeepEqual(last.state, state) {
		return
	}
	r.reported++
	r.reports[state.AppID] = appReport{number: r.reported, state: state}
	close(r.news)
	r.news = make(chan struct{})
}

func (r *Reconciler) lastReport(id AppID) *AppState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reports[id].state
}

func (r *Reconciler) ReadLogs(ctx context.Context, id AppID, filter LogFilter, each func(*LogLine) error) error {
	found, err := r.engine.FindContainers(ctx, id)
	if err != nil {
		return err
	}
	if filter.Container != "" {
		found = slices.DeleteFunc(found, func(c *Container) bool { return c.Name != filter.Container })
	}
	sortByAge(found)
	for _, c := range found {
		if err := r.engine.ReadLogs(ctx, c, filter, each); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) FollowLogs(ctx context.Context, id AppID, filter LogFilter, each func(*LogLine) error) error {
	var readers sync.WaitGroup
	defer readers.Wait()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var mu sync.Mutex
	next := map[string]LogFilter{}
	following := map[string]bool{}

	for first := true; ctx.Err() == nil; first = false {
		found, err := r.engine.FindContainers(ctx, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			break
		}
		mu.Lock()
		for _, c := range found {
			from, seen := next[c.ID]
			if following[c.ID] || seen && !c.Status.Up() || filter.Container != "" && filter.Container != c.Name {
				continue
			}
			if !seen {
				if from = filter; !first {
					from.Tail = 0
				}
			}
			from.Follow = true
			next[c.ID], following[c.ID] = from, true
			readers.Go(func() {
				err := r.engine.ReadLogs(ctx, c, from, func(line *LogLine) error {
					mu.Lock()
					defer mu.Unlock()
					next[c.ID] = LogFilter{After: line.Time}
					return each(line)
				})
				mu.Lock()
				defer mu.Unlock()
				following[c.ID] = false
				if err != nil {
					cancel(err)
				}
			})
		}
		mu.Unlock()
		pause(ctx, r.PollInterval)
	}
	return context.Cause(ctx)
}

type appWorker struct {
	r       *Reconciler
	id      AppID
	wakeups chan struct{}

	spec      *AppSpec
	interrupt context.CancelFunc

	record       *AppRecord
	unsaved      bool
	startedAt    time.Time
	pullFailedAt time.Time
}

const pullRetryInterval = 10 * time.Second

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
			state, wait = w.troubled(spec, err), w.r.PollInterval
			w.r.Logger.Warn("app not reconciled", "app", spec.AppID, "err", err)
		}
		w.r.report(state)
		if state.Phase == AppRemoved && w.retire(spec) {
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

func (w *appWorker) mustSaveRecord(record *AppRecord) error {
	if err := w.r.records.SaveAppRecord(w.id, record); err != nil {
		return &AppProblem{Code: ProblemNoRecord, Detail: "save: " + err.Error()}
	}
	w.record, w.unsaved = record, false
	return nil
}

func (w *appWorker) saveRecord() {
	err := w.r.records.SaveAppRecord(w.id, w.record)
	if w.unsaved = err != nil; w.unsaved {
		w.r.Logger.Error("app record not saved", "app", w.id, "err", err)
	}
}

func (w *appWorker) begin() (*AppSpec, context.Context, context.CancelFunc) {
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	ctx, cancel := context.WithCancel(w.r.ctx)
	w.interrupt = cancel
	return w.spec, ctx, cancel
}

func (w *appWorker) retire(spec *AppSpec) bool {
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	if w.spec != spec {
		return false
	}
	delete(w.r.workers, w.id)
	return true
}

func (w *appWorker) restartClock() {
	if !w.startedAt.IsZero() {
		w.startedAt = time.Now()
	}
}

func (w *appWorker) troubled(spec *AppSpec, err error) *AppState {
	state := &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppStarting}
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
	if spec.Want != WantRemoved {
		if err := w.loadRecord(); err != nil {
			return nil, 0, err
		}
	}
	found, err := w.r.engine.FindContainers(ctx, spec.AppID)
	if err != nil {
		return nil, 0, fmt.Errorf("find containers: %w", err)
	}
	sortByAge(found)
	switch spec.Want {
	case WantRemoved:
		w.r.report(&AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppRemoving})
		err = w.remove(ctx, spec, found)
		return &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppRemoved}, w.r.ResyncInterval, err
	case WantStopped:
		w.forgetLive()
		err = w.stopAll(ctx, spec, found)
		return &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppStopped}, w.r.ResyncInterval, err
	}
	return w.keepRunning(ctx, spec, found)
}

func (w *appWorker) forgetLive() {
	w.startedAt = time.Time{}
	if w.record.Live.IsZero() && w.record.Problem == nil && w.record.Late == nil {
		return
	}
	w.record.Live, w.record.Problem, w.record.Late = DeploymentID{}, nil, nil
	w.saveRecord()
}

func (w *appWorker) remove(ctx context.Context, spec *AppSpec, found []*Container) error {
	if err := w.stopAll(ctx, spec, found); err != nil {
		return err
	}
	if err := w.deleteAll(ctx, found); err != nil {
		return err
	}
	if err := w.r.engine.DeleteNetworkAndFiles(ctx, spec.AppID); err != nil {
		return fmt.Errorf("delete network and files: %w", err)
	}
	if spec.DeleteVolumes {
		if err := w.r.engine.DeleteVolumes(ctx, spec.AppID); err != nil {
			return fmt.Errorf("delete volumes: %w", err)
		}
	}
	w.record, w.startedAt = &AppRecord{}, time.Time{}
	return w.r.records.DeleteAppRecord(spec.AppID)
}

func (w *appWorker) keepRunning(ctx context.Context, spec *AppSpec, found []*Container) (*AppState, time.Duration, error) {
	r := w.r
	current, others := w.match(spec, found)

	if w.unsaved {
		w.saveRecord()
	}
	failed := w.record.Problem != nil && w.record.Deploying == spec.DeploymentID
	if err := w.rememberDone(spec, current); err != nil && !failed {
		return nil, 0, err
	}
	if failed {
		return w.afterFailure(ctx, spec, current, others)
	}
	settled := w.record.Live == spec.DeploymentID
	if settled {
		w.startedAt = time.Time{}
		if w.record.Late != nil {
			w.record.Late = nil
			w.saveRecord()
		}
	}
	if !settled && w.record.Deploying != spec.DeploymentID {
		if err := w.beginRollout(ctx, spec, others); err != nil {
			return nil, 0, err
		}
		others = slices.DeleteFunc(others, func(c *Container) bool { return c.Status == containerDeleted })
	}

	if w.record.Late != nil {
		if w.startedAt.IsZero() {
			w.startedAt = time.Now()
		}
		if err := w.keepOldBeside(ctx, found); err != nil {
			return nil, 0, err
		}
	}

	err := w.pullMissing(ctx, spec, current, settled)
	if !settled && w.mayPullAgain(err, found) {
		state := &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppPulling, Containers: r.statesOf(spec, current)}
		errors.As(err, &state.Problem)
		return w.sayIfLate(state), pullRetryInterval, nil
	}
	if err == nil {
		if !settled && w.startedAt.IsZero() {
			w.startedAt = time.Now()
			r.report(&AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppStarting, Containers: r.statesOf(spec, current)})
		}
		err = w.startMissing(ctx, spec, current, others)
	}
	var refused *AppProblem
	if err != nil && !errors.As(err, &refused) {
		return nil, 0, err
	}

	if found, err = r.engine.FindContainers(ctx, spec.AppID); err != nil {
		return nil, 0, fmt.Errorf("find containers: %w", err)
	}
	current, others = w.match(spec, found)
	state := &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppStarting, Containers: r.statesOf(spec, current)}

	if refused == nil && allReady(state) {
		if err := w.finish(ctx, spec, others); err != nil {
			return nil, 0, err
		}
		state.Phase = AppRunning
		return state, r.ResyncInterval, nil
	}
	if settled {
		state.Phase = AppDegraded
		if state.Problem = refused; refused == nil {
			state.Problem = problemOf(state, current)
		}
		return state, r.MinUptime, nil
	}
	if refused == nil {
		refused = hopeless(spec, current)
	}
	slow := w.slowContainer(spec, current)
	if refused == nil && slow != nil && hasCrashed(slow) {
		refused = crashOf(slow)
	}
	if waitsForRunOnce(spec, state, current) || slow != nil {
		w.startedAt = time.Now()
	}
	if refused == nil && time.Since(w.startedAt) >= r.StartTimeout {
		refused = &AppProblem{Code: ProblemTimedOut}
		if p := problemOf(state, current); p != nil {
			refused.Container, refused.ExitCode = p.Container, p.ExitCode
		}
	}
	if refused != nil && w.mayBeLate(spec, current, refused) {
		w.startedAt, w.pullFailedAt, refused = time.Now(), time.Time{}, nil
	}
	if refused == nil {
		if w.record.Late != nil {
			return w.sayIfLate(state), r.MinUptime, nil
		}
		return state, r.PollInterval, nil
	}
	w.record.Problem, w.record.Late = refused, nil
	w.saveRecord()
	return w.afterFailure(ctx, spec, current, others)
}

func (w *appWorker) afterFailure(ctx context.Context, spec *AppSpec, current map[string]*Container, others []*Container) (*AppState, time.Duration, error) {
	state := &AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppFailed, Problem: w.record.Problem, Containers: w.r.statesOf(spec, current)}
	var good, bad []*Container
	replacesGood := false
	for _, c := range slices.Concat(slices.Collect(maps.Values(current)), others) {
		if w.isGood(c) {
			good = append(good, c)
			continue
		}
		bad = append(bad, c)
		if current[c.Name] == c && !spec.Container(c.Name).RunOnce {
			replacesGood = true
		}
	}
	if allReady(state) && (len(good) == 0 || !replacesGood) {
		if err := w.goLive(spec); err != nil {
			return nil, 0, err
		}
		state.Phase, state.Problem = AppRunning, nil
		return state, w.r.ResyncInterval, nil
	}
	if len(good) == 0 {
		return state, w.r.ResyncInterval, nil
	}
	if err := w.stopAll(ctx, spec, bad); err != nil {
		return nil, 0, err
	}
	sortByAge(good)
	wait := w.r.ResyncInterval
	for _, c := range good {
		serving := w.r.isServing(c)
		if state.WentBackTo = append(state.WentBackTo, stateOf(c, serving)); !serving {
			wait = w.r.MinUptime
		}
		if c.Status.Up() {
			continue
		}
		if err := w.startGood(ctx, c); err != nil {
			return nil, 0, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(w.record.Good)) {
		if !slices.ContainsFunc(good, func(c *Container) bool { return c.Name == name }) {
			state.WentBackTo = append(state.WentBackTo, ContainerState{Name: name, Status: ContainerWaiting})
		}
	}
	return state, wait, nil
}

func (w *appWorker) mayBeLate(spec *AppSpec, current map[string]*Container, problem *AppProblem) bool {
	slow := w.slowContainer(spec, current)
	switch problem.Code {
	case ProblemPullFailed:
		return slow != nil && !hasCrashed(slow)
	case ProblemTimedOut, ProblemUnhealthy:
	default:
		return false
	}
	if slow != nil {
		return !hasCrashed(slow)
	}
	for i := range spec.Containers {
		x := &spec.Containers[i]
		c := current[x.Name]
		if c == nil || x.RunOnce || w.isGood(c) || !w.r.isLate(c) || !slices.ContainsFunc(w.record.GoodVolumes, x.writes) {
			continue
		}
		if w.record.Late == nil {
			w.record.Late = &LateDeployment{Problem: problem}
		}
		w.record.Late.SlowContainer = c.Name
		w.saveRecord()
		return true
	}
	return false
}

func (w *appWorker) slowContainer(spec *AppSpec, current map[string]*Container) *Container {
	if w.record.Late == nil || w.record.Late.SlowContainer == "" {
		return nil
	}
	c := current[w.record.Late.SlowContainer]
	if c != nil && w.r.isServing(c) {
		w.record.Late.SlowContainer = ""
		w.saveRecord()
		return nil
	}
	return c
}

func (w *appWorker) sayIfLate(state *AppState) *AppState {
	if w.record.Late != nil {
		state.Phase, state.Problem = AppFailed, w.record.Late.Problem
	}
	return state
}

func (w *appWorker) keepOldBeside(ctx context.Context, found []*Container) error {
	for _, old := range found {
		replaced := func(c *Container) bool {
			return c.Status.Up() && (c.Name == old.Name || holdsPortOf(c, old.Ports) || slices.ContainsFunc(c.Volumes, func(v string) bool { return slices.Contains(old.Volumes, v) }))
		}
		if !w.isGood(old) || old.Status.Up() || slices.ContainsFunc(found, replaced) {
			continue
		}
		if err := w.startGood(ctx, old); err != nil {
			return err
		}
		old.Status = ContainerStarting
	}
	return nil
}

func (w *appWorker) startGood(ctx context.Context, c *Container) error {
	err := w.r.engine.StartContainer(ctx, c)
	var refused *AppProblem
	if errors.As(err, &refused) {
		w.r.Logger.Warn("last good version not started", "app", w.id, "container", c.Name, "err", err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("go back to %s: %w", c.Name, err)
	}
	return nil
}

func (r *Reconciler) isLate(c *Container) bool {
	return c.Status.Up() && !hasCrashed(c) && !r.isServing(c)
}

func hasCrashed(c *Container) bool {
	return c.Status == ContainerRestarting || c.Status == ContainerExited || c.Restarts > 0
}

func (w *appWorker) isGood(c *Container) bool { return w.record.Good[c.Name] == c.Hash }

func (w *appWorker) beginRollout(ctx context.Context, spec *AppSpec, others []*Container) error {
	unfinished := slices.DeleteFunc(slices.Clone(others), func(c *Container) bool {
		return w.isGood(c) || w.record.Deploying.IsZero() || c.DeploymentID != w.record.Deploying
	})
	if err := w.stopAll(ctx, spec, unfinished); err != nil {
		return err
	}
	if err := w.deleteAll(ctx, unfinished); err != nil {
		return err
	}
	w.record.Deploying, w.record.Problem, w.record.Late = spec.DeploymentID, nil, nil
	w.startedAt, w.pullFailedAt = time.Time{}, time.Time{}
	w.saveRecord()
	return nil
}

func (w *appWorker) finish(ctx context.Context, spec *AppSpec, others []*Container) error {
	if w.record.Live != spec.DeploymentID {
		if err := w.goLive(spec); err != nil {
			return err
		}
	}
	if err := w.stopAll(ctx, spec, others); err != nil {
		return err
	}
	return w.deleteAll(ctx, slices.DeleteFunc(others, w.madeByFailure))
}

func (w *appWorker) goLive(spec *AppSpec) error {
	record := &AppRecord{Live: spec.DeploymentID, Good: map[string]string{}}
	for i := range spec.Containers {
		c := &spec.Containers[i]
		if c.RunOnce {
			record.Done = append(record.Done, spec.ContainerHash(c))
			continue
		}
		record.Good[c.Name] = spec.ContainerHash(c)
		record.GoodVolumes = append(record.GoodVolumes, c.writableVolumes()...)
	}
	if err := w.mustSaveRecord(record); err != nil {
		return err
	}
	w.startedAt = time.Time{}
	return nil
}

func (w *appWorker) rememberDone(spec *AppSpec, current map[string]*Container) error {
	record := *w.record
	for i := range spec.Containers {
		c := &spec.Containers[i]
		if ran := current[c.Name]; c.RunOnce && ran != nil && endedWell(ran) && !slices.Contains(record.Done, ran.Hash) {
			record.Done = append(slices.Clone(record.Done), ran.Hash)
		}
	}
	if len(record.Done) == len(w.record.Done) {
		return nil
	}
	return w.mustSaveRecord(&record)
}

func (w *appWorker) madeByFailure(c *Container) bool {
	return w.record.Problem != nil && w.record.Deploying == c.DeploymentID
}

func (w *appWorker) pullMissing(ctx context.Context, spec *AppSpec, current map[string]*Container, settled bool) error {
	var images []string
	for _, c := range spec.Containers {
		if current[c.Name] == nil && !slices.Contains(images, c.Image) {
			images = append(images, c.Image)
		}
	}
	if len(images) == 0 {
		return nil
	}
	if !settled && w.startedAt.IsZero() && w.pullFailedAt.IsZero() {
		w.r.report(&AppState{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Phase: AppPulling, Containers: w.r.statesOf(spec, current)})
	}
	return inParallel(images, func(image string) error {
		if err := w.r.engine.PullImage(ctx, image); err != nil {
			return fmt.Errorf("pull %s: %w", image, err)
		}
		return nil
	})
}

func (w *appWorker) mayPullAgain(err error, found []*Container) bool {
	var refused *AppProblem
	if !errors.As(err, &refused) || refused.Code != ProblemPullFailed || w.record.Late == nil && w.goodIsDown(found) {
		w.pullFailedAt = time.Time{}
		return false
	}
	if w.pullFailedAt.IsZero() {
		w.pullFailedAt = time.Now()
	}
	return time.Since(w.pullFailedAt) < w.r.StartTimeout
}

func (w *appWorker) goodIsDown(found []*Container) bool {
	return slices.ContainsFunc(found, func(c *Container) bool { return w.isGood(c) && !c.Status.Up() })
}

func (w *appWorker) startMissing(ctx context.Context, spec *AppSpec, current map[string]*Container, others []*Container) error {
	for i := range spec.Containers {
		c := &spec.Containers[i]
		made := current[c.Name]
		if made != nil && (made.Status.Up() || c.RunOnce && made.Status == ContainerExited) || !dependenciesMet(spec, c, current) {
			continue
		}
		if made == nil {
			var err error
			if made, err = w.r.engine.CreateContainer(ctx, spec, c.Name); err != nil {
				return inContainer(c.Name, fmt.Errorf("create %s: %w", c.Name, err))
			}
			current[c.Name] = made
		}
		if !spec.canOverlap(c) {
			if err := w.stopReplaced(ctx, spec, c, others); err != nil {
				return err
			}
		}
		if err := w.r.engine.StartContainer(ctx, made); err != nil {
			return inContainer(c.Name, fmt.Errorf("start %s: %w", c.Name, err))
		}
		made.Status = ContainerStarting
	}
	return nil
}

func (w *appWorker) stopReplaced(ctx context.Context, spec *AppSpec, c *TemplateContainer, others []*Container) error {
	for _, old := range others {
		staysBeside := old.Name != c.Name && spec.Container(old.Name) != nil
		if !old.Status.Up() || staysBeside && !holdsPortOf(old, spec.PortsOf(c.Name)) && !gaveVolumeTo(spec, old, c) {
			continue
		}
		if err := w.r.engine.StopContainer(ctx, old, w.r.StopTimeout); err != nil {
			return fmt.Errorf("stop %s: %w", old.Name, err)
		}
		old.Status = ContainerExited
	}
	return nil
}

func holdsPortOf(c *Container, wanted []PortSpec) bool {
	return slices.ContainsFunc(c.Ports, func(held PortSpec) bool {
		return slices.ContainsFunc(wanted, func(p PortSpec) bool { return p.HostPort == held.HostPort && p.Protocol == held.Protocol })
	})
}

func gaveVolumeTo(spec *AppSpec, old *Container, c *TemplateContainer) bool {
	return slices.ContainsFunc(old.Volumes, func(volume string) bool {
		return c.writes(volume) && !spec.Container(old.Name).writes(volume)
	})
}

func (w *appWorker) stopAll(ctx context.Context, spec *AppSpec, containers []*Container) error {
	byDepth := map[int][]*Container{}
	deepest := 0
	for _, c := range containers {
		if !c.Status.Up() {
			continue
		}
		depth := dependencyDepth(spec, c.Name, len(spec.Containers))
		byDepth[depth] = append(byDepth[depth], c)
		deepest = max(deepest, depth)
	}
	for depth := deepest; depth >= 0; depth-- {
		err := inParallel(byDepth[depth], func(c *Container) error {
			if err := w.r.engine.StopContainer(ctx, c, w.r.StopTimeout); err != nil {
				return fmt.Errorf("stop %s: %w", c.Name, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *appWorker) deleteAll(ctx context.Context, containers []*Container) error {
	return inParallel(containers, func(c *Container) error {
		if err := w.r.engine.DeleteContainer(ctx, c); err != nil {
			return fmt.Errorf("delete %s: %w", c.Name, err)
		}
		c.Status = containerDeleted
		return nil
	})
}

func dependencyDepth(spec *AppSpec, name string, limit int) int {
	c := spec.Container(name)
	if c == nil || limit == 0 {
		return 0
	}
	depth := 0
	for _, d := range c.DependsOn {
		depth = max(depth, 1+dependencyDepth(spec, d.Container, limit-1))
	}
	return depth
}

func (w *appWorker) match(spec *AppSpec, found []*Container) (current map[string]*Container, others []*Container) {
	current = map[string]*Container{}
	for _, c := range found {
		if x := spec.Container(c.Name); x != nil && current[c.Name] == nil && c.Hash == spec.ContainerHash(x) {
			current[c.Name] = c
			continue
		}
		others = append(others, c)
	}
	assumeDone(spec, current, w.record.Done)
	return current, others
}

func assumeDone(spec *AppSpec, current map[string]*Container, done []string) {
	for i := range spec.Containers {
		c := &spec.Containers[i]
		if hash := spec.ContainerHash(c); c.RunOnce && current[c.Name] == nil && slices.Contains(done, hash) {
			current[c.Name] = &Container{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Name: c.Name, Hash: hash, Status: ContainerExited, ExitCode: new(0)}
		}
	}
}

func dependenciesMet(spec *AppSpec, c *TemplateContainer, current map[string]*Container) bool {
	for _, d := range c.DependsOn {
		x := current[d.Container]
		switch {
		case x == nil:
			return false
		case d.Condition == DependencyCompleted:
			if !endedWell(x) {
				return false
			}
		case d.Condition == DependencyHealthy:
			if x.Status != ContainerHealthy {
				return false
			}
		case !x.Status.Up() && x.Status != ContainerExited:
			return false
		}
	}
	return true
}

func endedWell(c *Container) bool {
	return c.Status == ContainerExited && c.ExitCode != nil && *c.ExitCode == 0
}

func (r *Reconciler) isReady(spec *TemplateContainer, c *Container) bool {
	if spec.RunOnce {
		return endedWell(c)
	}
	return r.isServing(c)
}

func (r *Reconciler) isServing(c *Container) bool {
	return c.Status == ContainerHealthy || c.Status == ContainerRunning && time.Since(c.StartedAt) >= r.MinUptime
}

func (r *Reconciler) statesOf(spec *AppSpec, current map[string]*Container) []ContainerState {
	var states []ContainerState
	for i := range spec.Containers {
		x := &spec.Containers[i]
		c := current[x.Name]
		if c == nil {
			states = append(states, ContainerState{Name: x.Name, Status: ContainerWaiting})
			continue
		}
		states = append(states, stateOf(c, r.isReady(x, c)))
	}
	return states
}

func stateOf(c *Container, ready bool) ContainerState {
	return ContainerState{Name: c.Name, Status: c.Status, Ready: ready, ExitCode: c.ExitCode, Restarts: c.Restarts, StartedAt: c.StartedAt}
}

func allReady(state *AppState) bool {
	return !slices.ContainsFunc(state.Containers, func(c ContainerState) bool { return !c.Ready })
}

func hopeless(spec *AppSpec, current map[string]*Container) *AppProblem {
	for i := range spec.Containers {
		x := &spec.Containers[i]
		c := current[x.Name]
		if c == nil {
			for _, d := range x.DependsOn {
				needed := current[d.Container]
				if needed != nil && d.Condition == DependencyHealthy && needed.Status == ContainerUnhealthy {
					return &AppProblem{Code: ProblemUnhealthy, Container: d.Container}
				}
			}
			continue
		}
		if x.RunOnce && c.Status == ContainerExited && !endedWell(c) {
			return crashOf(c)
		}
	}
	return nil
}

func waitsForRunOnce(spec *AppSpec, state *AppState, current map[string]*Container) bool {
	waits := false
	for _, s := range state.Containers {
		if s.Ready {
			continue
		}
		if !behindRunOnce(spec, s.Name, current, len(spec.Containers)) {
			return false
		}
		waits = true
	}
	return waits
}

func behindRunOnce(spec *AppSpec, name string, current map[string]*Container, limit int) bool {
	c := spec.Container(name)
	if c == nil || limit == 0 {
		return false
	}
	if x := current[name]; x != nil {
		return c.RunOnce && x.Status.Up()
	}
	return slices.ContainsFunc(c.DependsOn, func(d TemplateDependency) bool {
		return behindRunOnce(spec, d.Container, current, limit-1)
	})
}

func problemOf(state *AppState, current map[string]*Container) *AppProblem {
	for _, s := range state.Containers {
		c := current[s.Name]
		if s.Ready || c == nil {
			continue
		}
		switch c.Status {
		case ContainerRestarting, ContainerExited:
			return crashOf(c)
		case ContainerUnhealthy:
			return &AppProblem{Code: ProblemUnhealthy, Container: c.Name}
		}
	}
	return nil
}

func crashOf(c *Container) *AppProblem {
	code := ProblemExited
	if c.OutOfMemory {
		code = ProblemOutOfMemory
	}
	return &AppProblem{Code: code, Container: c.Name, ExitCode: c.ExitCode}
}

func inContainer(name string, err error) error {
	var p *AppProblem
	if !errors.As(err, &p) {
		return err
	}
	located := *p
	located.Container = name
	return &located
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

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
