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

type ProxyKeeper struct {
	CheckInterval time.Duration
	StartInterval time.Duration
	StartTimeout  time.Duration

	Logger *slog.Logger

	engine ProxyEngine

	ctx    context.Context
	cancel context.CancelFunc
	task   sync.WaitGroup

	start   proxyStart
	seenAt  time.Time
	serving []Route

	mu        sync.Mutex
	told      bool
	routes    []Route
	interrupt context.CancelFunc
	report    *ProxyReport
	news      chan struct{}
}

type proxyStart struct {
	containerID string
	at          time.Time
}

func NewProxyKeeper(engine ProxyEngine) *ProxyKeeper {
	return &ProxyKeeper{
		CheckInterval: 15 * time.Second,
		StartInterval: 500 * time.Millisecond,
		StartTimeout:  30 * time.Second,
		Logger:        slog.New(slog.DiscardHandler),
		engine:        engine,
		news:          make(chan struct{}),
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
		k.serving = nil
		return k.engine.DeleteProxyButItsCertificates(ctx)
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
		if !wanted[r.AppID] && !slices.Contains(proxy.AppNetworks, r.AppID) {
			if err := k.engine.JoinAppNetwork(ctx, r.AppID); err != nil {
				return proxy.Outdated, err
			}
		}
		wanted[r.AppID] = true
	}
	if !proxy.Up {
		k.serving = nil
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
	for _, id := range proxy.AppNetworks {
		if !wanted[id] {
			if err := k.engine.LeaveAppNetwork(ctx, id); err != nil {
				return proxy.Outdated, err
			}
		}
	}
	return proxy.Outdated, nil
}

func (k *ProxyKeeper) findOrCreate(ctx context.Context) (*ProxyContainer, error) {
	found, err := k.engine.FindProxy(ctx)
	if err != nil || found != nil {
		return found, err
	}
	k.serving = nil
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
	anotherOneMayStart := errors.As(err, &refused) && refused.Code != ProblemPortTaken
	if anotherOneMayStart {
		return errors.Join(err, k.engine.DeleteProxyButItsCertificates(ctx))
	}
	return err
}

func (k *ProxyKeeper) load(ctx context.Context, proxy *ProxyContainer, routes []Route) error {
	if start := (proxyStart{proxy.ID, proxy.StartedAt}); start != k.start {
		k.start, k.seenAt, k.serving = start, time.Now(), nil
	}
	if slices.Equal(k.serving, routes) {
		return nil
	}
	err := k.engine.LoadRoutes(ctx, routes)
	var refused *AppProblem
	if errors.As(err, &refused) && k.serving == nil && time.Since(k.seenAt) < k.StartTimeout {
		return errProxyStarting
	}
	if err != nil {
		return err
	}
	k.serving = routes
	return nil
}
