package deploykit

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Route struct {
	Host        string
	AppID       AppID
	ContainerID string
	Port        int
}

func (r Route) LeadsNowhere() bool { return r.ContainerID == "" }

func (r Route) validate() error {
	switch {
	case !isHostname(r.Host):
		return fmt.Errorf("route: %q is no hostname", r.Host)
	case r.AppID.IsZero():
		return fmt.Errorf("route %s: belongs to no app", r.Host)
	case r.LeadsNowhere():
		if r.Port != 0 {
			return fmt.Errorf("route %s: a port and no container", r.Host)
		}
	case r.Port < 1 || r.Port > maxPort:
		return fmt.Errorf("route %s: %d is no port", r.Host, r.Port)
	}
	return nil
}

func sortRoutes(routes []Route) ([]Route, error) {
	sorted := slices.SortedFunc(slices.Values(routes), func(a, b Route) int { return strings.Compare(a.Host, b.Host) })
	for i, r := range sorted {
		if err := r.validate(); err != nil {
			return nil, err
		}
		if i > 0 && sorted[i-1].Host == r.Host {
			return nil, fmt.Errorf("route %s: leads to two places", r.Host)
		}
	}
	return sorted, nil
}

type ProxyReport struct {
	Serving []Route
	Problem *AppProblem
}

type ProxyEngine interface {
	FindProxy(ctx context.Context) (*ProxyContainer, error)

	PullProxy(ctx context.Context) error

	CreateProxy(ctx context.Context) error

	StartProxy(ctx context.Context) error

	DeleteProxyButItsCertificates(ctx context.Context) error

	JoinAppNetwork(ctx context.Context, id AppID) error

	LeaveAppNetwork(ctx context.Context, id AppID) error

	LoadRoutes(ctx context.Context, routes []Route) error
}

type ProxyContainer struct {
	ID          string
	StartedAt   time.Time
	Up          bool
	Outdated    bool
	AppNetworks []AppID
}
