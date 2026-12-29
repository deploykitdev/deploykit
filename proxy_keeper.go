package deploykit

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"
)

type ProxyKeeper struct {
	CheckInterval time.Duration
	StartInterval time.Duration
	StartTimeout  time.Duration

	Logger *slog.Logger

	engine ProxyEngine

	ctx    context.Context
	cancel context.CancelFunc
	task   sync.WaitGroup

	start  proxyStart
	seenAt time.Time

	mu        sync.Mutex
	told      bool
	routes    []Route
	interrupt context.CancelFunc
	report    *ProxyReport
	news      chan struct{}

	serving      []Route
	servingSince time.Time
	mayServe     []Route
	leftAt       map[string]time.Time
	networks     []AppID
	changed      chan struct{}
}

type proxyStart struct {
	containerID string
	at          time.Time
}

var _ AppProxy = (*ProxyKeeper)(nil)

func NewProxyKeeper(engine ProxyEngine) *ProxyKeeper {
	return &ProxyKeeper{
		CheckInterval: 5 * time.Second,
		StartInterval: 500 * time.Millisecond,
		StartTimeout:  30 * time.Second,
		Logger:        slog.New(slog.DiscardHandler),
		engine:        engine,
		news:          make(chan struct{}),
		leftAt:        map[string]time.Time{},
		changed:       make(chan struct{}),
	}
}

func (k *ProxyKeeper) Open() error {
	if k.cancel != nil {
		return errors.New("proxy keeper: already opened")
	}
	k.ctx, k.cancel = context.WithCancel(context.Background())
	k.task.Go(k.run)
	return nil
}

func (k *ProxyKeeper) Close() error {
	if k.cancel == nil {
		return nil
	}
	k.cancel()
	k.task.Wait()
	return nil
}

func (k *ProxyKeeper) ApplyRoutes(routes []Route) error {
	sorted, err := sortRoutes(routes)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.told && slices.Equal(k.routes, sorted) {
		return nil
	}
	k.told, k.routes = true, sorted
	if k.interrupt != nil {
		k.interrupt()
	}
	return nil
}

func (k *ProxyKeeper) WatchProxy(ctx context.Context, report func(*ProxyReport) error) error {
	for {
		k.mu.Lock()
		latest, news := k.report, k.news
		k.mu.Unlock()
		if latest != nil {
			if err := report(latest); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-news:
		}
	}
}

func (k *ProxyKeeper) run() {
	for k.ctx.Err() == nil {
		ctx, told, routes := k.begin()
		wait := k.CheckInterval
		if told {
			wait = k.keep(ctx, routes)
		}
		pause(ctx, wait)
	}
}

func (k *ProxyKeeper) begin() (untilOtherRoutes context.Context, told bool, routes []Route) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.interrupt != nil {
		k.interrupt()
	}
	untilOtherRoutes, k.interrupt = context.WithCancel(k.ctx)
	return untilOtherRoutes, k.told, k.routes
}

var errProxyStarting = errors.New("the proxy is starting")

func (k *ProxyKeeper) keep(ctx context.Context, routes []Route) (wait time.Duration) {
	err := k.keepProxy(ctx, routes)
	if ctx.Err() != nil {
		return 0
	}
	report := &ProxyReport{Serving: k.serving}
	if errors.Is(err, errProxyStarting) {
		k.publish(report)
		return k.StartInterval
	}
	if err != nil && !errors.As(err, &report.Problem) {
		report.Problem = &AppProblem{Code: ProblemNoEngine, Detail: err.Error()}
	}
	k.publish(report)
	return k.CheckInterval
}

func (k *ProxyKeeper) publish(report *ProxyReport) {
	k.mu.Lock()
	defer k.mu.Unlock()
	last := k.report
	if reflect.DeepEqual(last, report) {
		return
	}
	if report.Problem != nil && (last == nil || last.Problem == nil || last.Problem.Code != report.Problem.Code) {
		k.Logger.Warn("proxy not kept", "err", report.Problem)
	}
	k.report = report
	close(k.news)
	k.news = make(chan struct{})
}

func (k *ProxyKeeper) keepProxy(ctx context.Context, routes []Route) error {
	if len(routes) == 0 {
		if err := k.engine.DeleteProxyButItsCertificates(ctx); err != nil {
			k.serves(unknownRoutes)
			k.isIn(unknownNetworks)
			return err
		}
		k.serves([]Route{})
		k.isIn([]AppID{})
		return nil
	}
	outdated, err := k.serve(ctx, routes)
	if !outdated {
		return err
	}
	if pullErr := k.engine.PullProxy(ctx); pullErr != nil {
		return errors.Join(err, pullErr)
	}
	if err := k.engine.DeleteProxyButItsCertificates(ctx); err != nil {
		return err
	}
	_, err = k.serve(ctx, routes)
	return err
}

