package mock

import (
	"context"
	"net/netip"

	"github.com/deploykitdev/deploykit"
)

var (
	_ deploykit.AppService        = (*AppService)(nil)
	_ deploykit.DeploymentService = (*DeploymentService)(nil)
	_ deploykit.ServerAppService  = (*ServerAppService)(nil)
	_ deploykit.AppRunner         = (*AppRunner)(nil)
	_ deploykit.CatalogService    = (*CatalogService)(nil)
)

type AppService struct {
	FindAppByIDFn func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID) (*deploykit.App, error)
	FindAppsFn    func(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.AppFilter) ([]*deploykit.App, int, error)
	CreateAppFn   func(ctx context.Context, orgID deploykit.OrganizationID, app *deploykit.App, first *deploykit.Deployment, plan *deploykit.DeploymentPlan) error
	UpdateAppFn   func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID, upd deploykit.AppUpdate) (*deploykit.App, error)
	ForgetAppFn   func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID) error
}

func (s *AppService) FindAppByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID) (*deploykit.App, error) {
	return s.FindAppByIDFn(ctx, orgID, id)
}

func (s *AppService) FindApps(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.AppFilter) ([]*deploykit.App, int, error) {
	return s.FindAppsFn(ctx, orgID, filter)
}

func (s *AppService) CreateApp(ctx context.Context, orgID deploykit.OrganizationID, app *deploykit.App, first *deploykit.Deployment, plan *deploykit.DeploymentPlan) error {
	return s.CreateAppFn(ctx, orgID, app, first, plan)
}

func (s *AppService) UpdateApp(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID, upd deploykit.AppUpdate) (*deploykit.App, error) {
	return s.UpdateAppFn(ctx, orgID, id, upd)
}

func (s *AppService) ForgetApp(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID) error {
	return s.ForgetAppFn(ctx, orgID, id)
}

type ServerAppService struct {
	FindServerSpecFn func(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID) (*deploykit.ServerSpec, error)
	RecordAppStateFn func(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, state *deploykit.AppState) error
	RecordBaselineFn func(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, reports []*deploykit.BaselineReport) error
	RecordNetworkFn  func(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, report *deploykit.NetworkReport) (bool, error)
	RecordSightingFn func(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, key deploykit.NetworkKey, from netip.AddrPort) (bool, error)
}

func (s *ServerAppService) FindServerSpec(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID) (*deploykit.ServerSpec, error) {
	return s.FindServerSpecFn(ctx, orgID, serverID)
}

func (s *ServerAppService) RecordAppState(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, state *deploykit.AppState) error {
	return s.RecordAppStateFn(ctx, orgID, serverID, state)
}

func (s *ServerAppService) RecordBaseline(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, reports []*deploykit.BaselineReport) error {
	return s.RecordBaselineFn(ctx, orgID, serverID, reports)
}

func (s *ServerAppService) RecordNetwork(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, report *deploykit.NetworkReport) (bool, error) {
	return s.RecordNetworkFn(ctx, orgID, serverID, report)
}

func (s *ServerAppService) RecordSighting(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, key deploykit.NetworkKey, from netip.AddrPort) (bool, error) {
	return s.RecordSightingFn(ctx, orgID, serverID, key, from)
}

type AppRunner struct {
	ApplyFn      func(ctx context.Context, spec *deploykit.ServerSpec) error
	WatchAppsFn  func(ctx context.Context, report func([]*deploykit.AppState) error) error
	ReadLogsFn   func(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error
	FollowLogsFn func(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error
}

func (r *AppRunner) Apply(ctx context.Context, spec *deploykit.ServerSpec) error {
	return r.ApplyFn(ctx, spec)
}

func (r *AppRunner) WatchApps(ctx context.Context, report func([]*deploykit.AppState) error) error {
	return r.WatchAppsFn(ctx, report)
}

func (r *AppRunner) ReadLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	return r.ReadLogsFn(ctx, id, filter, each)
}

func (r *AppRunner) FollowLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	return r.FollowLogsFn(ctx, id, filter, each)
}

type CatalogService struct {
	FindCatalogFn func(ctx context.Context) (*deploykit.Catalog, error)
}

func (s *CatalogService) FindCatalog(ctx context.Context) (*deploykit.Catalog, error) {
	return s.FindCatalogFn(ctx)
}

type DeploymentService struct {
	FindDeploymentByIDFn func(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, id deploykit.DeploymentID) (*deploykit.Deployment, error)
	FindDeploymentsFn    func(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, filter deploykit.DeploymentFilter) ([]*deploykit.Deployment, int, error)
	FindDeploymentPlanFn func(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, id deploykit.DeploymentID) (*deploykit.DeploymentPlan, error)
	CreateDeploymentFn   func(ctx context.Context, orgID deploykit.OrganizationID, after deploykit.DeploymentID, next *deploykit.Deployment, plan *deploykit.DeploymentPlan) error
}

func (s *DeploymentService) FindDeploymentByID(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, id deploykit.DeploymentID) (*deploykit.Deployment, error) {
	return s.FindDeploymentByIDFn(ctx, orgID, appID, id)
}

func (s *DeploymentService) FindDeployments(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, filter deploykit.DeploymentFilter) ([]*deploykit.Deployment, int, error) {
	return s.FindDeploymentsFn(ctx, orgID, appID, filter)
}

func (s *DeploymentService) FindDeploymentPlan(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, id deploykit.DeploymentID) (*deploykit.DeploymentPlan, error) {
	return s.FindDeploymentPlanFn(ctx, orgID, appID, id)
}

func (s *DeploymentService) CreateDeployment(ctx context.Context, orgID deploykit.OrganizationID, after deploykit.DeploymentID, next *deploykit.Deployment, plan *deploykit.DeploymentPlan) error {
	return s.CreateDeploymentFn(ctx, orgID, after, next, plan)
}
