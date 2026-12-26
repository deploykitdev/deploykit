package wireguard

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/deploykitdev/deploykit"
)

const (
	keepalive = 25 * time.Second

	overhead   = 80
	usualMTU   = 1500
	smallMTU   = 1280
	addressLen = 32
)

var virtualLinks = []string{"bridge", "veth", "wireguard", "tun", "dummy", "vxlan", "ipip", "gre", "sit"}

type Tunnel struct {
	wg       *wgctrl.Client
	firewall []byte
}

var _ deploykit.Tunnel = (*Tunnel)(nil)

func NewTunnel() *Tunnel { return &Tunnel{} }

func (t *Tunnel) Close() error {
	if t.wg == nil {
		return nil
	}
	return t.wg.Close()
}

func (t *Tunnel) client() (*wgctrl.Client, error) {
	if t.wg != nil {
		return t.wg, nil
	}
	wg, err := wgctrl.New()
	if err != nil {
		return nil, noWireGuard(err)
	}
	t.wg = wg
	return wg, nil
}

func noWireGuard(err error) error {
	return &deploykit.NetworkError{Problem: deploykit.NetworkNoWireGuard, Err: err}
}

func (t *Tunnel) SetTunnel(ctx context.Context, want *deploykit.TunnelConfig) error {
	if err := checkRangeIsFree(); err != nil {
		return err
	}
	if err := t.setFirewall(ctx); err != nil {
		return err
	}
	link, err := setLink()
	if err != nil {
		return err
	}
	wg, err := t.client()
	if err != nil {
		return err
	}
	if err := setPeers(wg, want); err != nil {
		return err
	}
	if err := setAddress(link, want.Address); err != nil {
		return err
	}
	if link.Attrs().Flags&net.FlagUp == 0 {
		err := netlink.LinkSetUp(link)
		if errors.Is(err, unix.EADDRINUSE) {
			return portTaken(err)
		}
		if err != nil {
			return fmt.Errorf("turn on %s: %w", deploykit.NetworkInterface, err)
		}
	}
	return setRoute(link, want.Address)
}

func (t *Tunnel) DeleteTunnel(ctx context.Context) error {
	link, err := netlink.LinkByName(deploykit.NetworkInterface)
	if isNoLink(err) {
		return deleteFirewall(ctx)
	}
	if err != nil {
		return err
	}
	if err := netlink.LinkDel(link); err != nil && !isNoLink(err) {
		return fmt.Errorf("delete %s: %w", deploykit.NetworkInterface, err)
	}
	return deleteFirewall(ctx)
}

func (t *Tunnel) FindTunnelPeers(context.Context) ([]deploykit.TunnelPeer, error) {
	if _, err := netlink.LinkByName(deploykit.NetworkInterface); isNoLink(err) {
		return nil, nil
	}
	wg, err := t.client()
	if err != nil {
		return nil, err
	}
	device, err := wg.Device(deploykit.NetworkInterface)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", deploykit.NetworkInterface, err)
	}
	var peers []deploykit.TunnelPeer
	for _, p := range device.Peers {
		found := deploykit.TunnelPeer{Key: deploykit.NetworkKey(p.PublicKey.String()), LastHandshake: p.LastHandshakeTime}
		if p.Endpoint != nil {
			found.Endpoint = plain(p.Endpoint.AddrPort())
		}
		peers = append(peers, found)
	}
	return peers, nil
}

func (t *Tunnel) FindLocalAddresses(context.Context) ([]netip.Addr, error) {
	links, err := netlink.LinkList()
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	leadsOut, err := linksWithDefaultRoute()
	if err != nil {
		return nil, err
	}
	var addresses []netip.Addr
	for _, link := range links {
		if slices.Contains(virtualLinks, link.Type()) && !leadsOut[link.Attrs().Index] {
			continue
		}
		found, err := netlink.AddrList(link, netlink.FAMILY_ALL)
		if err != nil {
			return nil, fmt.Errorf("list addresses of %s: %w", link.Attrs().Name, err)
		}
		for _, a := range found {
			ip, ok := netip.AddrFromSlice(a.IP)
			ip = ip.Unmap()
			passing := a.Flags&(unix.IFA_F_TEMPORARY|unix.IFA_F_DEPRECATED|unix.IFA_F_TENTATIVE) != 0
			if ok && ip.IsGlobalUnicast() && !passing && !slices.Contains(addresses, ip) {
				addresses = append(addresses, ip)
			}
		}
	}
	return addresses, nil
}

