package deploykit

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	NetworkInterface = "deploykit0"
	NetworkPort      = 51830
	ObserverPort     = 51831

	firstPortOfItsOwn = 52000
)

const (
	MaxNetworkEndpoints  = 8
	maxObservedEndpoints = 3
	maxNetworkOutputLen  = 4 << 10
)

var (
	PrivateRange = netip.MustParsePrefix("10.93.0.0/16")

	serverAddresses = netip.MustParsePrefix("10.93.0.0/20")

	carrierRange = netip.MustParsePrefix("100.64.0.0/10")
)

func NextServerAddress(taken []netip.Addr) (netip.Addr, error) {
	used := map[netip.Addr]bool{}
	for _, a := range taken {
		used[a] = true
	}
	for a := serverAddresses.Addr().Next(); serverAddresses.Contains(a.Next()); a = a.Next() {
		if !used[a] {
			return a, nil
		}
	}
	return netip.Addr{}, Errorf(ECONFLICT, "This organization has as many servers as its private network can hold.")
}

type NetworkSpec struct {
	Address  netip.Addr       `json:"address"`
	Port     uint16           `json:"port"`
	Peers    []NetworkPeer    `json:"peers,omitempty"`
	Observer *NetworkObserver `json:"observer,omitempty"`
}

type NetworkObserver struct {
	Key     NetworkKey `json:"key"`
	Address string     `json:"address"`
}

func (o *NetworkObserver) ReachedLike(deploykitURL string) *NetworkObserver {
	host, port, _ := net.SplitHostPort(o.Address)
	u, err := url.Parse(deploykitURL)
	if host != "" || err != nil {
		return o
	}
	return &NetworkObserver{Key: o.Key, Address: net.JoinHostPort(u.Hostname(), port)}
}

type Sighting struct {
	Key    NetworkKey
	From   netip.AddrPort
	SentAt time.Time
}

type NetworkPeer struct {
	ServerID  ServerID         `json:"serverId"`
	Address   netip.Addr       `json:"address"`
	Key       NetworkKey       `json:"key"`
	Endpoints []netip.AddrPort `json:"endpoints"`
}

func NewNetworkSpec(server *Server, others []*Server, observer *NetworkObserver) *NetworkSpec {
	reported := reportedBy(others)
	spec := &NetworkSpec{Address: server.NetworkAddress, Port: portOf(server, others, reported), Observer: observer}
	for _, x := range others {
		if x.ID == server.ID || x.Network == nil || x.Network.Key == "" || x.Status == ServerDeleting {
			continue
		}
		claimsToBeTheObserver := observer != nil && x.Network.Key == observer.Key
		if claimsToBeTheObserver {
			continue
		}
		spec.Peers = append(spec.Peers, NetworkPeer{
			ServerID:  x.ID,
			Address:   x.NetworkAddress,
			Key:       x.Network.Key,
			Endpoints: endpointsOf(x, reported[x.ID]),
		})
	}
	return spec
}

func portOf(server *Server, others []*Server, reported map[ServerID][]netip.AddrPort) uint16 {
	portOfItsOwn := firstPortOfItsOwn + binary.BigEndian.Uint16(server.NetworkAddress.AsSlice()[2:])
	alreadyMoved := server.Network != nil && server.Network.Port == portOfItsOwn
	if alreadyMoved {
		return portOfItsOwn
	}
	reportedAt := map[netip.Addr]bool{}
	for _, e := range reported[server.ID] {
		reportedAt[e.Addr()] = true
	}
	for _, x := range others {
		isOlder := bytes.Compare(x.ID[:], server.ID[:]) < 0
		if isOlder && shareARouter(server, x, reportedAt, reported[x.ID]) {
			return portOfItsOwn
		}
	}
	return NetworkPort
}

func shareARouter(a, b *Server, reportedA map[netip.Addr]bool, reportedB []netip.AddrPort) bool {
	seenA, seenB := a.NetworkSighting.Addr(), b.NetworkSighting.Addr()
	if isPublicIPv4(seenA) || isPublicIPv4(seenB) {
		return seenA == seenB
	}
	return slices.ContainsFunc(reportedB, func(e netip.AddrPort) bool { return reportedA[e.Addr()] })
}

