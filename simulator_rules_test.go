package deploykit_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

type simRule string

const (
	ruleOneWriterPerVolume      simRule = "two containers never write to one volume"
	ruleVolumesKept             simRule = "volumes are deleted only when asked"
	ruleRunOnceRunsOnce         simRule = "a run-once container never runs twice"
	ruleFailedIsNotRetried      simRule = "a failed deployment is not tried again"
	ruleWayBackKept             simRule = "the last good version is not deleted"
	ruleGoodVersionRuns         simRule = "a good version ends up running"
	ruleBadVersionFails         simRule = "a bad version ends up failed"
	ruleFailureGoesBack         simRule = "a failed deployment goes back to the last good version"
	ruleStoppedRunsNothing      simRule = "a stopped app runs nothing"
	ruleReportMatchesContainers simRule = "the report matches the containers"
	ruleSettles                 simRule = "the engine settles"
	ruleLeavesRoutesFirst       simRule = "a container leaves the routes before it is stopped"
	ruleFinishesRequests        simRule = "a replaced container gets time to finish its requests"
	ruleRouteLeadsToAnswer      simRule = "a route never leaves the last good version for one that doesn't work"
	ruleRouteEndsRight          simRule = "the route ends up where it belongs"
)

type simException string

const (
	exceptMigrationCutShort   simException = "a stop or a reboot during a migration fails it"
	exceptPrunedBeforeSeen    simException = "a migration pruned before the engine knew how it went fails its deployment"
	exceptGoodPruned          simException = "a prune takes the way back with it"
	exceptLateLeftRunning     simException = "a slow version on a volume it took over is left running"
	exceptFailureNotOnRecord  simException = "a failure that could not be saved is forgotten in a crash"
	exceptBadLeftWithoutAGood simException = "a bad version with nothing to go back to is left running"
	exceptProxyCannotConfirm  simException = "a proxy in trouble keeps no container from being stopped"
)

const (
	looksUntilKnown = 2

	proxyInTroubleFor = 75 * time.Second
	drainTime         = 10 * time.Second
)

type brokenRule struct {
	rule   simRule
	detail string
}

type simRules struct {
	deployment deploykit.DeploymentID
	want       deploykit.AppWant
	names      map[deploykit.DeploymentID]string

	unsaved    bool
	failed     map[deploykit.DeploymentID]bool
	begun      map[string]bool
	unanswered map[string]bool
	finished   map[string]bool
	shown      map[string]int
	pruned     map[string]bool

	cutShort map[deploykit.DeploymentID]bool

	broken   []brokenRule
	excepted map[simException]bool
}

func newSimRules() *simRules {
	return &simRules{
		names:      map[deploykit.DeploymentID]string{},
		begun:      map[string]bool{},
		unanswered: map[string]bool{},
		failed:     map[deploykit.DeploymentID]bool{},
		shown:      map[string]int{},
		finished:   map[string]bool{},
		pruned:     map[string]bool{},
		cutShort:   map[deploykit.DeploymentID]bool{},
		excepted:   map[simException]bool{},
	}
}

func (r *simRules) breaks(s *simServer, rule simRule, format string, args ...any) {
	b := brokenRule{rule, fmt.Sprintf(format, args...)}
	r.broken = append(r.broken, b)
	s.sayLocked("BROKEN: %s: %s", b.rule, b.detail)
}

func (r *simRules) broke(rule simRule) bool {
	return slices.ContainsFunc(r.broken, func(b brokenRule) bool { return b.rule == rule })
}

func (r *simRules) describe(record *deploykit.AppRecord) string {
	said := []string{"live " + r.names[record.Live], "attempt " + r.names[record.Attempt]}
	if record.Problem != nil {
		said = append(said, "failed "+record.Problem.Error())
	}
	if record.Late != nil {
		said = append(said, "late "+record.Late.Problem.Error()+", slow "+record.Late.SlowContainer)
	}
	return strings.Join(append(said, fmt.Sprint(len(record.Begun), " begun"), fmt.Sprint(len(record.Done), " done")), ", ")
}

func saved(s *simServer) *deploykit.AppRecord {
	if record := s.savedLocked(); record != nil {
		return record
	}
	return &deploykit.AppRecord{}
}

func isGood(record *deploykit.AppRecord, c *simContainer) bool { return record.Good[c.Name] == c.Hash }

func (r *simRules) onCreate(c *simContainer) { delete(r.pruned, c.Hash) }

func (r *simRules) onStart(s *simServer, c *simContainer) {
	for _, other := range s.upLocked() {
		if other != c && slices.ContainsFunc(c.Volumes, func(v string) bool { return slices.Contains(other.Volumes, v) }) {
			r.breaks(s, ruleOneWriterPerVolume, "%s and %s write to %v", other, c, c.Volumes)
		}
	}
	if c.spec.RunOnce && r.begun[c.Hash] {
		r.breaks(s, ruleRunOnceRunsOnce, "%s started", c)
	}
	r.begun[c.Hash] = true
}

