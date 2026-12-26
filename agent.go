package deploykit

import (
	"context"
	"io"
	"io/fs"
	"time"
)

type AgentService interface {
	CreateServer(ctx context.Context, orgID OrganizationID, server *Server) error

	ReissueJoin(ctx context.Context, orgID OrganizationID, id ServerID) (*Server, error)

	Install(server *Server, fallbackURL string) (*AgentInstall, error)

	Disconnect(orgID OrganizationID, id ServerID)

	Info(ctx context.Context, orgID OrganizationID, id ServerID) (*AgentInfo, error)

	LiveMetrics(ctx context.Context, orgID OrganizationID, id ServerID, after time.Time) (*LiveMetrics, error)

	Exec(ctx context.Context, orgID OrganizationID, id ServerID, argv []string, stdout, stderr io.Writer) (exitCode int, err error)

	Put(ctx context.Context, orgID OrganizationID, id ServerID, upload *Upload) error

	StartJob(ctx context.Context, orgID OrganizationID, job *Job) error

	CancelJob(ctx context.Context, orgID OrganizationID, id JobID) (*Job, error)

	Upgrade(ctx context.Context, orgID OrganizationID, id ServerID) error

	Upkeep(ctx context.Context, orgID OrganizationID, id ServerID) (*Upkeep, error)

	InstallUpdates(ctx context.Context, orgID OrganizationID, id ServerID) (*Job, error)

	Reboot(ctx context.Context, orgID OrganizationID, id ServerID) error

	Apps(orgID OrganizationID, id ServerID) AppRunner

	WatchBaseline(ctx context.Context, orgID OrganizationID, id ServerID, report func([]*BaselineReport) error) error

	WatchNetwork(ctx context.Context, orgID OrganizationID, id ServerID, report func(*NetworkReport) error) error
}

type AgentInstall struct {
	Join string `json:"join"`

	Args []string `json:"args"`

	CloudInit string `json:"cloudInit"`

	RootKey string `json:"-"`

	OneLiner        string `json:"oneLiner,omitempty"`
	OfflineOneLiner string `json:"offlineOneLiner"`
}

type AgentInfo struct {
	Hostname     string          `json:"hostname"`
	OS           string          `json:"os"`
	Kernel       string          `json:"kernel"`
	Arch         string          `json:"arch"`
	AgentVersion string          `json:"agentVersion"`
	Protocol     int             `json:"protocol"`
	Docker       string          `json:"docker,omitempty"`
	Carriers     []CarrierStatus `json:"carriers"`
}

type Upload struct {
	Path   string
	Mode   fs.FileMode
	Size   int64
	SHA256 string
	Body   io.Reader
}
