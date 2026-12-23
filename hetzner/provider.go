// Package hetzner connects deploykit to Hetzner Cloud, through its API
// at https://docs.hetzner.cloud/.
package hetzner

import (
	"net/http"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.Provider = (*Provider)(nil)

type Provider struct {
	// BaseURL is the API's root, without a trailing slash. Defaults to
	// https://api.hetzner.cloud/v1.
	BaseURL string

	// HTTPClient sends every request. Defaults to a client that gives up
	// on a request after 30 seconds.
	HTTPClient *http.Client
}

func NewProvider() *Provider {
	return &Provider{
		BaseURL:    "https://api.hetzner.cloud/v1",
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

func (p *Provider) Info() deploykit.ProviderInfo {
	return deploykit.ProviderInfo{
		Name:         "hetzner",
		Title:        "Hetzner",
		Capabilities: []deploykit.Capability{deploykit.CapabilityServers},
		Fields:       []deploykit.CredentialField{{Key: "token", Secret: true}},
	}
}

func (p *Provider) Connect(creds deploykit.Credentials) deploykit.Cloud {
	return &Cloud{provider: p, token: creds["token"]}
}
