package deploykit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

type ContainerEngine interface {
	FindContainers(ctx context.Context, id AppID) ([]*Container, error)

	WatchContainers(ctx context.Context, changed func(AppID)) error

	PullImage(ctx context.Context, image string) error

	CreateContainer(ctx context.Context, app *AppSpec, name string) (*Container, error)

	StartContainer(ctx context.Context, c *Container) error

	StopContainer(ctx context.Context, c *Container, timeout time.Duration) error

	DeleteContainer(ctx context.Context, c *Container) error

	DeleteNetworkAndFiles(ctx context.Context, id AppID) error

	DeleteVolumes(ctx context.Context, id AppID) error

	ReadLogs(ctx context.Context, c *Container, filter LogFilter, each func(*LogLine) error) error
}

type Container struct {
	ID           string
	AppID        AppID
	DeploymentID DeploymentID
	Name         string
	Hash         string
	Ports        []PortSpec
	Volumes      []string

	Status      ContainerStatus
	ExitCode    *int
	OutOfMemory bool
	Restarts    int
	StartedAt   time.Time
	CreatedAt   time.Time
}

type ContainerState struct {
	Name      string
	Status    ContainerStatus
	Ready     bool
	ExitCode  *int
	Restarts  int
	StartedAt time.Time
}

type ContainerStatus string

const (
	ContainerWaiting    ContainerStatus = "waiting"
	ContainerCreated    ContainerStatus = "created"
	ContainerStarting   ContainerStatus = "starting"
	ContainerRunning    ContainerStatus = "running"
	ContainerHealthy    ContainerStatus = "healthy"
	ContainerUnhealthy  ContainerStatus = "unhealthy"
	ContainerRestarting ContainerStatus = "restarting"
	ContainerExited     ContainerStatus = "exited"

	containerDeleted ContainerStatus = "deleted"
)

func (s ContainerStatus) Up() bool {
	switch s {
	case ContainerStarting, ContainerRunning, ContainerHealthy, ContainerUnhealthy, ContainerRestarting:
		return true
	}
	return false
}

func (a *AppSpec) ContainerHash(c *TemplateContainer) string {
	made := struct {
		Container  TemplateContainer
		Ports      []PortSpec
		Files      []TemplateFile
		Deployment DeploymentID `json:",omitzero"`
	}{Container: *c, Ports: a.PortsOf(c.Name)}
	made.Container.About = ""
	made.Container.Kind = ""
	made.Container.DependsOn = nil
	for _, m := range c.Mounts {
		if m.File != "" {
			made.Files = append(made.Files, a.FilesAt(m.File)...)
		}
	}
	if c.RunOnce {
		made.Deployment = a.DeploymentID
	}
	b, err := json.Marshal(made)
	if err != nil {
		panic("container hash: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
