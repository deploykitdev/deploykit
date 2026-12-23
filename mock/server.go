package mock

import (
	"context"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.ServerService = (*ServerService)(nil)

type ServerService struct {
	FindServerByIDFn        func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error)
	FindServersFn           func(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error)
	FindServersInProgressFn func(ctx context.Context) ([]*deploykit.Server, error)
	CreateServerFn          func(ctx context.Context, orgID deploykit.OrganizationID, server *deploykit.Server) error
	UpdateServerFn          func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error)
	DeleteServerFn          func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, status deploykit.ServerStatus) error
}

func (s *ServerService) FindServerByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	return s.FindServerByIDFn(ctx, orgID, id)
}

func (s *ServerService) FindServers(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
	return s.FindServersFn(ctx, orgID, filter)
}

func (s *ServerService) FindServersInProgress(ctx context.Context) ([]*deploykit.Server, error) {
	return s.FindServersInProgressFn(ctx)
}

func (s *ServerService) CreateServer(ctx context.Context, orgID deploykit.OrganizationID, server *deploykit.Server) error {
	return s.CreateServerFn(ctx, orgID, server)
}

func (s *ServerService) UpdateServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
	return s.UpdateServerFn(ctx, orgID, id, upd)
}

func (s *ServerService) DeleteServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, status deploykit.ServerStatus) error {
	return s.DeleteServerFn(ctx, orgID, id, status)
}
