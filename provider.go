package deploykit

import (
	"context"
	"maps"
	"net/netip"
	"slices"
)

// Capability is something a connection lets deploykit do at its
// provider.
type Capability string

const (
	CapabilityServers Capability = "servers"
)

// Provider is one kind of account deploykit can connect to, such as
// Hetzner.
type Provider interface {
	Info() ProviderInfo

	// Connect returns the account creds reach, without checking them:
	// Verify does. creds have passed ValidateCredentials.
	Connect(creds Credentials) Cloud
}

type ProviderInfo struct {
	// Name is the provider's key in the catalog and in every connection
	// made to it, so it never changes: "hetzner".
	Name string `json:"name"`

	// Title is the provider's own name, as it writes it: "Hetzner".
	Title string `json:"title"`

	// Capabilities are what the provider's Cloud implements, each one an
	// interface: CapabilityServers is ServerCloud.
	Capabilities []Capability `json:"capabilities"`

	// Fields are the credentials a connection needs, in the order a form
	// asks for them. None means the provider needs none.
	Fields []CredentialField `json:"fields"`
}

func (info ProviderInfo) Can(c Capability) bool {
	return slices.Contains(info.Capabilities, c)
}

type CredentialField struct {
	// Key names the value in Credentials and, as "credentials.<key>",
	// the field in errors.
	Key string `json:"key"`

	// Secret is true for a value a form should mask, such as a token, and
	// false for one that only identifies, such as an account ID.
	Secret bool `json:"secret"`
}

// Cloud is a provider's account, as one connection's credentials reach
// it. It implements an interface per capability its provider declares.
type Cloud interface {
	// Verify checks that the credentials work. Returns EINVALID if the
	// provider refuses them.
	Verify(ctx context.Context) error
}

// ServerCloud is CapabilityServers.
//
// Every server it makes is found by the ServerID it was made for, not by
// the provider's own ID, so a server made by a request whose answer was
// lost, as when deploykit stops mid-call, is found and never made twice.
type ServerCloud interface {
	Cloud

	ServerOptions(ctx context.Context) (*ServerOptions, error)

	// CreateServer makes a server for req and returns it as it stands,
	// which may be still starting. Returns ECONFLICT if a server was made
	// for req.ID already.
	CreateServer(ctx context.Context, req ServerRequest) (*CloudServer, error)

	// FindServer returns the server made for id. Returns ENOTFOUND if
	// there is none.
	FindServer(ctx context.Context, id ServerID) (*CloudServer, error)

	// DeleteServer deletes the server made for id, with its disks.
	// Returns ENOTFOUND if there is none.
	DeleteServer(ctx context.Context, id ServerID) error
}

// ServerRequest is a server for a ServerCloud to make, running the
// current Ubuntu LTS.
type ServerRequest struct {
	ID     ServerID
	Name   string
	Region string
	Size   string

	UserData string

	RootKey string
}

// CloudServer is a server as its provider reports it.
type CloudServer struct {
	// CloudID is the provider's ID for the server.
	CloudID string

	Running bool

	// IPv4 and IPv6 are the addresses deploykit reaches it at, public at
	// a cloud and private for a local VM, or zero for none yet.
	IPv4 netip.Addr
	IPv6 netip.Addr
}

type ServerOptions struct {
	Regions []Region `json:"regions"`
	Sizes   []Size   `json:"sizes"`

	// Currency is the ISO 4217 code of every price, or "" if the provider
	// charges nothing.
	Currency string `json:"currency,omitempty"`
}

// Size returns the size with id, if the options have it in region.
func (o *ServerOptions) Size(id, region string) (*SizeRegion, bool) {
	for i := range o.Sizes {
		if o.Sizes[i].ID != id {
			continue
		}
		for j := range o.Sizes[i].Regions {
			if o.Sizes[i].Regions[j].Region == region {
				return &o.Sizes[i].Regions[j], true
			}
		}
	}
	return nil, false
}

type Region struct {
	ID string `json:"id"`

	// Name is where the region is, as the provider writes it: "Falkenstein".
	Name string `json:"name"`

	// Country is the ISO 3166-1 alpha-2 code of its country, or "".
	Country string `json:"country,omitempty"`
}

type Size struct {
	ID       string `json:"id"`
	Arch     string `json:"arch"` // "amd64" or "arm64"
	CPUs     int    `json:"cpus"`
	MemoryMB int    `json:"memoryMb"`
	DiskGB   int    `json:"diskGb"`

	// Regions are where the provider makes this size, sold out or not.
	Regions []SizeRegion `json:"regions"`
}

type SizeRegion struct {
	Region string `json:"region"`

	// MonthlyPrice is what a month costs there, with the public address
	// every server gets, before tax, as a decimal
	// in ServerOptions.Currency: "4.51". "" if the provider charges
	// nothing.
	MonthlyPrice string `json:"monthlyPrice,omitempty"`

	SoldOut bool `json:"soldOut,omitempty"`
}

// Providers is the catalog of the providers an install can connect to.
type Providers struct {
	list []Provider
}

// NewProviders returns a catalog of ps, listed in that order. It panics
// if two share a name, a mistake in wiring.
func NewProviders(ps ...Provider) *Providers {
	seen := map[string]bool{}
	for _, p := range ps {
		name := p.Info().Name
		if seen[name] {
			panic("deploykit: two providers named " + name)
		}
		seen[name] = true
	}
	return &Providers{list: slices.Clone(ps)}
}

// Find returns the provider named name. Returns EINVALID on the field
// provider if the catalog has none.
func (p *Providers) Find(name string) (Provider, error) {
	for _, pr := range p.list {
		if pr.Info().Name == name {
			return pr, nil
		}
	}
	var v Invalid
	v.Add("provider", FieldInvalid, "Choose a provider this install can connect to.")
	return nil, v.Err()
}

func (p *Providers) Infos() []ProviderInfo {
	infos := make([]ProviderInfo, len(p.list))
	for i, pr := range p.list {
		infos[i] = pr.Info()
	}
	return infos
}

// ValidateCredentials checks that creds hold each of info's fields, and
// nothing else, naming each problem's field "credentials.<key>".
func ValidateCredentials(info ProviderInfo, creds Credentials) error {
	var v Invalid
	for _, f := range info.Fields {
		field := "credentials." + f.Key
		v.Required(field, creds[f.Key], "Enter a value.")
		v.MaxBytes(field, creds[f.Key], MaxCredentialLen, "Enter a shorter value.")
	}
	for _, key := range slices.Sorted(maps.Keys(creds)) {
		if !slices.ContainsFunc(info.Fields, func(f CredentialField) bool { return f.Key == key }) {
			v.Add("credentials", FieldInvalid, "Send only the credentials this provider asks for.")
			break
		}
	}
	return v.Err()
}
