package deploykit

import (
	"context"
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
	Apps []*AppSpec
}

type AppSpec struct {
	AppID        AppID
	DeploymentID DeploymentID

	Want          AppWant
	DeleteVolumes bool

	Containers []TemplateContainer
	Files      []TemplateFile
	Ports      []PortSpec
}

type AppWant string

const (
	WantRunning AppWant = "running"
	WantStopped AppWant = "stopped"
	WantRemoved AppWant = "removed"
)

type PortSpec struct {
	Container string
	Port      int
	Protocol  Protocol
	HostIP    netip.Addr
	HostPort  int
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
	AppID        AppID
	DeploymentID DeploymentID
	Phase        AppPhase
	Problem      *AppProblem
	Containers   []ContainerState
	WentBackTo   []ContainerState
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
	Code      AppProblemCode
	Container string
	ExitCode  *int
	Detail    string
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
	Time      time.Time
	Container string
	Stderr    bool
	Text      string
}

type AppRecordStore interface {
	LoadAppRecord(id AppID) (*AppRecord, error)

	SaveAppRecord(id AppID, record *AppRecord) error

	DeleteAppRecord(id AppID) error
}

type AppRecord struct {
	Live        DeploymentID
	Deploying   DeploymentID
	Good        map[string]string
	GoodVolumes []string
	Done        []string
	Problem     *AppProblem
	Late        *LateDeployment
}

type LateDeployment struct {
	Problem       *AppProblem
	SlowContainer string
}
