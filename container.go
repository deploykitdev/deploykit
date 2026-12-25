package deploykit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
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

func (c *Container) endedWell() bool {
	return c.Status == ContainerExited && c.ExitCode != nil && *c.ExitCode == 0
}

func (c *Container) hasCrashed() bool {
	return c.Status == ContainerRestarting || c.Status == ContainerExited || c.Restarts > 0
}

func (c *Container) isGone() bool { return c.ID == "" }

func (c *Container) crashProblem() *AppProblem {
	code := ProblemExited
	switch {
	case c.isGone():
		code = ProblemContainerGone
	case c.OutOfMemory:
		code = ProblemOutOfMemory
	}
	return &AppProblem{Code: code, Container: c.Name, ExitCode: c.ExitCode}
}

func (c *Container) holdsAnyPort(wanted []PortSpec) bool {
	return slices.ContainsFunc(c.Ports, func(held PortSpec) bool {
		return slices.ContainsFunc(wanted, func(p PortSpec) bool { return p.HostPort == held.HostPort && p.Protocol == held.Protocol })
	})
}

func (c *Container) sharesVolumeWith(other *Container) bool {
	return slices.ContainsFunc(c.Volumes, func(volume string) bool { return slices.Contains(other.Volumes, volume) })
}

type ContainerState struct {
	Name      string          `json:"name"`
	Status    ContainerStatus `json:"status"`
	Ready     bool            `json:"ready"`
	ExitCode  *int            `json:"exitCode,omitempty"`
	Restarts  int             `json:"restarts,omitempty"`
	StartedAt time.Time       `json:"startedAt,omitzero"`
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

func (a *AppSpec) containerHashes() map[string]string {
	hashes := make(map[string]string, len(a.Containers))
	for i := range a.Containers {
		c := &a.Containers[i]
		hashes[c.Name] = a.ContainerHash(c)
	}
	return hashes
}
