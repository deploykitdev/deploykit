package deploykit

import (
	"context"
	"net/netip"
	"time"
)

// MaxServerNameLen is the longest name a server can have, in characters:
// a hostname's label.
const MaxServerNameLen = 63

type Server struct {
	ID             ServerID       `json:"id"`
	OrganizationID OrganizationID `json:"organizationId"`

	ConnectionID ConnectionID `json:"connectionId,omitzero"`

	// Name is the server's hostname: lower-case letters, digits and
	// hyphens, unique in its organization.
	Name string `json:"name"`

	Region string `json:"region,omitempty"`
	Size   string `json:"size,omitempty"`

	Status ServerStatus `json:"status"`

	// CloudID is the provider's ID for the server, once it has made it.
	CloudID string `json:"cloudId,omitempty"`

	IPv4 netip.Addr `json:"ipv4,omitzero"`
	IPv6 netip.Addr `json:"ipv6,omitzero"`

	SSHPort    int `json:"sshPort,omitempty"`
	ListenPort int `json:"listenPort,omitempty"`

	AgentVersion       string `json:"agentVersion,omitempty"`
	FailedAgentVersion string `json:"failedAgentVersion,omitempty"`

	ConnectedAt time.Time `json:"connectedAt,omitzero"`

	Via Carrier `json:"via,omitempty"`

	Carriers []CarrierStatus `json:"carriers,omitempty"`

	SecurityUpdates bool              `json:"securityUpdates"`
	Baseline        []*BaselineReport `json:"-"`

	NetworkAddress  netip.Addr     `json:"networkAddress"`
	Network         *NetworkReport `json:"-"`
	NetworkSighting netip.AddrPort `json:"-"`

	AgentKey string `json:"-"`

	AgentPins []string `json:"-"`

	JoinNonce     []byte    `json:"-"`
	JoinExpiresAt time.Time `json:"joinExpiresAt,omitzero"`

	SSHHostKey string `json:"-"`

	// Problem is why the server failed, while Status is ServerFailed, and
	// nil otherwise. Transports render it; it holds no Fields.
	Problem *Error `json:"-"`

	// Attempts counts the tries at the current status that failed and
	// will be retried, and NextAttemptAt is when the worker tries again;
	// zero means at once. A change of status resets both.
	Attempts      int       `json:"attempts"`
	NextAttemptAt time.Time `json:"nextAttemptAt,omitzero"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (Server) IDPrefix() string { return "srv" }

type ServerID = ID[Server]

func (s *Server) Validate() error {
	var v Invalid
	v.Required("name", s.Name, "server|Enter a name.")
	v.MaxRunes("name", s.Name, MaxServerNameLen)
	if s.Name != "" && !isHostnameLabel(s.Name) {
		v.Add("name", FieldInvalid, "Use lower-case letters, digits and hyphens, starting and ending with a letter or digit.")
	}
	if !s.ConnectionID.IsZero() {
		v.Required("region", s.Region, "Choose a region.")
		v.Required("size", s.Size, "Choose a size.")
	}
	validatePort(&v, "sshPort", s.SSHPort)
	validatePort(&v, "listenPort", s.ListenPort)
	if !s.Status.Valid() {
		v.Add("status", FieldInvalid, "Choose a server status.")
	}
	if s.Via != "" && !s.Via.Valid() {
		v.Add("via", FieldInvalid, "Choose a carrier.")
	}
	return v.Err()
}

func validatePort(v *Invalid, field string, port int) {
	if port < 0 || port > maxPort {
		v.Add(field, FieldInvalid, "Use a port from {min} to {max}.", Params{"min": 1, "max": maxPort})
	}
}

const maxPort = 65535

func isHostnameLabel(s string) bool {
	for i := range len(s) {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		case c == '-' && i != 0 && i != len(s)-1:
		default:
			return false
		}
	}
	return true
}

// ServerStatus is where a server is in its life at the provider.
type ServerStatus string

const (
	// ServerCreating is recorded and not yet made at the provider.
	ServerCreating ServerStatus = "creating"

	// ServerStarting is made at the provider and not yet running.
	ServerStarting ServerStatus = "starting"

	ServerRunning ServerStatus = "running"

	ServerReady ServerStatus = "ready"

	// ServerFailed couldn't be made or deleted; Problem says why. It can
	// still be deleted.
	ServerFailed ServerStatus = "failed"

	// ServerDeleting is being deleted at the provider, and is forgotten
	// once it is.
	ServerDeleting ServerStatus = "deleting"
)

func (s ServerStatus) Valid() bool {
	switch s {
	case ServerCreating, ServerStarting, ServerRunning, ServerReady, ServerFailed, ServerDeleting:
		return true
	}
	return false
}

// InProgress reports whether the provisioning worker still has to move a
// server in this status on.
func (s ServerStatus) InProgress() bool {
	return s == ServerCreating || s == ServerStarting || s == ServerDeleting
}

// CanChangeServers reports whether actor may make and delete their
// organization's servers, which its providers bill it for.
func CanChangeServers(actor *Member) bool {
	return actor.Role.AtLeast(RoleAdmin)
}

type ServerService interface {
	// FindServerByID retrieves a server of orgID. Returns ENOTFOUND if
	// orgID has none with id.
	FindServerByID(ctx context.Context, orgID OrganizationID, id ServerID) (*Server, error)

	// FindServers retrieves the servers of orgID that match filter,
	// oldest first, and the total count of those matching, which may
	// differ from the number returned if filter.Limit is set. The zero
	// orgID matches none.
	FindServers(ctx context.Context, orgID OrganizationID, filter ServerFilter) ([]*Server, int, error)

	FindServersInProgress(ctx context.Context) ([]*Server, error)

	CreateServer(ctx context.Context, orgID OrganizationID, server *Server) error

	// UpdateServer updates a server of orgID. Returns the server's new
	// state even if an error occurs. Returns ENOTFOUND if orgID has none
	// with id, and ECONFLICT, changing nothing, if upd.IfStatus is set
	// and the server's status is another.
	UpdateServer(ctx context.Context, orgID OrganizationID, id ServerID, upd ServerUpdate) (*Server, error)

	// DeleteServer forgets a server of orgID while its status is status;
	// it doesn't touch the provider. Returns ENOTFOUND if orgID has none
	// with id, and ECONFLICT, changing nothing, if its status is another.
	DeleteServer(ctx context.Context, orgID OrganizationID, id ServerID, status ServerStatus) error
}

type ServerFilter struct {
	ID           *ServerID     `json:"id"`
	ConnectionID *ConnectionID `json:"connectionId"`

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type ServerChange struct {
	SecurityUpdates *bool `json:"securityUpdates"`
}

type ServerUpdate struct {
	// IfStatus, if set, makes the update happen only while the server's
	// status is this one, so a change made meanwhile, such as a request
	// to delete it, is never overwritten.
	IfStatus *ServerStatus

	Status  *ServerStatus
	CloudID *string
	IPv4    *netip.Addr
	IPv6    *netip.Addr

	// Problem is kept only while the status is ServerFailed: another
	// status clears it.
	Problem *Error

	// Attempts and NextAttemptAt are reset by a change of Status, unless
	// set in the same update.
	Attempts      *int
	NextAttemptAt *time.Time

	SSHPort            *int
	ListenPort         *int
	AgentVersion       *string
	FailedAgentVersion *string
	ConnectedAt        *time.Time
	Via                *Carrier
	Carriers           *[]CarrierStatus
	AgentPins          *[]string
	SSHHostKey         *string
	SecurityUpdates    *bool
}

type ServerAgentService interface {
	FindAgentServer(ctx context.Context, id ServerID) (*Server, error)

	FindAgentServers(ctx context.Context, now time.Time) ([]*Server, error)

	EnrollAgent(ctx context.Context, orgID OrganizationID, id ServerID, nonce []byte, key string, now time.Time) (*Server, error)

	ReissueJoin(ctx context.Context, orgID OrganizationID, id ServerID, nonce []byte, expires time.Time) (*Server, error)
}

type Carrier string

const (
	CarrierDirect Carrier = "direct"

	CarrierSSH Carrier = "ssh"

	CarrierListen Carrier = "listen"
)

func (c Carrier) Valid() bool {
	switch c {
	case CarrierDirect, CarrierSSH, CarrierListen:
		return true
	}
	return false
}

type CarrierStatus struct {
	Carrier   Carrier `json:"carrier"`
	Available bool    `json:"available"`

	Problem *Error `json:"-"`
}
