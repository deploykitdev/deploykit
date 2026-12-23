package deploykit

import (
	"context"
	"time"
)

// MaxConnectionNameLen is the longest name a connection can have, in
// characters.
const MaxConnectionNameLen = 100

// MaxCredentialLen is the longest value a credential can have, in bytes.
const MaxCredentialLen = 4096

// Connection is an organization's account at a provider, which deploykit
// acts in with the credentials stored with it. The credentials are not
// part of it: they are written only with CreateConnection and
// UpdateConnection, and read only with FindConnectionCredentials, by the
// code that calls the provider.
type Connection struct {
	ID             ConnectionID   `json:"id"`
	OrganizationID OrganizationID `json:"organizationId"`

	// Provider is the provider's ProviderInfo.Name.
	Provider string `json:"provider"`

	// Name tells the organization's connections apart: "Hetzner, client A".
	Name string `json:"name"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (Connection) IDPrefix() string { return "conn" }

type ConnectionID = ID[Connection]

func (c *Connection) Validate() error {
	var v Invalid
	v.Required("provider", c.Provider, "Choose a provider.")
	v.Required("name", c.Name, "connection|Enter a name.")
	v.MaxRunes("name", c.Name, MaxConnectionNameLen)
	return v.Err()
}

// Credentials are what a provider needs to act in an account, by the
// keys of its ProviderInfo.Fields. Storage keeps them sealed, and the API
// never returns them.
type Credentials map[string]string

// CanChangeConnections reports whether actor may connect, change and
// disconnect their organization's accounts at providers.
func CanChangeConnections(actor *Member) bool {
	return actor.Role.AtLeast(RoleAdmin)
}

type ConnectionService interface {
	// FindConnectionByID retrieves a connection of orgID. Returns
	// ENOTFOUND if orgID has none with id.
	FindConnectionByID(ctx context.Context, orgID OrganizationID, id ConnectionID) (*Connection, error)

	// FindConnections retrieves the connections of orgID that match
	// filter, oldest first, and the total count of those matching, which
	// may differ from the number returned if filter.Limit is set. The zero
	// orgID matches none.
	FindConnections(ctx context.Context, orgID OrganizationID, filter ConnectionFilter) ([]*Connection, int, error)

	// CreateConnection creates conn in orgID with creds, sealed, and sets
	// its ID, OrganizationID and timestamps. The name is trimmed of
	// surrounding space first. Returns ENOTFOUND if the organization does
	// not exist.
	CreateConnection(ctx context.Context, orgID OrganizationID, conn *Connection, creds Credentials) error

	// UpdateConnection updates a connection of orgID, replacing its
	// credentials if upd.Credentials isn't nil. Returns the connection's
	// new state even if an error occurs. Returns ENOTFOUND if orgID has
	// none with id.
	UpdateConnection(ctx context.Context, orgID OrganizationID, id ConnectionID, upd ConnectionUpdate) (*Connection, error)

	// DeleteConnection permanently deletes a connection of orgID and its
	// credentials. Returns ENOTFOUND if orgID has none with id, and
	// ECONFLICT while any server was made with it.
	DeleteConnection(ctx context.Context, orgID OrganizationID, id ConnectionID) error

	// FindConnectionCredentials returns the credentials of a connection
	// of orgID, unsealed. Returns ENOTFOUND if orgID has none with id.
	FindConnectionCredentials(ctx context.Context, orgID OrganizationID, id ConnectionID) (Credentials, error)
}

type ConnectionFilter struct {
	ID *ConnectionID `json:"id"`

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type ConnectionUpdate struct {
	Name *string `json:"name"`

	// Credentials, if not nil, replace the connection's.
	Credentials Credentials `json:"credentials"`
}
