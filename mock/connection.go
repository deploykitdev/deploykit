package mock

import (
	"context"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.ConnectionService = (*ConnectionService)(nil)

type ConnectionService struct {
	FindConnectionByIDFn        func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (*deploykit.Connection, error)
	FindConnectionsFn           func(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ConnectionFilter) ([]*deploykit.Connection, int, error)
	CreateConnectionFn          func(ctx context.Context, orgID deploykit.OrganizationID, conn *deploykit.Connection, creds deploykit.Credentials) error
	UpdateConnectionFn          func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID, upd deploykit.ConnectionUpdate) (*deploykit.Connection, error)
	DeleteConnectionFn          func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) error
	FindConnectionCredentialsFn func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (deploykit.Credentials, error)
}

func (s *ConnectionService) FindConnectionByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (*deploykit.Connection, error) {
	return s.FindConnectionByIDFn(ctx, orgID, id)
}

func (s *ConnectionService) FindConnections(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ConnectionFilter) ([]*deploykit.Connection, int, error) {
	return s.FindConnectionsFn(ctx, orgID, filter)
}

func (s *ConnectionService) CreateConnection(ctx context.Context, orgID deploykit.OrganizationID, conn *deploykit.Connection, creds deploykit.Credentials) error {
	return s.CreateConnectionFn(ctx, orgID, conn, creds)
}

func (s *ConnectionService) UpdateConnection(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID, upd deploykit.ConnectionUpdate) (*deploykit.Connection, error) {
	return s.UpdateConnectionFn(ctx, orgID, id, upd)
}

func (s *ConnectionService) DeleteConnection(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) error {
	return s.DeleteConnectionFn(ctx, orgID, id)
}

func (s *ConnectionService) FindConnectionCredentials(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (deploykit.Credentials, error) {
	return s.FindConnectionCredentialsFn(ctx, orgID, id)
}