func linksWithDefaultRoute() (map[int]bool, error) {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_ALL)
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	leadsOut := map[int]bool{}
	for _, r := range routes {
		if isDefault(r) {
			leadsOut[r.LinkIndex] = true
		}
	}
	return leadsOut, nil
}

func isDefault(r netlink.Route) bool {
	if r.Dst == nil {
		return true
	}
	ones, _ := r.Dst.Mask.Size()
	return ones == 0
}

func checkRangeIsFree() error {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes: %w", err)
	}
	ours := 0
	if link, err := netlink.LinkByName(deploykit.NetworkInterface); err == nil {
		ours = link.Attrs().Index
	}
	for _, r := range routes {
		if isDefault(r) || r.LinkIndex == ours && ours != 0 {
			continue
		}
		ip, ok := netip.AddrFromSlice(r.Dst.IP)
		ones, _ := r.Dst.Mask.Size()
		if ok && netip.PrefixFrom(ip.Unmap(), ones).Overlaps(deploykit.PrivateRange) {
			return &deploykit.NetworkError{Problem: deploykit.NetworkAddressTaken, Err: fmt.Errorf("there is a route to %s", r.Dst)}
		}
	}
	return nil
}

func setLink() (netlink.Link, error) {
	link, err := netlink.LinkByName(deploykit.NetworkInterface)
	if isNoLink(err) {
		attrs := netlink.NewLinkAttrs()
		attrs.Name = deploykit.NetworkInterface
		if err := netlink.LinkAdd(&netlink.Wireguard{LinkAttrs: attrs}); err != nil {
			err = fmt.Errorf("make %s: %w", deploykit.NetworkInterface, err)
			if errors.Is(err, unix.EOPNOTSUPP) {
				return nil, noWireGuard(err)
			}
			return nil, err
		}
		link, err = netlink.LinkByName(deploykit.NetworkInterface)
	}
	if err != nil {
		return nil, err
	}
	if mtu := min(max(outboundMTU(), smallMTU+overhead), usualMTU) - overhead; link.Attrs().MTU != mtu {
		if err := netlink.LinkSetMTU(link, mtu); err != nil {
			return nil, fmt.Errorf("set the MTU of %s: %w", deploykit.NetworkInterface, err)
		}
	}
	return link, nil
}

func isNoLink(err error) bool { return errors.As(err, new(netlink.LinkNotFoundError)) }

func outboundMTU() int {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_ALL)
	if err != nil {
		return usualMTU
	}
	smallest := 0
	for _, r := range routes {
		if !isDefault(r) {
			continue
		}
		link, err := netlink.LinkByIndex(r.LinkIndex)
		if err != nil {
			continue
		}
		if mtu := cmp.Or(r.MTU, link.Attrs().MTU); smallest == 0 || mtu < smallest {
			smallest = mtu
		}
	}
	return cmp.Or(smallest, usualMTU)
}

