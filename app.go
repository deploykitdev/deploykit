package deploykit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

type App struct{}

func (App) IDPrefix() string { return "app" }

type AppID = ID[App]

type Deployment struct{}

func (Deployment) IDPrefix() string { return "dep" }

type DeploymentID = ID[Deployment]

type AppRunner interface {
	Apply(ctx context.Context, spec *ServerSpec) error

	WatchApps(ctx context.Context, report func([]*AppState) error) error

	ReadLogs(ctx context.Context, id AppID, filter LogFilter, each func(*LogLine) error) error

	FollowLogs(ctx context.Context, id AppID, filter LogFilter, each func(*LogLine) error) error
}

type ServerSpec struct {
	Apps []*AppSpec `json:"apps"`
}

func (s *ServerSpec) UnmarshalJSON(b []byte) error {
	type plain ServerSpec
	return unmarshalKnownFields(b, (*plain)(s))
}

func (s *ServerSpec) Validate() error {
	for _, app := range s.Apps {
		if app == nil {
			return errors.New("server spec: an app is null")
		}
		if err := app.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type AppSpec struct {
	AppID        AppID        `json:"appId"`
	DeploymentID DeploymentID `json:"deploymentId,omitzero"`

	Want          AppWant `json:"want"`
	DeleteVolumes bool    `json:"deleteVolumes,omitempty"`

	Containers []TemplateContainer `json:"containers,omitempty"`
	Files      []TemplateFile      `json:"files,omitempty"`
	Ports      []PortSpec          `json:"ports,omitempty"`
}

func (a *AppSpec) UnmarshalJSON(b []byte) error {
	type plain AppSpec
	return unmarshalKnownFields(b, (*plain)(a))
}

func unmarshalKnownFields(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

type AppWant string

const (
	WantRunning AppWant = "running"
	WantStopped AppWant = "stopped"
	WantRemoved AppWant = "removed"
)

type PortSpec struct {
	Container string     `json:"container"`
	Port      int        `json:"port"`
	Protocol  Protocol   `json:"protocol"`
	HostIP    netip.Addr `json:"hostIp"`
	HostPort  int        `json:"hostPort"`
}

func NewAppSpec(id AppID, deploymentID DeploymentID, rendered *Template, facts map[string]string) *AppSpec {
	spec := &AppSpec{
		AppID:        id,
		DeploymentID: deploymentID,
		Want:         WantRunning,
		Files:        slices.Clone(rendered.Files),
	}
	var databases []TemplateDependency
	for _, n := range rendered.Needs {
		c, files := n.container(facts)
		spec.Containers = append(spec.Containers, c)
		spec.Files = append(spec.Files, files...)
		databases = append(databases, TemplateDependency{Container: c.Name, Condition: DependencyHealthy})
	}
	for _, c := range rendered.Containers {
		c.DependsOn = slices.Concat(databases, c.DependsOn)
		spec.Containers = append(spec.Containers, c)
	}
	return spec
}

func (a *AppSpec) Validate() error {
	if a.AppID.IsZero() {
		return errors.New("app spec: no app ID")
	}
	switch a.Want {
	case WantRemoved, WantStopped:
		return nil
	case WantRunning:
	default:
		return fmt.Errorf("app spec: unknown want %q", a.Want)
	}
	if a.DeploymentID.IsZero() {
		return errors.New("app spec: no deployment ID")
	}
	if len(a.Containers) == 0 {
		return errors.New("app spec: no containers")
	}
	for _, c := range a.Containers {
		for _, d := range c.DependsOn {
			if !d.Condition.Valid() {
				return fmt.Errorf("app spec: %s: unknown condition %q", c.Name, d.Condition)
			}
		}
	}
	for _, p := range a.Ports {
		if !p.Protocol.Valid() {
			return fmt.Errorf("app spec: %s: unknown protocol %q", p.Container, p.Protocol)
		}
	}
	return nil
}

func (a *AppSpec) Container(name string) *TemplateContainer {
	for i := range a.Containers {
		if a.Containers[i].Name == name {
			return &a.Containers[i]
		}
	}
	return nil
}

func (a *AppSpec) FilesAt(name string) []TemplateFile {
	var files []TemplateFile
	for _, f := range a.Files {
		if f.Path == name || strings.HasPrefix(f.Path, name+"/") {
			files = append(files, f)
		}
	}
	return files
}

func (a *AppSpec) PortsOf(container string) []PortSpec {
	var ports []PortSpec
	for _, p := range a.Ports {
		if p.Container == container {
			ports = append(ports, p)
		}
	}
	return ports
}

func (a *AppSpec) dependencyDepth(name string) int {
	return a.dependencyDepthWithin(len(a.Containers), name)
}

func (a *AppSpec) dependencyDepthWithin(limit int, name string) int {
	c := a.Container(name)
	if c == nil || limit == 0 {
		return 0
	}
	depth := 0
	for _, d := range c.DependsOn {
		depth = max(depth, 1+a.dependencyDepthWithin(limit-1, d.Container))
	}
	return depth
}

func (a *AppSpec) canOverlap(c *TemplateContainer) bool {
	return len(c.writableVolumes()) == 0 && len(a.PortsOf(c.Name)) == 0
}

func (c *TemplateContainer) writableVolumes() []string {
	var volumes []string
	for _, m := range c.Mounts {
		if m.Volume != "" && !m.ReadOnly {
			volumes = append(volumes, m.Volume)
		}
	}
	return volumes
}

func (c *TemplateContainer) writes(volume string) bool {
	return slices.Contains(c.writableVolumes(), volume)
}

type AppState struct {
	AppID        AppID            `json:"appId"`
	DeploymentID DeploymentID     `json:"deploymentId,omitzero"`
	Phase        AppPhase         `json:"phase"`
	Problem      *AppProblem      `json:"problem,omitempty"`
	Containers   []ContainerState `json:"containers,omitempty"`
	WentBackTo   []ContainerState `json:"wentBackTo,omitempty"`
}

type AppPhase string

const (
	AppPulling  AppPhase = "pulling"
	AppStarting AppPhase = "starting"
	AppRunning  AppPhase = "running"
	AppDegraded AppPhase = "degraded"
	AppFailed   AppPhase = "failed"
	AppStopped  AppPhase = "stopped"
	AppRemoving AppPhase = "removing"
	AppRemoved  AppPhase = "removed"
)

type AppProblem struct {
	Code      AppProblemCode `json:"code"`
	Container string         `json:"container,omitempty"`
	ExitCode  *int           `json:"exitCode,omitempty"`
	Detail    string         `json:"detail,omitempty"`
}

func (p *AppProblem) Error() string {
	var b strings.Builder
	b.WriteString(string(p.Code))
	if p.Container != "" {
		b.WriteString(" in " + p.Container)
	}
	if p.Detail != "" {
		b.WriteString(": " + p.Detail)
	}
	return b.String()
}

type AppProblemCode string

const (
	ProblemImageNotFound AppProblemCode = "image_not_found"
	ProblemImageDenied   AppProblemCode = "image_denied"
	ProblemPullFailed    AppProblemCode = "pull_failed"
	ProblemPortTaken     AppProblemCode = "port_taken"
	ProblemDiskFull      AppProblemCode = "disk_full"
	ProblemOutOfMemory   AppProblemCode = "out_of_memory"
	ProblemExited        AppProblemCode = "exited"
	ProblemUnhealthy     AppProblemCode = "unhealthy"
	ProblemTimedOut      AppProblemCode = "timed_out"
	ProblemRefused       AppProblemCode = "refused"
	ProblemContainerGone AppProblemCode = "container_gone"
	ProblemNoEngine      AppProblemCode = "no_engine"
	ProblemNoRecord      AppProblemCode = "no_record"
)

type LogFilter struct {
	Container string
	After     time.Time
	Tail      int
	Follow    bool
}

type LogLine struct {
	Time      time.Time `json:"time"`
	Container string    `json:"container"`
	Stderr    bool      `json:"stderr,omitempty"`
	Text      string    `json:"text"`
}
