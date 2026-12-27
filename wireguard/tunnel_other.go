//go:build !linux

package wireguard

import (
	"context"
	"errors"
	"net/netip"

	"github.com/deploykitdev/deploykit"
)

type Tunnel struct{}

var _ deploykit.Tunnel = (*Tunnel)(nil)

func NewTunnel() *Tunnel { return &Tunnel{} }

func (*Tunnel) Close() error { return nil }

var errOnlyOnLinux = &deploykit.NetworkError{Problem: deploykit.NetworkNoWireGuard, Err: errors.ErrUnsupported}

func (*Tunnel) SetTunnel(context.Context, *deploykit.TunnelConfig) error { return errOnlyOnLinux }

func (*Tunnel) DeleteTunnel(context.Context) error { return nil }

func (*Tunnel) FindTunnelPeers(context.Context) ([]deploykit.TunnelPeer, error) { return nil, nil }

func (*Tunnel) FindLocalAddresses(context.Context) ([]netip.Addr, error) { return nil, nil }

func (*Tunnel) AskPeers(context.Context, netip.Addr, []netip.Addr) []netip.Addr { return nil }
