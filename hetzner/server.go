package hetzner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"

	"github.com/deploykitdev/deploykit"
)

// serverLabel is the label that holds the ServerID a server was made for.
const serverLabel = "deploykit.dev/server"

// image is the Ubuntu LTS a server runs. Hetzner picks the build for the
// server type's architecture.
const image = "ubuntu-26.04"

type server struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	PublicNet struct {
		IPv4 *struct {
			IP string `json:"ip"`
		} `json:"ipv4"`
		IPv6 *struct {
			IP string `json:"ip"`
		} `json:"ipv6"`
	} `json:"public_net"`
}

func (c *Cloud) CreateServer(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
	if req.ID.IsZero() {
		return nil, errors.New("hetzner: create server: no ServerID")
	}
	body := map[string]any{
		"name":               req.Name,
		"server_type":        req.Size,
		"location":           req.Region,
		"image":              image,
		"start_after_create": true,
		"labels":             map[string]string{serverLabel: req.ID.String()},
	}
	if req.UserData != "" {
		body["user_data"] = req.UserData
	}
	if req.RootKey != "" {
		id, err := c.findOrCreateSSHKey(ctx, req.RootKey)
		if err != nil {
			return nil, err
		}
		body["ssh_keys"] = []int64{id}
	}
	var resp struct {
		Server server `json:"server"`
	}
	if err := c.do(ctx, http.MethodPost, "/servers", body, &resp); err != nil {
		return nil, err
	}
	return resp.Server.cloudServer()
}

func (c *Cloud) FindServer(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
	s, err := c.find(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.cloudServer()
}

func (c *Cloud) DeleteServer(ctx context.Context, id deploykit.ServerID) error {
	s, err := c.find(ctx, id)
	if err != nil {
		return err
	}
	err = c.do(ctx, http.MethodDelete, "/servers/"+strconv.FormatInt(s.ID, 10), nil, nil)
	if e, ok := errors.AsType[*apiError](err); ok && e.Code == "not_found" {
		return errServerNotFound
	}
	return err
}

var errServerNotFound = deploykit.Errorf(deploykit.ENOTFOUND, "Hetzner has no such server.")

// find returns the server labelled with id. Returns ENOTFOUND if there
// is none, and for the zero ID.
func (c *Cloud) find(ctx context.Context, id deploykit.ServerID) (*server, error) {
	if id.IsZero() {
		return nil, errServerNotFound
	}
	q := url.Values{"label_selector": {serverLabel + "==" + id.String()}}
	servers, err := list[server](ctx, c, "/servers", "servers", q)
	if err != nil {
		return nil, err
	}
	switch len(servers) {
	case 0:
		return nil, errServerNotFound
	case 1:
		return &servers[0], nil
	}
	return nil, fmt.Errorf("hetzner: %d servers labelled %s", len(servers), id)
}

func (s *server) cloudServer() (*deploykit.CloudServer, error) {
	cs := &deploykit.CloudServer{
		CloudID: strconv.FormatInt(s.ID, 10),
		Running: s.Status == "running",
	}
	if v4 := s.PublicNet.IPv4; v4 != nil && v4.IP != "" {
		addr, err := netip.ParseAddr(v4.IP)
		if err != nil {
			return nil, fmt.Errorf("hetzner: server %d: %w", s.ID, err)
		}
		cs.IPv4 = addr
	}
	if v6 := s.PublicNet.IPv6; v6 != nil && v6.IP != "" {
		addr, err := firstAddr(v6.IP)
		if err != nil {
			return nil, fmt.Errorf("hetzner: server %d: %w", s.ID, err)
		}
		cs.IPv6 = addr
	}
	return cs, nil
}

// firstAddr returns the ::1 address of a network such as "2001:db8::/64",
// which Hetzner gives a server and configures on it.
func firstAddr(network string) (netip.Addr, error) {
	p, err := netip.ParsePrefix(network)
	if err != nil {
		return netip.Addr{}, err
	}
	if !p.Addr().Is6() {
		return netip.Addr{}, fmt.Errorf("IPv6 network %q is IPv4", network)
	}
	a := p.Masked().Addr().As16()
	a[15] |= 1
	return netip.AddrFrom16(a), nil
}
