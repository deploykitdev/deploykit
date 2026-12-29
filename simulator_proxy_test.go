package deploykit_test

import (
	"context"
	"slices"
	"time"

	"github.com/deploykitdev/deploykit"
)

const (
	caddyListensAfter = 2 * time.Second

	findProxyOffTheBeatOfApps = time.Millisecond + 137*time.Microsecond
)

type simProxy struct {
	made     int
	id       string
	up       bool
	started  time.Time
	networks []deploykit.AppID
	routes   []deploykit.Route
	leftAt   map[string]time.Time

	troubledAt time.Time
}

func (p *simProxy) leadsTo(containerID string) bool {
	return slices.ContainsFunc(p.routes, func(r deploykit.Route) bool { return r.ContainerID == containerID })
}

func (p *simProxy) exists() bool { return p.id != "" }

var _ deploykit.ProxyEngine = (*simAgent)(nil)

func (a *simAgent) callProxy(ctx context.Context, action string, effect func(*simProxy) error) error {
	err := a.call(ctx, action, 500*time.Millisecond, func() error { return effect(&a.server.proxy) })
	if err != nil {
		a.server.mu.Lock()
		defer a.server.mu.Unlock()
		a.server.proxy.troubledAt = time.Now()
	}
	return err
}

func (a *simAgent) FindProxy(ctx context.Context) (*deploykit.ProxyContainer, error) {
	time.Sleep(findProxyOffTheBeatOfApps)
	s := a.server
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.dead || s.dockerAway {
		s.proxy.troubledAt = time.Now()
		return nil, errDown
	}
	p := &s.proxy
	if !p.exists() || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return &deploykit.ProxyContainer{ID: p.id, StartedAt: p.started, Up: p.up, AppNetworks: slices.Clone(p.networks)}, nil
}

func (a *simAgent) PullProxy(ctx context.Context) error { return a.PullImage(ctx, "caddy") }

func (a *simAgent) CreateProxy(ctx context.Context) error {
	return a.callProxy(ctx, "create the proxy", func(p *simProxy) error {
		if !p.exists() {
			p.made++
			p.id = simCall("proxy", p.made)
		}
		return nil
	})
}

func (a *simAgent) StartProxy(ctx context.Context) error {
	return a.callProxy(ctx, "start the proxy", func(p *simProxy) error {
		if !p.exists() {
			return &deploykit.AppProblem{Code: deploykit.ProblemContainerGone}
		}
		if !p.up {
			p.up, p.started = true, time.Now()
		}
		return nil
	})
}

func (a *simAgent) DeleteProxyButItsCertificates(ctx context.Context) error {
	a.server.mu.Lock()
	exists := a.server.proxy.exists()
	a.server.mu.Unlock()
	if !exists {
		return nil
	}
	return a.callProxy(ctx, "delete the proxy", func(p *simProxy) error {
		p.id, p.up, p.networks, p.routes = "", false, nil, nil
		return nil
	})
}

func (a *simAgent) JoinAppNetwork(ctx context.Context, id deploykit.AppID) error {
	return a.callProxy(ctx, "join the app's network", func(p *simProxy) error {
		if !slices.Contains(p.networks, id) {
			p.networks = append(p.networks, id)
		}
		return nil
	})
}

func (a *simAgent) LeaveAppNetwork(ctx context.Context, id deploykit.AppID) error {
	return a.callProxy(ctx, "leave the app's network", func(p *simProxy) error {
		p.networks = slices.DeleteFunc(p.networks, func(x deploykit.AppID) bool { return x == id })
		return nil
	})
}

func (a *simAgent) LoadRoutes(ctx context.Context, routes []deploykit.Route) error {
	return a.callProxy(ctx, "load routes", func(p *simProxy) error {
		if !p.up || time.Since(p.started) < caddyListensAfter {
			return &deploykit.AppProblem{Code: deploykit.ProblemRefused, Detail: "connection refused"}
		}
		old := p.routes
		p.routes = slices.Clone(routes)
		for _, r := range old {
			if !p.leadsTo(r.ContainerID) {
				p.leftAt[r.ContainerID] = time.Now()
			}
		}
		a.server.sayLocked("%s leads to %q", shopHost, routes[0].ContainerID)
		a.server.rules.onRoute(a.server)
		return nil
	})
}
