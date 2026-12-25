package deploykit

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

func (w *appWorker) fail(ctx context.Context, v *appView, problem *AppProblem) (*AppState, time.Duration, error) {
	w.record.Problem, w.record.Late = problem, nil
	w.saveRecordNowOrLater()
	return w.continueFailed(ctx, v)
}

func (w *appWorker) continueFailed(ctx context.Context, v *appView) (*AppState, time.Duration, error) {
	goodIsLeft := slices.ContainsFunc(v.all(), w.record.isGood)
	if v.allReady() && (!goodIsLeft || !w.hasNewServices(v)) {
		if err := w.goLive(v.spec); err != nil {
			return nil, 0, err
		}
		return v.state(AppRunning, nil), w.r.ResyncInterval, nil
	}
	if !goodIsLeft {
		return v.state(AppFailed, w.record.Problem), w.r.ResyncInterval, nil
	}
	return w.goBack(ctx, v)
}

func (w *appWorker) goBack(ctx context.Context, v *appView) (*AppState, time.Duration, error) {
	var good, bad []*Container
	for _, c := range v.all() {
		if w.record.isGood(c) {
			good = append(good, c)
		} else {
			bad = append(bad, c)
		}
	}
	state := v.state(AppFailed, w.record.Problem)
	if err := w.stopAll(ctx, v.spec, bad); err != nil {
		return nil, 0, err
	}
	sortByAge(good)
	for _, c := range good {
		if c.Status.Up() {
			continue
		}
		if err := w.tryStartGood(ctx, c); err != nil {
			return nil, 0, err
		}
	}
	state.WentBackTo = w.goodStates(v, good)
	if slices.ContainsFunc(good, func(c *Container) bool { return !v.isServing(c) }) {
		return state, w.r.MinUptime, nil
	}
	return state, w.r.ResyncInterval, nil
}

func (w *appWorker) hasNewServices(v *appView) bool {
	return slices.ContainsFunc(v.spec.Containers, func(x TemplateContainer) bool {
		c := v.current[x.Name]
		return c != nil && !x.RunOnce && !w.record.isGood(c)
	})
}

func (w *appWorker) tryStartGood(ctx context.Context, c *Container) error {
	refused, err := splitRefusal(w.r.engine.StartContainer(ctx, c))
	if err != nil {
		return fmt.Errorf("go back to %s: %w", c.Name, err)
	}
	if refused != nil {
		w.r.Logger.Warn("last good version not started", "app", w.id, "container", c.Name, "err", refused)
	}
	return nil
}

func (w *appWorker) goodStates(v *appView, good []*Container) []ContainerState {
	var states []ContainerState
	for _, c := range good {
		states = append(states, stateOf(c, v.isServing(c)))
	}
	for _, name := range slices.Sorted(maps.Keys(w.record.Good)) {
		if !slices.ContainsFunc(good, func(c *Container) bool { return c.Name == name }) {
			states = append(states, ContainerState{Name: name, Status: ContainerWaiting})
		}
	}
	return states
}
