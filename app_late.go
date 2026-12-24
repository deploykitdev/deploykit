package deploykit

import (
	"context"
	"time"
)

func (w *appWorker) continueLate(ctx context.Context, v *appView) (*AppState, time.Duration, error) {
	all := v.all()
	sortByAge(all)
	for _, c := range all {
		if !w.record.isGood(c) || c.Status.Up() || v.placeIsTaken(c) {
			continue
		}
		if err := w.tryStartGood(ctx, c); err != nil {
			return nil, 0, err
		}
		c.Status = ContainerStarting
	}
	return w.rollOut(ctx, v)
}

func (w *appWorker) slowContainerToWaitFor(v *appView, problem *AppProblem) *Container {
	slow := v.current[w.record.slowContainer()]
	tooSlow := problem.Code == ProblemTimedOut || problem.Code == ProblemUnhealthy
	switch {
	case slow == nil && tooSlow:
		return w.findSlowOnGoodVolume(v)
	case slow != nil && !slow.hasCrashed() && (tooSlow || problem.Code == ProblemPullFailed):
		return slow
	}
	return nil
}

func (w *appWorker) findSlowOnGoodVolume(v *appView) *Container {
	for i := range v.spec.Containers {
		x := &v.spec.Containers[i]
		c := v.current[x.Name]
		if c == nil || x.RunOnce || w.record.isGood(c) || !w.record.writesGoodVolume(x) {
			continue
		}
		if c.Status.Up() && !c.hasCrashed() && !v.isServing(c) {
			return c
		}
	}
	return nil
}

func (w *appWorker) keepWaitingFor(slow *Container, problem *AppProblem) {
	w.waitingSince, w.pullFailedAt = time.Now(), time.Time{}
	if w.record.slowContainer() == slow.Name {
		return
	}
	if w.record.Late == nil {
		w.record.Late = &LateDeployment{Problem: problem}
	}
	w.record.Late.SlowContainer = slow.Name
	w.saveRecordNowOrLater()
}

func (w *appWorker) forgetSlowOnceServing(v *appView) {
	if slow := v.current[w.record.slowContainer()]; slow != nil && v.isServing(slow) {
		w.record.Late.SlowContainer = ""
		w.saveRecordNowOrLater()
	}
}
