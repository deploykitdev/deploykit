package deploykit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

const pullRetryInterval = 10 * time.Second

func (w *appWorker) beginRollout(ctx context.Context, v *appView) error {
	var unfinished, kept []*Container
	for _, c := range v.notInSpec {
		if w.record.madeByAttempt(c) {
			unfinished = append(unfinished, c)
		} else {
			kept = append(kept, c)
		}
	}
	if err := w.stopAll(ctx, v.spec, unfinished); err != nil {
		return err
	}
	if err := w.deleteAll(ctx, unfinished); err != nil {
		return err
	}
	v.notInSpec = kept
	w.record.Attempt, w.record.Problem, w.record.Late = v.spec.DeploymentID, nil, nil
	w.saveRecordNowOrLater()
	w.clearClocks()
	return nil
}

func (w *appWorker) rollOut(ctx context.Context, v *appView) (*AppState, time.Duration, error) {
	if len(v.missingImages()) > 0 && w.waitingSince.IsZero() && w.pullFailedAt.IsZero() {
		w.r.report(w.rolloutState(v, AppPulling, nil))
	}
	refused, err := splitRefusal(w.pullMissing(ctx, v))
	w.timePullFailures(refused)
	if err != nil {
		return nil, 0, err
	}
	if refused != nil && w.shouldPullAgain(v, refused) {
		return w.rolloutState(v, AppPulling, refused), pullRetryInterval, nil
	}
	if refused == nil {
		if w.waitingSince.IsZero() {
			w.waitingSince = time.Now()
			w.r.report(w.rolloutState(v, AppStarting, nil))
		}
		if refused, err = splitRefusal(w.startMissing(ctx, v)); err != nil {
			return nil, 0, err
		}
	}
	if v, err = w.look(ctx, v.spec); err != nil {
		return nil, 0, err
	}
	if refused == nil && v.allReady() {
		if err := w.goLive(v.spec); err != nil {
			return nil, 0, err
		}
		return w.deleteOld(ctx, v)
	}
	return w.waitOrFail(ctx, v, refused)
}

func (w *appWorker) waitOrFail(ctx context.Context, v *appView, problem *AppProblem) (*AppState, time.Duration, error) {
	if problem == nil {
		problem = v.problemWaitingCannotFix()
	}
	w.forgetSlowOnceServing(v)
	slow := v.current[w.record.slowContainer()]
	if problem == nil && slow != nil && slow.hasCrashed() {
		problem = slow.crashProblem()
	}
	if slow != nil || v.waitsOnlyForRunOnce() {
		w.waitingSince = time.Now()
	}
	if problem == nil && time.Since(w.waitingSince) >= w.r.StartTimeout {
		problem = v.timeoutProblem()
	}
	if problem != nil {
		waitFor := w.slowContainerToWaitFor(v, problem)
		if waitFor == nil {
			return w.fail(ctx, v, problem)
		}
		w.keepWaitingFor(waitFor, problem)
	}
	if w.record.Late != nil {
		return w.rolloutState(v, AppStarting, nil), w.r.MinUptime, nil
	}
	return w.rolloutState(v, AppStarting, nil), w.r.PollInterval, nil
}

func (w *appWorker) rolloutState(v *appView, phase AppPhase, problem *AppProblem) *AppState {
	if late := w.record.Late; late != nil {
		return v.state(AppFailed, late.Problem)
	}
	return v.state(phase, problem)
}

func (w *appWorker) deleteOld(ctx context.Context, v *appView) (*AppState, time.Duration, error) {
	w.r.report(v.state(AppRunning, nil))
	if err := w.stopAll(ctx, v.spec, v.notInSpec); err != nil {
		return nil, 0, err
	}
	if err := w.deleteAll(ctx, slices.DeleteFunc(v.notInSpec, w.record.keepsLogsOf)); err != nil {
		return nil, 0, err
	}
	return v.state(AppRunning, nil), w.r.ResyncInterval, nil
}

func (w *appWorker) goLive(spec *AppSpec) error {
	if err := w.saveRecord(newLiveRecord(spec)); err != nil {
		return err
	}
	w.clearClocks()
	return nil
}

func (w *appWorker) pullMissing(ctx context.Context, v *appView) error {
	return inParallel(v.missingImages(), func(image string) error {
		if err := w.r.engine.PullImage(ctx, image); err != nil {
			return fmt.Errorf("pull %s: %w", image, err)
		}
		return nil
	})
}

func (w *appWorker) timePullFailures(refused *AppProblem) {
	switch {
	case refused == nil || refused.Code != ProblemPullFailed:
		w.pullFailedAt = time.Time{}
	case w.pullFailedAt.IsZero():
		w.pullFailedAt = time.Now()
	}
}

func (w *appWorker) shouldPullAgain(v *appView, refused *AppProblem) bool {
	goodIsDown := slices.ContainsFunc(v.all(), func(c *Container) bool { return w.record.isGood(c) && !c.Status.Up() })
	if refused.Code != ProblemPullFailed || goodIsDown && w.record.Late == nil {
		return false
	}
	return time.Since(w.pullFailedAt) < w.r.StartTimeout
}

func (w *appWorker) startMissing(ctx context.Context, v *appView) error {
	for i := range v.spec.Containers {
		x := &v.spec.Containers[i]
		if !v.needsStart(x) || !v.dependenciesMet(x) {
			continue
		}
		c, err := w.start(ctx, v, x)
		if isGone(err) {
			delete(v.current, x.Name)
			continue
		}
		if err != nil {
			return err
		}
		v.current[x.Name] = c
	}
	return nil
}

func (w *appWorker) start(ctx context.Context, v *appView, x *TemplateContainer) (*Container, error) {
	c := v.current[x.Name]
	if c == nil {
		var err error
		if c, err = w.r.engine.CreateContainer(ctx, v.spec, x.Name); err != nil {
			return nil, inContainer(x.Name, fmt.Errorf("create %s: %w", x.Name, err))
		}
	}
	if !v.spec.canOverlap(x) {
		inTheWay := slices.DeleteFunc(slices.Clone(v.notInSpec), func(old *Container) bool { return !v.mustStopBefore(old, x) })
		if err := w.leaveRoutes(ctx, inTheWay); err != nil {
			return nil, err
		}
		for _, old := range inTheWay {
			if err := w.stopContainer(ctx, old); err != nil {
				return nil, err
			}
		}
	}
	if x.RunOnce {
		if err := w.rememberBegun(ctx, c); err != nil {
			return nil, err
		}
	}
	if err := w.r.engine.StartContainer(ctx, c); err != nil {
		if x.RunOnce && isGone(err) {
			w.forgetBegun(c)
		}
		return nil, inContainer(x.Name, fmt.Errorf("start %s: %w", x.Name, err))
	}
	c.Status = ContainerStarting
	return c, nil
}

func isGone(err error) bool {
	var p *AppProblem
	return errors.As(err, &p) && p.Code == ProblemContainerGone
}

func inContainer(name string, err error) error {
	var p *AppProblem
	if !errors.As(err, &p) {
		return err
	}
	located := *p
	located.Container = name
	return &located
}