func isPublicIPv4(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && !a.IsPrivate() && !carrierRange.Contains(a)
}

func reportedBy(servers []*Server) map[ServerID][]netip.AddrPort {
	now, before := map[ServerID][]netip.AddrPort{}, map[ServerID][]netip.AddrPort{}
	for _, x := range servers {
		if x.Network == nil {
			continue
		}
		at := now
		if x.ConnectedAt.IsZero() {
			at = before
		}
		believed := map[ServerID]bool{x.ID: true}
		for _, p := range x.Network.Peers {
			if p.Endpoint.IsValid() && !believed[p.ServerID] {
				believed[p.ServerID] = true
				at[p.ServerID] = append(at[p.ServerID], p.Endpoint)
			}
		}
	}
	for id, endpoints := range before {
		now[id] = append(now[id], endpoints...)
	}
	return now
}

func endpointsOf(server *Server, reported []netip.AddrPort) []netip.AddrPort {
	var endpoints []netip.AddrPort
	add := func(e netip.AddrPort, most int) {
		if !slices.Contains(endpoints, e) && len(endpoints) < most {
			endpoints = append(endpoints, e)
		}
	}
	for _, a := range []netip.Addr{server.IPv4, server.IPv6} {
		if a.IsValid() {
			add(netip.AddrPortFrom(a, cmp.Or(server.Network.Port, NetworkPort)), MaxNetworkEndpoints)
		}
	}
	public := len(endpoints)
	if server.NetworkSighting.IsValid() {
		add(server.NetworkSighting, public+maxObservedEndpoints)
	}
	for _, e := range reported {
		add(e, public+maxObservedEndpoints)
	}
	for _, e := range server.Network.Endpoints {
		add(e, MaxNetworkEndpoints)
	}
	return endpoints
}

func (s *NetworkSpec) Validate() error {
	if s.Port == 0 {
		return errors.New("network spec: no port")
	}
	if !PrivateRange.Contains(s.Address) {
		return fmt.Errorf("network spec: address %s is outside %s", s.Address, PrivateRange)
	}
	addresses, keys := map[netip.Addr]bool{s.Address: true}, map[NetworkKey]bool{}
	for _, p := range s.Peers {
		if !PrivateRange.Contains(p.Address) || addresses[p.Address] {
			return fmt.Errorf("network spec: %s: address %s is taken, or outside %s", p.ServerID, p.Address, PrivateRange)
		}
		if !p.Key.Valid() || keys[p.Key] {
			return fmt.Errorf("network spec: %s: key %q is taken, or no key", p.ServerID, p.Key)
		}
		addresses[p.Address], keys[p.Key] = true, true
	}
	if o := s.Observer; o != nil {
		if !o.Key.Valid() || keys[o.Key] {
			return fmt.Errorf("network spec: observer: key %q is taken, or no key", o.Key)
		}
		if _, _, err := net.SplitHostPort(o.Address); err != nil {
			return fmt.Errorf("network spec: observer: %w", err)
		}
	}
	return nil
}

type NetworkKey string

func (k NetworkKey) Valid() bool {
	b, err := base64.StdEncoding.DecodeString(string(k))
	spelledItsOnlyWay := base64.StdEncoding.EncodeToString(b) == string(k)
	return err == nil && len(b) == networkKeyLen && spelledItsOnlyWay
}

const networkKeyLen = 32

type NetworkSecret []byte

func (NetworkSecret) Format(s fmt.State, _ rune) { io.WriteString(s, "[network secret]") }

func (s NetworkSecret) Key() (NetworkKey, error) {
	private, err := ecdh.X25519().NewPrivateKey(s)
	if err != nil {
		return "", errors.New("network secret: not a key")
	}
	return NetworkKey(base64.StdEncoding.EncodeToString(private.PublicKey().Bytes())), nil
}

type NetworkReport struct {
	Key       NetworkKey       `json:"key"`
	Port      uint16           `json:"port,omitempty"`
	Endpoints []netip.AddrPort `json:"endpoints,omitempty"`

	Problem NetworkProblem `json:"problem,omitempty"`
	Output  string         `json:"output,omitempty"`

	Peers []PeerReport `json:"peers,omitempty"`
}

type PeerReport struct {
	ServerID ServerID       `json:"serverId"`
	State    PeerState      `json:"state"`
	Since    time.Time      `json:"since"`
	Endpoint netip.AddrPort `json:"endpoint,omitzero"`
}

