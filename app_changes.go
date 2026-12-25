package deploykit

import (
	"context"
	"sync/atomic"
	"time"
)

type changeCounter struct {
	ContainerEngine
	changes atomic.Int64
}

func (e *changeCounter) PullImage(ctx context.Context, image string) error {
	e.changes.Add(1)
	return e.ContainerEngine.PullImage(ctx, image)
}

func (e *changeCounter) CreateContainer(ctx context.Context, app *AppSpec, name string) (*Container, error) {
	e.changes.Add(1)
	return e.ContainerEngine.CreateContainer(ctx, app, name)
}

func (e *changeCounter) StartContainer(ctx context.Context, c *Container) error {
	e.changes.Add(1)
	return e.ContainerEngine.StartContainer(ctx, c)
}

func (e *changeCounter) StopContainer(ctx context.Context, c *Container, timeout time.Duration) error {
	e.changes.Add(1)
	return e.ContainerEngine.StopContainer(ctx, c, timeout)
}

func (e *changeCounter) DeleteContainer(ctx context.Context, c *Container) error {
	e.changes.Add(1)
	return e.ContainerEngine.DeleteContainer(ctx, c)
}