func (r *simRules) checkNotRetried(s *simServer, c *simContainer, deployment deploykit.DeploymentID) {
	record := saved(s)
	onRecord := record.Attempt == deployment && record.Problem != nil
	if (onRecord || r.failed[deployment]) && record.Late == nil && !r.unsaved && !isGood(record, c) {
		r.breaks(s, ruleFailedIsNotRetried, "%s for %s", c, r.names[deployment])
	}
}

func (r *simRules) onStartUnanswered(c *deploykit.Container) { r.unanswered[c.Hash] = true }

func (r *simRules) onEnd(c *simContainer) {
	if c.spec.RunOnce && *c.ExitCode == 0 {
		r.finished[c.Hash] = true
	}
}

func (r *simRules) onShown(found []*deploykit.Container) {
	for _, c := range found {
		if r.finished[c.Hash] && r.want == deploykit.WantRunning {
			r.shown[c.Hash]++
		}
	}
}

func (r *simRules) onSave(s *simServer, saved bool) {
	if !saved && !r.unsaved {
		s.sayLocked("saving the record fails")
	}
	r.unsaved = !saved
}

func (r *simRules) onCutShort(c *simContainer) {
	if c.spec.RunOnce {
		r.cutShort[c.DeploymentID] = true
	}
}

func (r *simRules) onPrune(c *simContainer) {
	r.pruned[c.Hash] = true
}

func (r *simRules) onDelete(s *simServer, c *simContainer) {
	if isGood(saved(s), c) && r.want != deploykit.WantRemoved {
		r.breaks(s, ruleWayBackKept, "%s was deleted", c)
	}
}

func (r *simRules) onStop(s *simServer, c *simContainer) {
	if c.Name != "web" {
		return
	}
	rule, wrong := ruleLeavesRoutesFirst, s.proxy.up && s.proxy.leadsTo(c.ID)
	if left, seen := s.proxy.leftAt[c.ID]; !wrong && seen && s.routeAnswersLocked() && time.Since(left) < drainTime {
		rule, wrong = ruleFinishesRequests, true
	}
	switch {
	case !wrong:
	case time.Since(s.proxy.troubledAt) < proxyInTroubleFor:
		r.excepted[exceptProxyCannotConfirm] = true
	default:
		r.breaks(s, rule, "%s is stopped", c)
	}
}

func (s *simServer) routeAnswersLocked() bool {
	return slices.ContainsFunc(s.upLocked(), func(c *simContainer) bool { return c.Status == deploykit.ContainerHealthy && s.proxy.leadsTo(c.ID) })
}

func (r *simRules) onRoute(s *simServer) {
	hasToStopFirst := !s.scenario.stateless
	if hasToStopFirst || s.routeAnswersLocked() || r.want != deploykit.WantRunning || time.Since(s.proxy.troubledAt) < proxyInTroubleFor {
		return
	}
	record := saved(s)
	for _, c := range s.upLocked() {
		if c.Name == "web" && isGood(record, c) && c.Status == deploykit.ContainerHealthy && time.Since(c.StartedAt) > proxyInTroubleFor {
			r.breaks(s, ruleRouteLeadsToAnswer, "%s answers, and the route leads to %q", c, s.proxy.routes[0].ContainerID)
		}
	}
}

func (r *simRules) checkRoute(s *simServer) {
	record := saved(s)
	const nothing, up, healthy, wentBackTo = 0, 1, 2, 3
	want, best := "", nothing
	for _, c := range s.upLocked() {
		fitness := up
		switch {
		case c.Name != "web":
			continue
		case record.Problem != nil && isGood(record, c):
			fitness = wentBackTo
		case c.Status == deploykit.ContainerHealthy:
			fitness = healthy
		}
		if fitness >= best {
			want, best = c.ID, fitness
		}
	}
	if !s.proxy.up || len(s.proxy.routes) != 1 || s.proxy.routes[0].Host != shopHost || s.proxy.routes[0].ContainerID != want {
		r.breaks(s, ruleRouteEndsRight, "up=%t %v, want %q", s.proxy.up, s.proxy.routes, want)
	}
}

func (r *simRules) onDeleteVolumes(s *simServer) {
	r.breaks(s, ruleVolumesKept, "nobody asked")
}

func (r *simRules) onReport(s *simServer, state *deploykit.AppState) {
	if state.Phase == deploykit.AppFailed && saved(s).Late == nil {
		r.failed[state.DeploymentID] = true
	}
}

func (r *simRules) onAgentCrash() {
	if r.unsaved {
		clear(r.shown)
	}
	if r.unsaved && len(r.failed) > 0 {
		r.excepted[exceptFailureNotOnRecord] = true
		clear(r.failed)
	}
	r.unsaved = false
}

func (r *simRules) onPersonStartsOrStops() { clear(r.failed) }

