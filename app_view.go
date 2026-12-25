package deploykit

import (
	"slices"
	"time"
)

type appView struct {
	spec      *AppSpec
	current   map[string]*Container
	notInSpec []*Container
	minUptime time.Duration
}

func newAppView(spec *AppSpec, found []*Container, record *AppRecord, minUptime time.Duration) *appView {
	v := &appView{spec: spec, current: map[string]*Container{}, minUptime: minUptime}
	for _, c := range found {
		if x := spec.Container(c.Name); x != nil && v.current[c.Name] == nil && c.Hash == spec.ContainerHash(x) {
			v.current[c.Name] = c
			continue
		}
		v.notInSpec = append(v.notInSpec, c)
	}
	for i := range spec.Containers {
		c := &spec.Containers[i]
		if !c.RunOnce || v.current[c.Name] != nil {
			continue
		}
		switch hash := spec.ContainerHash(c); {
		case slices.Contains(record.Done, hash):
			v.current[c.Name] = goneContainer(spec, c.Name, hash, new(0))
		case slices.Contains(record.Begun, hash):
			v.current[c.Name] = goneContainer(spec, c.Name, hash, nil)
		}
	}
	return v
}

func goneContainer(spec *AppSpec, name, hash string, exitCode *int) *Container {
	return &Container{AppID: spec.AppID, DeploymentID: spec.DeploymentID, Name: name, Hash: hash, Status: ContainerExited, ExitCode: exitCode}
}

func (v *appView) all() []*Container {
	var all []*Container
	for _, c := range v.spec.Containers {
		if x := v.current[c.Name]; x != nil {
			all = append(all, x)
		}
	}
	return append(all, v.notInSpec...)
}

func (v *appView) state(phase AppPhase, problem *AppProblem) *AppState {
	state := &AppState{AppID: v.spec.AppID, DeploymentID: v.spec.DeploymentID, Phase: phase, Problem: problem}
	for i := range v.spec.Containers {
		x := &v.spec.Containers[i]
		c := v.current[x.Name]
		if c == nil {
			state.Containers = append(state.Containers, ContainerState{Name: x.Name, RunOnce: x.RunOnce, Status: ContainerWaiting})
			continue
		}
		shown := stateOf(c, v.isReady(x))
		shown.RunOnce = x.RunOnce
		state.Containers = append(state.Containers, shown)
	}
	return state
}

func stateOf(c *Container, ready bool) ContainerState {
	return ContainerState{Name: c.Name, Status: c.Status, Ready: ready, ExitCode: c.ExitCode, Restarts: c.Restarts, StartedAt: c.StartedAt}
}

func (v *appView) isServing(c *Container) bool {
	return c.Status == ContainerHealthy || c.Status == ContainerRunning && time.Since(c.StartedAt) >= v.minUptime
}

func (v *appView) isReady(x *TemplateContainer) bool {
	c := v.current[x.Name]
	if c == nil {
		return false
	}
	if x.RunOnce {
		return c.endedWell()
	}
	return v.isServing(c)
}

func (v *appView) allReady() bool { return len(v.unready()) == 0 }

func (v *appView) unready() []*TemplateContainer {
	var unready []*TemplateContainer
	for i := range v.spec.Containers {
		if x := &v.spec.Containers[i]; !v.isReady(x) {
			unready = append(unready, x)
		}
	}
	return unready
}

func (v *appView) missingImages() []string {
	var images []string
	for _, x := range v.spec.Containers {
		if v.current[x.Name] == nil && !slices.Contains(images, x.Image) {
			images = append(images, x.Image)
		}
	}
	return images
}

func (v *appView) needsStart(x *TemplateContainer) bool {
	c := v.current[x.Name]
	switch {
	case c == nil:
		return true
	case x.RunOnce && c.Status == ContainerExited:
		return false
	}
	return !c.Status.Up()
}

func (v *appView) dependenciesMet(x *TemplateContainer) bool {
	return !slices.ContainsFunc(x.DependsOn, func(d TemplateDependency) bool {
		needed := v.current[d.Container]
		if needed == nil {
			return true
		}
		switch d.Condition {
		case DependencyCompleted:
			return !needed.endedWell()
		case DependencyHealthy:
			return needed.Status != ContainerHealthy
		}
		return !needed.Status.Up() && needed.Status != ContainerExited
	})
}

func (v *appView) mustStopBefore(old *Container, x *TemplateContainer) bool {
	if !old.Status.Up() {
		return false
	}
	if old.Name == x.Name {
		return true
	}
	successor := v.spec.Container(old.Name)
	takesVolume := func(volume string) bool {
		return x.writes(volume) && (successor == nil || !successor.writes(volume))
	}
	return old.holdsAnyPort(v.spec.PortsOf(x.Name)) || slices.ContainsFunc(old.Volumes, takesVolume)
}

func (v *appView) placeIsTaken(old *Container) bool {
	return slices.ContainsFunc(v.all(), func(c *Container) bool {
		return c.Status.Up() && (c.Name == old.Name || c.holdsAnyPort(old.Ports) || c.sharesVolumeWith(old))
	})
}

func (v *appView) waitsOnlyForRunOnce() bool {
	unready := v.unready()
	return len(unready) > 0 && !slices.ContainsFunc(unready, func(x *TemplateContainer) bool {
		return !v.isBehindRunOnce(len(v.spec.Containers), x.Name)
	})
}

func (v *appView) isBehindRunOnce(limit int, name string) bool {
	x := v.spec.Container(name)
	if x == nil || limit == 0 {
		return false
	}
	if c := v.current[name]; c != nil && (x.RunOnce || c.Status.Up()) {
		return x.RunOnce && c.Status.Up()
	}
	return slices.ContainsFunc(x.DependsOn, func(d TemplateDependency) bool { return v.isBehindRunOnce(limit-1, d.Container) })
}

func (v *appView) problemWaitingCannotFix() *AppProblem {
	for i := range v.spec.Containers {
		x := &v.spec.Containers[i]
		if c := v.current[x.Name]; c != nil {
			if x.RunOnce && c.Status == ContainerExited && !c.endedWell() {
				return c.crashProblem()
			}
			continue
		}
		for _, d := range x.DependsOn {
			if needed := v.current[d.Container]; needed != nil && d.Condition == DependencyHealthy && needed.Status == ContainerUnhealthy {
				return &AppProblem{Code: ProblemUnhealthy, Container: d.Container}
			}
		}
	}
	return nil
}

func (v *appView) firstProblem() *AppProblem {
	for _, x := range v.unready() {
		c := v.current[x.Name]
		if c == nil {
			continue
		}
		switch c.Status {
		case ContainerRestarting, ContainerExited:
			return c.crashProblem()
		case ContainerUnhealthy:
			return &AppProblem{Code: ProblemUnhealthy, Container: c.Name}
		}
	}
	return nil
}

func (v *appView) timeoutProblem() *AppProblem {
	timeout := &AppProblem{Code: ProblemTimedOut}
	if p := v.firstProblem(); p != nil {
		timeout.Container, timeout.ExitCode = p.Container, p.ExitCode
	}
	return timeout
}
