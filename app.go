package deploykit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

const MaxAppNameLen = 100

const chooseHostPort Text = "Choose a port on the server."

type App struct {
	ID             AppID          `json:"id"`
	OrganizationID OrganizationID `json:"organizationId"`
	ServerID       ServerID       `json:"serverId"`

	Name     string `json:"name"`
	Template string `json:"template"`

	Domains []AppDomain `json:"domains"`
	Ports   []AppPort   `json:"ports"`

	Want          AppWant `json:"want"`
	DeleteVolumes bool    `json:"deleteVolumes,omitempty"`

	DeploymentID DeploymentID `json:"deploymentId"`

	State *AppState `json:"-"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (App) IDPrefix() string { return "app" }

type AppID = ID[App]

func (a *App) Validate() error {
	var v Invalid
	v.Required("name", a.Name, "app|Enter a name.")
	v.MaxRunes("name", a.Name, MaxAppNameLen)
	if a.ServerID.IsZero() {
		v.Add("serverId", FieldRequired, "Choose a server.")
	}
	a.validateAddresses(&v)
	if !a.Want.Valid() {
		v.Add("want", FieldInvalid, "Choose running, stopped or removed.")
	}
	if a.DeleteVolumes && a.Want != WantRemoved {
		v.Add("deleteVolumes", FieldInvalid, "Delete the data only when you remove the app.")
	}
	return v.Err()
}

func (a *App) validateAddresses(v *Invalid) {
	type hostPort struct {
		protocol Protocol
		port     int
	}
	ports, proxied := map[hostPort]bool{}, map[string]bool{}
	claimPort := func(field string, protocol Protocol, port int) {
		p := hostPort{protocol, port}
		if ports[p] {
			v.Add(field, FieldInvalid, "Choose another port. This app already uses this one.")
		}
		ports[p] = true
	}
	for _, d := range a.Domains {
		field := "domains." + d.Name
		d.validateHost(v, field+".host", d.ThroughProxy())
		if !d.ThroughProxy() {
			validatePort(v, field+".hostPort", d.HostPort)
			claimPort(field+".hostPort", ProtocolTCP, d.HostPort)
			continue
		}
		if d.Host != "" && proxied[d.Host] {
			v.Add(field+".host", FieldInvalid, "Choose another domain. This app already uses this one.")
		}
		proxied[d.Host] = true
	}
	for _, p := range a.Ports {
		field := "ports." + p.Name
		if !p.Protocol.Valid() {
			v.Add(field+".protocol", FieldInvalid, "Use tcp or udp.")
		}
		if p.HostPort == 0 {
			v.Add(field+".hostPort", FieldRequired, chooseHostPort)
			continue
		}
		validatePort(v, field+".hostPort", p.HostPort)
		claimPort(field+".hostPort", p.Protocol, p.HostPort)
	}
}

type AppDomain struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	HostPort int    `json:"hostPort,omitempty"`
}

func (d AppDomain) ThroughProxy() bool { return d.HostPort == 0 }

func (d AppDomain) URL() string {
	if d.ThroughProxy() {
		return d.scheme() + "://" + d.Host
	}
	return d.scheme() + "://" + net.JoinHostPort(d.Host, strconv.Itoa(d.HostPort))
}

func (d AppDomain) scheme() string {
	if d.ThroughProxy() {
		return "https"
	}
	return "http"
}

func (d AppDomain) validateHost(v *Invalid, field string, throughProxy bool) {
	switch {
	case d.Host == "":
		v.Add(field, FieldRequired, "Enter the address people open.")
	case isHostname(d.Host):
	case throughProxy:
		v.Add(field, FieldInvalid, "Use a domain in lower case, such as app.example.com, without https:// or a path.")
	case !isIPAddress(d.Host):
		v.Add(field, FieldInvalid, "Use an IP address, or a hostname in lower case, without http:// or a port.")
	}
}

const (
	maxHostnameLen      = 253
	maxHostnameLabelLen = 63
)

func isHostname(s string) bool {
	if len(s) > maxHostnameLen {
		return false
	}
	labels := strings.Split(s, ".")
	for _, label := range labels {
		if label == "" || len(label) > maxHostnameLabelLen || !isHostnameLabel(label) {
			return false
		}
	}
	looksLikeIPv4 := strings.Trim(labels[len(labels)-1], "0123456789") == ""
	return !looksLikeIPv4
}

func isIPAddress(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Zone() == ""
}

type AppPort struct {
	Name     string   `json:"name"`
	Protocol Protocol `json:"protocol"`
	HostPort int      `json:"hostPort"`
}

type AppService interface {
	FindAppByID(ctx context.Context, orgID OrganizationID, id AppID) (*App, error)

	FindApps(ctx context.Context, orgID OrganizationID, filter AppFilter) ([]*App, int, error)

	CreateApp(ctx context.Context, orgID OrganizationID, app *App, first *Deployment, plan *DeploymentPlan) error

	UpdateApp(ctx context.Context, orgID OrganizationID, id AppID, upd AppUpdate) (*App, error)

	ForgetApp(ctx context.Context, orgID OrganizationID, id AppID) error
}

type AppFilter struct {
	ID       *AppID    `json:"id"`
	ServerID *ServerID `json:"serverId"`

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type AppUpdate struct {
	Name          *string  `json:"name"`
	Want          *AppWant `json:"want"`
	DeleteVolumes *bool    `json:"deleteVolumes"`
}

func CanRemoveApp(actor *Member) bool { return actor.Role.AtLeast(RoleAdmin) }

type ServerAppService interface {
	FindServerSpec(ctx context.Context, orgID OrganizationID, serverID ServerID) (*ServerSpec, error)

	RecordAppState(ctx context.Context, orgID OrganizationID, serverID ServerID, state *AppState) error

	RecordBaseline(ctx context.Context, orgID OrganizationID, serverID ServerID, reports []*BaselineReport) error

	RecordNetwork(ctx context.Context, orgID OrganizationID, serverID ServerID, report *NetworkReport) (othersMustKnow bool, err error)

	RecordSighting(ctx context.Context, orgID OrganizationID, serverID ServerID, key NetworkKey, from netip.AddrPort) (othersMustKnow bool, err error)
}

type AppRunner interface {
	Apply(ctx context.Context, spec *ServerSpec) error

	WatchApps(ctx context.Context, report func([]*AppState) error) error

	ReadLogs(ctx context.Context, id AppID, filter LogFilter, each func(*LogLine) error) error

	FollowLogs(ctx context.Context, id AppID, filter LogFilter, each func(*LogLine) error) error
}

type ServerSpec struct {
	Baseline Baseline     `json:"baseline,omitempty"`
	Network  *NetworkSpec `json:"network,omitempty"`
	Apps     []*AppSpec   `json:"apps"`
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
	Domains    []DomainSpec        `json:"domains,omitempty"`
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

func (w AppWant) Valid() bool {
	switch w {
	case WantRunning, WantStopped, WantRemoved:
		return true
	}
	return false
}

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
	return a.validateDomains()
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

func (s *AppState) IsMidTask() bool {
	if s.Problem != nil && s.Problem.Code == ProblemNoEngine {
		return false
	}
	return slices.ContainsFunc(s.Containers, func(c ContainerState) bool { return c.RunOnce && c.Status.Up() })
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

func (p *AppProblem) Message() (Text, Params) {
	named := Params{"container": Verbatim(p.Container)}
	switch p.Code {
	case ProblemImageNotFound:
		return "One of the app's images wasn't found, or doesn't exist for this server's processor.", nil
	case ProblemImageDenied:
		return "The registry refused to hand out one of the app's images.", nil
	case ProblemPullFailed:
		return "One of the app's images couldn't be downloaded.", nil
	case ProblemPortTaken:
		return "Another program on the server uses one of the app's ports.", nil
	case ProblemNoNetworkLeft:
		return "Docker on the server has no network addresses left for another app. Remove an app to make room. From Docker 29 on, a server has room for many more.", nil
	case ProblemDiskFull:
		return "The server's disk is full.", nil
	case ProblemOutOfMemory:
		return "{container} ran out of memory.", named
	case ProblemExited:
		if p.ExitCode != nil {
			named["code"] = *p.ExitCode
			return "{container} ended with code {code}.", named
		}
		return "{container} ended.", named
	case ProblemUnhealthy:
		return "{container} is running, but its health check fails.", named
	case ProblemTimedOut:
		if p.Container != "" {
			return "{container} didn't get ready in time.", named
		}
		return "The app didn't get ready in time.", nil
	case ProblemRefused:
		return "Docker refused what it was asked to do for the app.", nil
	case ProblemContainerGone:
		if p.Container != "" {
			return "{container}'s container was deleted on the server.", named
		}
		return "One of the app's containers was deleted on the server.", nil
	case ProblemNoEngine:
		return "Docker isn't answering on the server.", nil
	case ProblemNoRecord:
		return "The server can't read or save its records of the app.", nil
	}
	return "Something went wrong on the server.", nil
}

func (p *AppProblem) IsOutage() bool {
	return p != nil && (p.Code == ProblemNoEngine || p.Code == ProblemNoRecord)
}

type AppProblemCode string

const (
	ProblemImageNotFound AppProblemCode = "image_not_found"
	ProblemImageDenied   AppProblemCode = "image_denied"
	ProblemPullFailed    AppProblemCode = "pull_failed"
	ProblemPortTaken     AppProblemCode = "port_taken"
	ProblemNoNetworkLeft AppProblemCode = "no_network_left"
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