func setPeers(wg *wgctrl.Client, want *deploykit.TunnelConfig) error {
	secret, err := wgtypes.NewKey(want.Secret)
	if err != nil {
		return err
	}
	device, err := wg.Device(deploykit.NetworkInterface)
	if err != nil {
		return fmt.Errorf("read %s: %w", deploykit.NetworkInterface, err)
	}
	var change wgtypes.Config
	if device.PrivateKey != secret {
		change.PrivateKey = &secret
	}
	if device.ListenPort != deploykit.NetworkPort {
		change.ListenPort = new(deploykit.NetworkPort)
	}
	surplus := map[wgtypes.Key]wgtypes.Peer{}
	for _, p := range device.Peers {
		surplus[p.PublicKey] = p
	}
	for _, p := range want.Peers {
		key, err := parseKey(p.Key)
		if err != nil {
			return err
		}
		now, exists := surplus[key]
		delete(surplus, key)
		if peer, differs := changeOf(key, p, now, exists); differs {
			change.Peers = append(change.Peers, peer)
		}
	}
	for key := range surplus {
		change.Peers = append(change.Peers, wgtypes.PeerConfig{PublicKey: key, Remove: true})
	}
	if change.PrivateKey == nil && change.ListenPort == nil && len(change.Peers) == 0 {
		return nil
	}
	err = wg.ConfigureDevice(deploykit.NetworkInterface, change)
	if errors.Is(err, unix.EADDRINUSE) {
		return portTaken(err)
	}
	if err != nil {
		return fmt.Errorf("configure %s: %w", deploykit.NetworkInterface, err)
	}
	return nil
}

func portTaken(err error) error {
	return &deploykit.NetworkError{Problem: deploykit.NetworkPortTaken, Err: err}
}

func parseKey(k deploykit.NetworkKey) (wgtypes.Key, error) {
	b, err := base64.StdEncoding.DecodeString(string(k))
	if err != nil {
		return wgtypes.Key{}, err
	}
	return wgtypes.NewKey(b)
}

func changeOf(key wgtypes.Key, want deploykit.TunnelPeerConfig, now wgtypes.Peer, exists bool) (change wgtypes.PeerConfig, differs bool) {
	change = wgtypes.PeerConfig{PublicKey: key}
	differs = !exists
	allowed := only(want.Address)
	if len(now.AllowedIPs) != 1 || now.AllowedIPs[0].String() != allowed.String() {
		change.ReplaceAllowedIPs, change.AllowedIPs, differs = true, []net.IPNet{allowed}, true
	}
	if now.PersistentKeepaliveInterval != keepalive {
		change.PersistentKeepaliveInterval, differs = new(keepalive), true
	}
	if want.TryAt.IsValid() && (now.Endpoint == nil || plain(now.Endpoint.AddrPort()) != want.TryAt) {
		change.Endpoint, differs = net.UDPAddrFromAddrPort(want.TryAt), true
	}
	return change, differs
}

func plain(e netip.AddrPort) netip.AddrPort { return netip.AddrPortFrom(e.Addr().Unmap(), e.Port()) }

func only(a netip.Addr) net.IPNet {
	return net.IPNet{IP: a.AsSlice(), Mask: net.CIDRMask(addressLen, addressLen)}
}

func setAddress(link netlink.Link, want netip.Addr) error {
	have, err := netlink.AddrList(link, netlink.FAMILY_ALL)
	if err != nil {
		return fmt.Errorf("list addresses of %s: %w", deploykit.NetworkInterface, err)
	}
	ours, found := only(want), false
	for _, a := range have {
		if a.IPNet.String() == ours.String() {
			found = true
			continue
		}
		if err := netlink.AddrDel(link, &a); err != nil {
			return fmt.Errorf("delete address %s: %w", a.IPNet, err)
		}
	}
	if found {
		return nil
	}
	if err := netlink.AddrAdd(link, &netlink.Addr{IPNet: &ours}); err != nil {
		return fmt.Errorf("add address %s: %w", want, err)
	}
	return nil
}

func setRoute(link netlink.Link, from netip.Addr) error {
	network := &net.IPNet{IP: deploykit.PrivateRange.Addr().AsSlice(), Mask: net.CIDRMask(deploykit.PrivateRange.Bits(), addressLen)}
	have, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes of %s: %w", deploykit.NetworkInterface, err)
	}
	for _, r := range have {
		if r.Dst != nil && r.Dst.String() == network.String() && r.Src.Equal(from.AsSlice()) {
			return nil
		}
	}
	route := &netlink.Route{LinkIndex: link.Attrs().Index, Scope: netlink.SCOPE_LINK, Dst: network, Src: from.AsSlice()}
	if err := netlink.RouteReplace(route); err != nil {
		return fmt.Errorf("add the route to %s: %w", network, err)
	}
	return nil
}
