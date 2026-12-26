package mock

import (
	"context"
	"io"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.AgentService = (*AgentService)(nil)

type AgentService struct {
	CreateServerFn   func(ctx context.Context, orgID deploykit.OrganizationID, server *deploykit.Server) error
	ReissueJoinFn    func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error)
	InstallFn        func(server *deploykit.Server, fallbackURL string) (*deploykit.AgentInstall, error)
	DisconnectFn     func(orgID deploykit.OrganizationID, id deploykit.ServerID)
	InfoFn           func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.AgentInfo, error)
	LiveMetricsFn    func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, after time.Time) (*deploykit.LiveMetrics, error)
	ExecFn           func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, argv []string, stdout, stderr io.Writer) (int, error)
	PutFn            func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upload *deploykit.Upload) error
	StartJobFn       func(ctx context.Context, orgID deploykit.OrganizationID, job *deploykit.Job) error
	CancelJobFn      func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID) (*deploykit.Job, error)
	UpgradeFn        func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error
	UpkeepFn         func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Upkeep, error)
	InstallUpdatesFn func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Job, error)
	RebootFn         func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error
	AppsFn           func(orgID deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner
	WatchBaselineFn  func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func([]*deploykit.BaselineReport) error) error
	WatchNetworkFn   func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error
}

func (s *AgentService) CreateServer(ctx context.Context, orgID deploykit.OrganizationID, server *deploykit.Server) error {
	return s.CreateServerFn(ctx, orgID, server)
}

func (s *AgentService) ReissueJoin(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	return s.ReissueJoinFn(ctx, orgID, id)
}

func (s *AgentService) Install(server *deploykit.Server, fallbackURL string) (*deploykit.AgentInstall, error) {
	return s.InstallFn(server, fallbackURL)
}

func (s *AgentService) Disconnect(orgID deploykit.OrganizationID, id deploykit.ServerID) {
	s.DisconnectFn(orgID, id)
}

func (s *AgentService) Info(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.AgentInfo, error) {
	return s.InfoFn(ctx, orgID, id)
}

func (s *AgentService) LiveMetrics(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, after time.Time) (*deploykit.LiveMetrics, error) {
	return s.LiveMetricsFn(ctx, orgID, id, after)
}

func (s *AgentService) Exec(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, argv []string, stdout, stderr io.Writer) (int, error) {
	return s.ExecFn(ctx, orgID, id, argv, stdout, stderr)
}

func (s *AgentService) Put(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upload *deploykit.Upload) error {
	return s.PutFn(ctx, orgID, id, upload)
}

func (s *AgentService) StartJob(ctx context.Context, orgID deploykit.OrganizationID, job *deploykit.Job) error {
	return s.StartJobFn(ctx, orgID, job)
}

func (s *AgentService) CancelJob(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID) (*deploykit.Job, error) {
	return s.CancelJobFn(ctx, orgID, id)
}

func (s *AgentService) Upgrade(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	return s.UpgradeFn(ctx, orgID, id)
}

func (s *AgentService) Upkeep(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Upkeep, error) {
	return s.UpkeepFn(ctx, orgID, id)
}

func (s *AgentService) InstallUpdates(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Job, error) {
	return s.InstallUpdatesFn(ctx, orgID, id)
}

func (s *AgentService) Reboot(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	return s.RebootFn(ctx, orgID, id)
}

func (s *AgentService) Apps(orgID deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
	return s.AppsFn(orgID, id)
}

func (s *AgentService) WatchNetwork(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error {
	return s.WatchNetworkFn(ctx, orgID, id, report)
}

func (s *AgentService) WatchBaseline(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func([]*deploykit.BaselineReport) error) error {
	return s.WatchBaselineFn(ctx, orgID, id, report)
}