func (k *ProxyKeeper) serve(ctx context.Context, routes []Route) (outdated bool, err error) {
	proxy, err := k.findOrCreate(ctx)
	if err != nil {
		return false, err
	}
	wanted := map[AppID]bool{}
	for _, r := range routes {
		if r.LeadsNowhere() {
			continue
		}
		if !wanted[r.AppID] && !slices.Contains(proxy.AppNetworks, r.AppID) {
			k.isIn(unknownNetworks)
			if err := k.engine.JoinAppNetwork(ctx, r.AppID); err != nil {
				return proxy.Outdated, err
			}
		}
		wanted[r.AppID] = true
	}
	if !proxy.Up {
		if err := k.leave(ctx, proxy, wanted); err != nil {
			return proxy.Outdated, err
		}
		k.serves(unknownRoutes)
		if err := k.startOrDelete(ctx); err != nil {
			return proxy.Outdated, err
		}
		if proxy, err = k.engine.FindProxy(ctx); err != nil {
			return false, err
		}
		if proxy == nil {
			return false, errProxyStarting
		}
	}
	if err := k.load(ctx, proxy, routes); err != nil {
		return proxy.Outdated, err
	}
	return proxy.Outdated, k.leave(ctx, proxy, wanted)
}

func (k *ProxyKeeper) leave(ctx context.Context, proxy *ProxyContainer, wanted map[AppID]bool) error {
	k.isIn(unknownNetworks)
	for _, id := range proxy.AppNetworks {
		if wanted[id] {
			continue
		}
		if err := k.engine.LeaveAppNetwork(ctx, id); err != nil {
			return err
		}
	}
	k.isIn(slices.AppendSeq([]AppID{}, maps.Keys(wanted)))
	return nil
}

func (k *ProxyKeeper) findOrCreate(ctx context.Context) (*ProxyContainer, error) {
	found, err := k.engine.FindProxy(ctx)
	if err != nil || found != nil {
		return found, err
	}
	k.serves([]Route{})
	if err := k.engine.PullProxy(ctx); err != nil {
		return nil, err
	}
	if err := k.engine.CreateProxy(ctx); err != nil {
		return nil, err
	}
	found, err = k.engine.FindProxy(ctx)
	if err == nil && found == nil {
		return nil, errProxyStarting
	}
	return found, err
}

func (k *ProxyKeeper) startOrDelete(ctx context.Context) error {
	err := k.engine.StartProxy(ctx)
	var refused *AppProblem
	if errors.As(err, &refused) {
		k.serves([]Route{})
	}
	anotherOneMayStart := refused != nil && refused.Code != ProblemPortTaken
	if anotherOneMayStart {
		return errors.Join(err, k.engine.DeleteProxyButItsCertificates(ctx))
	}
	return err
}

func (k *ProxyKeeper) load(ctx context.Context, proxy *ProxyContainer, routes []Route) error {
	if start := (proxyStart{proxy.ID, proxy.StartedAt}); start != k.start {
		k.start, k.seenAt = start, time.Now()
		k.serves(unknownRoutes)
	}
	unsettled := k.mayServe
	if unsettled == nil && slices.Equal(k.serving, routes) {
		return nil
	}
	if err := k.beginLoading(ctx, routes); err != nil {
		return err
	}
	err := k.engine.LoadRoutes(ctx, routes)
	var refused *AppProblem
	if errors.As(err, &refused) {
		k.setMayServe(unsettled)
		if k.serving == nil && time.Since(k.seenAt) < k.StartTimeout {
			return errProxyStarting
		}
	}
	if err != nil {
		return err
	}
	k.serves(routes)
	return nil
}

var (
	unknownRoutes   []Route
	unknownNetworks []AppID
)

const drainedLongAgo = time.Minute

func (k *ProxyKeeper) beginLoading(ctx context.Context, routes []Route) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	k.mayServe = slices.Concat(k.mayServe, routes)
	return nil
}

func (k *ProxyKeeper) setMayServe(routes []Route) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.mayServe = routes
	k.signal()
}

func (k *ProxyKeeper) serves(routes []Route) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := time.Now()
	if k.serving == nil && routes != nil {
		k.servingSince = now
	}
	for _, old := range slices.Concat(k.serving, k.mayServe) {
		if !leadsTo(routes, old.ContainerID) {
			k.leftAt[old.ContainerID] = now
		}
	}
	maps.DeleteFunc(k.leftAt, func(containerID string, at time.Time) bool {
		return leadsTo(routes, containerID) || now.Sub(at) > drainedLongAgo
	})
	k.serving, k.mayServe = routes, nil
	k.signal()
}

func (k *ProxyKeeper) isIn(networks []AppID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.networks = networks
	k.signal()
}

func (k *ProxyKeeper) signal() {
	close(k.changed)
	k.changed = make(chan struct{})
}

func leadsTo(routes []Route, containerID string) bool {
	return slices.ContainsFunc(routes, func(r Route) bool { return r.ContainerID == containerID })
}

func (k *ProxyKeeper) WaitUntilContainerLeft(ctx context.Context, containerID string) (at time.Time, err error) {
	err = k.waitUntil(ctx, func() bool {
		if k.serving == nil || leadsTo(slices.Concat(k.serving, k.mayServe, k.routes), containerID) {
			return false
		}
		var seen bool
		if at, seen = k.leftAt[containerID]; !seen {
			at = k.servingSince
		}
		return true
	})
	return at, err
}

func (k *ProxyKeeper) WaitUntilNetworkLeft(ctx context.Context, id AppID) error {
	return k.waitUntil(ctx, func() bool { return k.networks != nil && !slices.Contains(k.networks, id) })
}

func (k *ProxyKeeper) waitUntil(ctx context.Context, isSo func() bool) error {
	for {
		k.mu.Lock()
		done, changed := isSo(), k.changed
		k.mu.Unlock()
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}
