// Package multipass makes servers as local Ubuntu VMs with Canonical's
// Multipass, so deploykit can be developed without a cloud account.
package multipass

import "github.com/deploykitdev/deploykit"

var _ deploykit.Provider = (*Provider)(nil)

type Provider struct {
	// Path is the multipass executable, looked up in PATH if it has no
	// slash. Defaults to "multipass".
	Path string
}

func NewProvider() *Provider {
	return &Provider{Path: "multipass"}
}

func (p *Provider) Info() deploykit.ProviderInfo {
	return deploykit.ProviderInfo{
		Name:         "multipass",
		Title:        "Multipass",
		Capabilities: []deploykit.Capability{deploykit.CapabilityServers},
		Fields:       []deploykit.CredentialField{},
	}
}

func (p *Provider) Connect(deploykit.Credentials) deploykit.Cloud {
	return &Cloud{path: p.Path}
}
