package main

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/deploykitdev/deploykit"
)

type fakeEngine struct {
	mu         sync.Mutex
	containers []*deploykit.Container
	changed    func(deploykit.AppID)
	started    func(*deploykit.Container)
	logs       []*deploykit.LogLine
}

var _ trialEngine = (*fakeEngine)(nil)

func (e *fakeEngine) FindContainers(_ context.Context, id deploykit.AppID) ([]*deploykit.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var found []*deploykit.Container
	for _, c := range e.containers {
		if c.AppID == id {
			inspected := *c
			found = append(found, &inspected)
		}
	}
	return found, nil
}

func (e *fakeEngine) WatchContainers(ctx context.Context, changed func(deploykit.AppID)) error {
	e.mu.Lock()
	e.changed = changed
	e.mu.Unlock()
	<-ctx.Done()
	return ctx.Err()
}

func (e *fakeEngine) PullImage(context.Context, string) error { return nil }

func (e *fakeEngine) CreateContainer(_ context.Context, app *deploykit.AppSpec, name string) (*deploykit.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := &deploykit.Container{
		ID: name, AppID: app.AppID, DeploymentID: app.DeploymentID, Name: name, Hash: app.ContainerHash(app.Container(name)),
		Status: deploykit.ContainerCreated, CreatedAt: time.Now(),
	}
	e.containers = append(e.containers, c)
	created := *c
	return &created, nil
}

func (e *fakeEngine) StartContainer(_ context.Context, c *deploykit.Container) error {
	return e.change(c, func(started *deploykit.Container) {
		started.Status, started.StartedAt = deploykit.ContainerStarting, time.Now()
		if e.started != nil {
			e.started(started)
		}
	})
}

func (e *fakeEngine) StopContainer(_ context.Context, c *deploykit.Container, _ time.Duration) error {
	return e.change(c, func(stopped *deploykit.Container) {
		stopped.Status, stopped.ExitCode = deploykit.ContainerExited, new(143)
	})
}

func (e *fakeEngine) change(c *deploykit.Container, change func(*deploykit.Container)) error {
	e.mu.Lock()
	for _, changing := range e.containers {
		if changing.ID == c.ID {
			change(changing)
		}
	}
	changed := e.changed
	e.mu.Unlock()
	if changed != nil {
		changed(c.AppID)
	}
	return nil
}

func (e *fakeEngine) DeleteContainer(_ context.Context, c *deploykit.Container) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers = slices.DeleteFunc(e.containers, func(x *deploykit.Container) bool { return x.ID == c.ID })
	return nil
}

func (e *fakeEngine) DeleteNetworkAndFiles(context.Context, deploykit.AppID) error { return nil }

func (e *fakeEngine) DeleteVolumes(context.Context, deploykit.AppID) error { return nil }

func (e *fakeEngine) FindVolumes(context.Context, deploykit.AppID) ([]string, error) { return nil, nil }

func (e *fakeEngine) ReadLogs(_ context.Context, c *deploykit.Container, _ deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	for _, line := range e.logs {
		if line.Container != c.Name {
			continue
		}
		if err := each(line); err != nil {
			return err
		}
	}
	return nil
}
