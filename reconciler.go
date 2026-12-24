package deploykit

import (
	"context"
	"errors"
	"log/slog"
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

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
