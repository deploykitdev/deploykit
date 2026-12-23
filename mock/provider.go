package mock

import (
	"context"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.Provider = (*Provider)(nil)

type Provider struct {
	InfoFn    func() deploykit.ProviderInfo
	ConnectFn func(creds deploykit.Credentials) deploykit.Cloud
}

func (p *Provider) Info() deploykit.ProviderInfo {
	return p.InfoFn()
}

func (p *Provider) Connect(creds deploykit.Credentials) deploykit.Cloud {
	return p.ConnectFn(creds)
}

var _ deploykit.ServerCloud = (*ServerCloud)(nil)

type ServerCloud struct {
	VerifyFn        func(ctx context.Context) error
	ServerOptionsFn func(ctx context.Context) (*deploykit.ServerOptions, error)
	CreateServerFn  func(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error)
	FindServerFn    func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error)
	DeleteServerFn  func(ctx context.Context, id deploykit.ServerID) error
}

func (c *ServerCloud) Verify(ctx context.Context) error {
	return c.VerifyFn(ctx)
}

func (c *ServerCloud) ServerOptions(ctx context.Context) (*deploykit.ServerOptions, error) {
	return c.ServerOptionsFn(ctx)
}

func (c *ServerCloud) CreateServer(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
	return c.CreateServerFn(ctx, req)
}

func (c *ServerCloud) FindServer(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
	return c.FindServerFn(ctx, id)
}

func (c *ServerCloud) DeleteServer(ctx context.Context, id deploykit.ServerID) error {
	return c.DeleteServerFn(ctx, id)
}