func (r *simRules) atEnd(s *simServer, app *deploykit.AppSpec, state *deploykit.AppState, changesInQuietHour int) {
	if changesInQuietHour > 0 {
		r.breaks(s, ruleSettles, "%d changes in a quiet hour", changesInQuietHour)
	}
	r.checkRoute(s)
	if app.Want == deploykit.WantStopped {
		if up := s.upLocked(); len(up) > 0 || state.Phase != deploykit.AppStopped {
			r.breaks(s, ruleStoppedRunsNothing, "%s, up: %v", state.Phase, up)
		}
		return
	}
	r.checkReport(s, app, state)
	if state.Phase == deploykit.AppRunning {
		if isBad(app) {
			r.breaks(s, ruleBadVersionFails, "it is reported running")
		}
		r.checkOnlyRuns(s, app)
		return
	}
	if !isBad(app) && !r.mayHaveFailed(app, state) {
		r.breaks(s, ruleGoodVersionRuns, "%s: %v", state.Phase, state.Problem)
	}
	if isBad(app) && state.Phase != deploykit.AppFailed {
		r.breaks(s, ruleBadVersionFails, "%s: %v", state.Phase, state.Problem)
	}
	r.checkWentBack(s)
}

func isBad(app *deploykit.AppSpec) bool {
	return slices.ContainsFunc(app.Containers, func(c deploykit.TemplateContainer) bool {
		program := runShop(&c)
		switch program.becomes {
		case deploykit.ContainerExited:
			return program.exitCode != 0
		case deploykit.ContainerHealthy, deploykit.ContainerRunning:
			return false
		}
		return true
	})
}

func (r *simRules) mayHaveFailed(app *deploykit.AppSpec, state *deploykit.AppState) bool {
	if state.Phase != deploykit.AppFailed || state.Problem == nil {
		return false
	}
	broken := app.Container(state.Problem.Container)
	if broken == nil || !broken.RunOnce {
		return false
	}
	hash := app.ContainerHash(broken)
	switch {
	case r.cutShort[app.DeploymentID]:
		r.excepted[exceptMigrationCutShort] = true
		return true
	case (r.begun[hash] || r.unanswered[hash]) && r.pruned[hash] && r.shown[hash] < looksUntilKnown:
		r.excepted[exceptPrunedBeforeSeen] = true
		return true
	}
	return false
}

func (r *simRules) checkOnlyRuns(s *simServer, app *deploykit.AppSpec) {
	var want []string
	for _, c := range app.Containers {
		if !c.RunOnce {
			want = append(want, c.Name+" ("+c.Image+")")
		}
	}
	var got []string
	for _, c := range s.upLocked() {
		got = append(got, c.Name+" ("+c.spec.Image+")")
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		r.breaks(s, ruleGoodVersionRuns, "up: %v, want %v", got, want)
	}
}

func (r *simRules) checkWentBack(s *simServer) {
	record := saved(s)
	if len(record.Good) == 0 {
		r.excepted[exceptBadLeftWithoutAGood] = true
		return
	}
	goodIsLeft := false
	for _, name := range slices.Sorted(maps.Keys(record.Good)) {
		i := slices.IndexFunc(s.containers, func(c *simContainer) bool { return isGood(record, c) && c.Name == name })
		switch {
		case i < 0 && r.pruned[record.Good[name]]:
			r.excepted[exceptGoodPruned] = true
		case i < 0:
			r.breaks(s, ruleFailureGoesBack, "%s of the last good version is gone, and nobody pruned it", name)
		case s.containers[i].Status.Up():
			goodIsLeft = true
		case record.Late != nil && placeIsTaken(s, s.containers[i]):
			goodIsLeft = true
		default:
			goodIsLeft = true
			r.breaks(s, ruleFailureGoesBack, "%s is %s", s.containers[i], s.containers[i].Status)
		}
	}
	if record.Late != nil {
		r.excepted[exceptLateLeftRunning] = true
		return
	}
	for _, c := range s.upLocked() {
		if goodIsLeft && !isGood(record, c) {
			r.breaks(s, ruleFailureGoesBack, "%s is still up", c)
		}
	}
}

func placeIsTaken(s *simServer, c *simContainer) bool {
	return slices.ContainsFunc(s.upLocked(), func(other *simContainer) bool { return other.Name == c.Name })
}

func (r *simRules) checkReport(s *simServer, app *deploykit.AppSpec, state *deploykit.AppState) {
	if state.DeploymentID != app.DeploymentID {
		r.breaks(s, ruleReportMatchesContainers, "it is of %s", r.names[state.DeploymentID])
	}
	for _, reported := range state.Containers {
		hash := app.ContainerHash(app.Container(reported.Name))
		r.checkReported(s, reported, hash)
	}
	for _, reported := range state.WentBackTo {
		r.checkReported(s, reported, saved(s).Good[reported.Name])
	}
}

func (r *simRules) checkReported(s *simServer, reported deploykit.ContainerState, hash string) {
	actual := deploykit.ContainerWaiting
	for _, c := range s.containers {
		if c.Name == reported.Name && c.Hash == hash {
			actual = c.Status
		}
	}
	if record := saved(s); actual == deploykit.ContainerWaiting && (slices.Contains(record.Done, hash) || slices.Contains(record.Begun, hash)) {
		actual = deploykit.ContainerExited
	}
	if reported.Status != actual {
		r.breaks(s, ruleReportMatchesContainers, "%s is reported %s, and is %s", reported.Name, reported.Status, actual)
	}
}