func (r *NetworkReport) Understood() bool {
	return r.Key.Valid() && !slices.ContainsFunc(r.Peers, func(p PeerReport) bool { return !p.State.Valid() })
}

func (r *NetworkReport) cutOutput() {
	if len(r.Output) > maxNetworkOutputLen {
		r.Output = strings.ToValidUTF8(r.Output[:maxNetworkOutputLen], "")
	}
}

func (r *NetworkReport) TellsOthersTheSameAs(last *NetworkReport) bool {
	heardFrom := func(r *NetworkReport) map[ServerID]netip.AddrPort {
		heard := map[ServerID]netip.AddrPort{}
		for _, p := range r.Peers {
			if p.Endpoint.IsValid() {
				heard[p.ServerID] = p.Endpoint
			}
		}
		return heard
	}
	if last == nil || r.Key != last.Key || r.Port != last.Port || !slices.Equal(r.Endpoints, last.Endpoints) {
		return false
	}
	before := heardFrom(last)
	for id, endpoint := range heardFrom(r) {
		if before[id] != endpoint {
			return false
		}
	}
	return true
}

type PeerState string

const (
	PeerConnecting  PeerState = "connecting"
	PeerConnected   PeerState = "connected"
	PeerUnreachable PeerState = "unreachable"
)

func (s PeerState) Valid() bool {
	return s == PeerConnecting || s == PeerConnected || s == PeerUnreachable
}

type NetworkProblem string

const (
	NetworkNoWireGuard  NetworkProblem = "no_wireguard"
	NetworkNoFirewall   NetworkProblem = "no_firewall"
	NetworkPortTaken    NetworkProblem = "port_taken"
	NetworkAddressTaken NetworkProblem = "address_taken"
	NetworkNotSet       NetworkProblem = "not_set"
)

func (r *NetworkReport) ProblemMessage() (Text, Params) {
	switch r.Problem {
	case NetworkNoWireGuard:
		return "The server's kernel has no WireGuard, which joins it to your other servers.", nil
	case NetworkNoFirewall:
		return "The server can't protect the private network, because nftables is missing or refuses its rules.", nil
	case NetworkPortTaken:
		return "Another program on the server uses UDP port {port}, which the private network needs.", Params{"port": int(cmp.Or(r.Port, NetworkPort))}
	case NetworkAddressTaken:
		return "The server is already connected to another network that uses the addresses {range}.", Params{"range": Verbatim(PrivateRange.String())}
	}
	return "The server couldn't set up its part of the private network.", nil
}

type NetworkError struct {
	Problem NetworkProblem
	Err     error
}

func (e *NetworkError) Error() string { return fmt.Sprintf("%s: %v", e.Problem, e.Err) }

func (e *NetworkError) Unwrap() error { return e.Err }

type NetworkRunner interface {
	ApplyNetwork(spec *NetworkSpec) error

	WatchNetwork(ctx context.Context, report func(*NetworkReport) error) error
}

type Tunnel interface {
	SetTunnel(ctx context.Context, want *TunnelConfig) error

	DeleteTunnel(ctx context.Context) error

	FindTunnelPeers(ctx context.Context) ([]TunnelPeer, error)

	AskPeers(ctx context.Context, from netip.Addr, peers []netip.Addr) (asked []netip.Addr)

	FindLocalAddresses(ctx context.Context) ([]netip.Addr, error)
}

type TunnelConfig struct {
	Secret   NetworkSecret
	Address  netip.Addr
	Port     uint16
	Peers    []TunnelPeerConfig
	Observer *NetworkObserver
}

type TunnelPeerConfig struct {
	Key     NetworkKey
	Address netip.Addr
	TryAt   netip.AddrPort
	Renew   bool
}

type TunnelPeer struct {
	Key           NetworkKey
	Endpoint      netip.AddrPort
	LastHandshake time.Time
	Received      int64
}

type NetworkStore interface {
	LoadNetwork() (*NetworkRecord, error)

	SaveNetwork(record *NetworkRecord) error
}

type NetworkRecord struct {
	Secret NetworkSecret `json:"secret"`
	Spec   *NetworkSpec  `json:"spec"`
}
