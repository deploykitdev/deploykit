package deploykit_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

type fakeProxy struct {
	e       *fakeEngine
	proxy   *deploykit.ProxyContainer
	routes  []deploykit.Route
	changes []string

	leavingTakes time.Duration
}

var _ deploykit.ProxyEngine = (*fakeProxy)(nil)

func mustOpenWithProxy(tb testing.TB, e *fakeEngine, p *fakeProxy) (r *deploykit.Reconciler, closeBoth func()) {
	tb.Helper()
	keeper := deploykit.NewProxyKeeper(p)
	if err := keeper.Open(); err != nil {
		tb.Fatal(err)
	}
	r = deploykit.NewReconciler(e, e, e)
	r.Proxy = keeper
	if err := r.Open(); err != nil {
		tb.Fatal(err)
	}
	return r, func() { r.Close(); keeper.Close() }
}

func (p *fakeProxy) FindProxy(context.Context) (*deploykit.ProxyContainer, error) {
	p.e.mu.Lock()
	defer p.e.mu.Unlock()
	if p.e.down {
		return nil, errDown
	}
	if p.proxy == nil {
		return nil, nil
	}
	found := *p.proxy
	found.AppNetworks = slices.Clone(found.AppNetworks)
	return &found, nil
}

func (p *fakeProxy) do(action string, change func()) error {
	p.e.mu.Lock()
	defer p.e.mu.Unlock()
	if err := p.e.do("proxy " + action); err != nil {
		return err
	}
	change()
	return nil
}

func (p *fakeProxy) PullProxy(context.Context) error { return p.do("pull", func() {}) }

func (p *fakeProxy) CreateProxy(context.Context) error {
	return p.do("create", func() { p.proxy = &deploykit.ProxyContainer{ID: "proxy"} })
}

func (p *fakeProxy) StartProxy(context.Context) error {
	return p.do("start", func() { p.proxy.Up, p.proxy.StartedAt = true, time.Now() })
}

func (p *fakeProxy) DeleteProxyButItsCertificates(context.Context) error {
	p.e.mu.Lock()
	exists := p.proxy != nil
	p.e.mu.Unlock()
	if !exists {
		return nil
	}
	return p.do("delete", func() { p.proxy, p.routes = nil, nil })
}

func (p *fakeProxy) JoinAppNetwork(_ context.Context, id deploykit.AppID) error {
	return p.do("join", func() { p.proxy.AppNetworks = append(p.proxy.AppNetworks, id) })
}

func (p *fakeProxy) LeaveAppNetwork(_ context.Context, id deploykit.AppID) error {
	time.Sleep(p.leavingTakes)
	return p.do("leave", func() {
		p.proxy.AppNetworks = slices.DeleteFunc(p.proxy.AppNetworks, func(x deploykit.AppID) bool { return x == id })
	})
}

func (p *fakeProxy) LoadRoutes(_ context.Context, routes []deploykit.Route) error {
	return p.do("load", func() {
		p.routes = slices.Clone(routes)
		for _, r := range routes {
			p.changes = append(p.changes, r.Host+" "+p.imageLocked(r.ContainerID))
		}
	})
}

func (p *fakeProxy) imageLocked(containerID string) string {
	for _, c := range p.e.containers {
		if c.ID == containerID {
			return c.Name + " " + c.spec.Image
		}
	}
	return "nowhere"
}

func (p *fakeProxy) leadsTo(host string) string {
	synctest.Wait()
	p.e.mu.Lock()
	defer p.e.mu.Unlock()
	for _, r := range p.routes {
		if r.Host == host {
			return p.imageLocked(r.ContainerID)
		}
	}
	return "unknown host"
}

func (p *fakeProxy) mustLead(tb testing.TB, host, want string) {
	tb.Helper()
	if got := p.leadsTo(host); got != want {
		tb.Errorf("%s leads to %q, want %q", host, got, want)
	}
}

func (p *fakeProxy) restart() {
	p.e.mu.Lock()
	defer p.e.mu.Unlock()
	if p.proxy != nil {
		p.proxy.StartedAt = time.Now()
	}
}
