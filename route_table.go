package deploykit

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

type AppProxy interface {
	ApplyRoutes(routes []Route) error

	WaitUntilContainerLeft(ctx context.Context, containerID string) (at time.Time, err error)

	WaitUntilNetworkLeft(ctx context.Context, id AppID) error
}

type routeTable struct {
	proxy   AppProxy
	holdFor time.Duration
	logger  *slog.Logger

	mu       sync.Mutex
	awaited  map[AppID]bool
	claims   map[AppID][]routeClaim
	complete bool
	closed   bool
	giveUp   *time.Timer
}

func newRouteTable(proxy AppProxy, holdFor time.Duration, logger *slog.Logger) *routeTable {
	return &routeTable{
		proxy:   proxy,
		holdFor: holdFor,
		logger:  logger,
		awaited: map[AppID]bool{},
		claims:  map[AppID][]routeClaim{},
	}
}

func (t *routeTable) close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.giveUp != nil {
		t.giveUp.Stop()
	}
}

func (t *routeTable) await(ids ...AppID) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range ids {
		if _, hasClaimed := t.claims[id]; !hasClaimed {
			t.awaited[id] = true
		}
	}
}

func (t *routeTable) claim(id AppID, claims []routeClaim) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.awaited, id)
	t.claims[id] = claims
	t.apply()
}

func (t *routeTable) forget(id AppID) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.awaited, id)
	delete(t.claims, id)
}

func (t *routeTable) apply() {
	if t.closed {
		return
	}
	if len(t.awaited) == 0 {
		t.complete = true
	}
	if !t.complete {
		if t.giveUp == nil {
			t.giveUp = time.AfterFunc(t.holdFor, t.stopWaiting)
		}
		return
	}
	if err := t.proxy.ApplyRoutes(t.routes()); err != nil {
		t.logger.Error("routes not applied", "err", err)
	}
}

func (t *routeTable) stopWaiting() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.complete {
		t.logger.Warn("some apps' routes are unknown", "apps", slices.Collect(maps.Keys(t.awaited)))
	}
	t.complete = true
	t.apply()
}

func (t *routeTable) routes() []Route {
	best := map[string]routeClaim{}
	oldestFirst := slices.SortedFunc(maps.Keys(t.claims), func(a, b AppID) int { return cmp.Compare(a.String(), b.String()) })
	for _, id := range oldestFirst {
		for _, c := range t.claims[id] {
			if held, ok := best[c.Host]; !ok || c.answering > held.answering {
				best[c.Host] = c
			}
		}
	}
	var routes []Route
	for _, c := range best {
		routes = append(routes, c.Route)
	}
	slices.SortFunc(routes, func(a, b Route) int { return strings.Compare(a.Host, b.Host) })
	return routes
}
