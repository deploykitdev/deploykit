package deploykit

import (
	"context"
	"fmt"
	"slices"
	"time"
)

type DomainSpec struct {
	Host      string `json:"host"`
	Container string `json:"container"`
	Port      int    `json:"port"`
}

func (a *AppSpec) validateDomains() error {
	seen := map[string]bool{}
	for _, d := range a.Domains {
		switch {
		case !isHostname(d.Host):
			return fmt.Errorf("app spec: domain %q is no hostname", d.Host)
		case seen[d.Host]:
			return fmt.Errorf("app spec: domain %s leads to two places", d.Host)
		case a.Container(d.Container) == nil:
			return fmt.Errorf("app spec: domain %s: no container %q", d.Host, d.Container)
		case d.Port < 1 || d.Port > maxPort:
			return fmt.Errorf("app spec: domain %s: %d is no port", d.Host, d.Port)
		}
		seen[d.Host] = true
	}
	return nil
}

func domainOf(domains []DomainSpec, host string) *DomainSpec {
	i := slices.IndexFunc(domains, func(d DomainSpec) bool { return d.Host == host })
	if i < 0 {
		return nil
	}
	return &domains[i]
}

type answering int

const (
	answersNothing answering = iota
	answersMaybe
	answersSoon
	answersNow
)

type routeClaim struct {
	Route
	answering answering
}

func claimsWithoutContainers(id AppID, domains ...[]DomainSpec) []routeClaim {
	var claims []routeClaim
	for _, d := range slices.Concat(domains...) {
		if !slices.ContainsFunc(claims, func(c routeClaim) bool { return c.Host == d.Host }) {
			claims = append(claims, routeClaim{Route: Route{Host: d.Host, AppID: id}})
		}
	}
	return claims
}

func (v *appView) routeClaims(record *AppRecord, leaving map[string]bool) []routeClaim {
	claims := claimsWithoutContainers(v.spec.AppID, v.spec.Domains, record.GoodDomains)
	containers := v.all()
	sortByAge(containers)
	for i := range claims {
		claim := &claims[i]
		bestRank := 0
		for _, c := range containers {
			d := domainServedBy(c, v.spec, record, claim.Host)
			if d == nil || leaving[c.ID] || !c.Status.Up() {
				continue
			}
			answering := v.answeringOf(c)
			rank := v.routeRank(c, record, answering)
			if answering > claim.answering || answering == claim.answering && rank >= bestRank {
				claim.ContainerID, claim.Port = c.ID, d.Port
				claim.answering, bestRank = answering, rank
			}
		}
	}
	return claims
}

func domainServedBy(c *Container, spec *AppSpec, record *AppRecord, host string) *DomainSpec {
	d := domainOf(spec.Domains, host)
	if good := domainOf(record.GoodDomains, host); good != nil && (d == nil || record.isGood(c)) {
		d = good
	}
	if d == nil || d.Container != c.Name {
		return nil
	}
	return d
}

func (v *appView) answeringOf(c *Container) answering {
	switch {
	case v.isServing(c):
		return answersNow
	case c.Status == ContainerRunning:
		return answersSoon
	}
	return answersMaybe
}

func (v *appView) routeRank(c *Container, record *AppRecord, answering answering) int {
	const olderVersion, newVersion, lastGoodVersion, newVersionThatWorks = 0, 1, 2, 3
	isNew := v.current[c.Name] == c
	switch {
	case isNew && answering == answersNow:
		return newVersionThatWorks
	case record.isGood(c):
		return lastGoodVersion
	case isNew:
		return newVersion
	}
	return olderVersion
}

func (w *appWorker) claimRoutes(v *appView, record *AppRecord) {
	if w.r.routes == nil {
		return
	}
	w.seen, w.leaving = v, map[string]bool{}
	w.r.routes.claim(w.id, v.routeClaims(record, w.leaving))
}

func (w *appWorker) claimRoutesWithoutRecord(ctx context.Context, spec *AppSpec) {
	if w.r.routes == nil {
		return
	}
	if found, err := w.findContainers(ctx); err == nil {
		unknown := &AppRecord{}
		w.claimRoutes(newAppView(spec, found, unknown, w.r.MinUptime), unknown)
	}
}

func (w *appWorker) leaveNetwork(ctx context.Context) error {
	if w.r.routes == nil {
		return nil
	}
	waiting, cancel := context.WithTimeout(ctx, w.r.LeaveTimeout)
	defer cancel()
	w.r.Proxy.WaitUntilNetworkLeft(waiting, w.id)
	return ctx.Err()
}

func (w *appWorker) claimNoContainer(domains ...[]DomainSpec) {
	if w.r.routes == nil {
		return
	}
	w.seen = nil
	w.r.routes.claim(w.id, claimsWithoutContainers(w.id, domains...))
}

func (w *appWorker) leaveRoutes(ctx context.Context, leaving []*Container) error {
	if w.r.routes == nil {
		return nil
	}
	if w.seen != nil {
		leaving = slices.DeleteFunc(slices.Clone(leaving), func(c *Container) bool { return !w.hasDomain(c) })
	}
	if len(leaving) == 0 {
		return nil
	}
	var claims []routeClaim
	if w.seen != nil {
		for _, c := range leaving {
			w.leaving[c.ID] = true
		}
		claims = w.seen.routeClaims(w.record, w.leaving)
		w.r.routes.claim(w.id, claims)
	}
	return inParallel(leaving, func(c *Container) error {
		waiting, cancel := context.WithTimeout(ctx, w.r.LeaveTimeout)
		defer cancel()
		left, err := w.r.Proxy.WaitUntilContainerLeft(waiting, c.ID)
		if err == nil && w.hasSuccessor(c, claims) {
			pause(ctx, time.Until(left.Add(w.r.DrainTime)))
		}
		return ctx.Err()
	})
}

func (w *appWorker) hasDomain(c *Container) bool {
	return slices.ContainsFunc(slices.Concat(w.seen.spec.Domains, w.record.GoodDomains), func(d DomainSpec) bool { return d.Container == c.Name })
}

func (w *appWorker) hasSuccessor(c *Container, claims []routeClaim) bool {
	return slices.ContainsFunc(claims, func(claim routeClaim) bool {
		return claim.answering == answersNow && slices.ContainsFunc(w.seen.all(), func(x *Container) bool {
			return x.ID == claim.ContainerID && x.Name == c.Name
		})
	})
}
