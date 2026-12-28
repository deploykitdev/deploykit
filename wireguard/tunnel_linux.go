package wireguard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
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

	lookupInterval = time.Minute
	lookupTimeout  = 5 * time.Second

	// Given more peers at once, wgctrl drops the settings of one that is removed and added again
	// (peerBatchChunk and knownPeers in wgctrl/internal/wglinux/configure_linux.go).
	mostPeersAtOnce = 32
)

var virtualLinks = []string{"bridge", "veth", "wireguard", "tuntap", "dummy", "vxlan", "ipip", "gre", "sit"}

type Tunnel struct {
	TrustRulesFor time.Duration

	wg       *wgctrl.Client
	firewall []byte
	deleted  bool
	observer lookup
	leftAt   map[wgtypes.Key]netip.AddrPort

	unknownSince time.Time
}

type lookup struct {
	address  string
	found    netip.AddrPort
	lookedUp time.Time
}

var _ deploykit.Tunnel = (*Tunnel)(nil)

func NewTunnel() *Tunnel { return &Tunnel{TrustRulesFor: time.Minute} }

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
	err := checkRangeIsFree()
	if err == nil {
		t.deleted = false
		err = t.setFirewall(ctx)
	}
	if errors.Is(err, errFirewallUnknown) && t.stillTrustsItsRules() {
		return err
	}
	if errors.As(err, new(*deploykit.NetworkError)) && ctx.Err() == nil {
		return errors.Join(err, t.DeleteTunnel(ctx))
	}
	if err != nil {
		return err
	}
	t.unknownSince = time.Time{}
	link, err := setLink()
	if err != nil {
		return err
	}
	wg, err := t.client()
	if err != nil {
		return err
	}
	peers := slices.Clone(want.Peers)
	if o := want.Observer; o != nil {
		peers = append(peers, deploykit.TunnelPeerConfig{Key: o.Key, TryAt: t.observer.at(o.Address)})
	}
	if err := t.setPeers(wg, want.Secret, want.Port, peers); err != nil {
		return err
	}
	if err := setAddress(link, want.Address); err != nil {
		return err
	}
	err = netlink.LinkSetUp(link)
	if errors.Is(err, unix.EADDRINUSE) {
		return portTaken(err)
	}
	if err != nil {
		return fmt.Errorf("turn on %s: %w", deploykit.NetworkInterface, err)
	}
	if err := setRoutes(link, want); err != nil {
		return err
	}
	if o := want.Observer; o != nil {
		t.observer.refresh(ctx, o.Address)
	}
	return nil
}

func (l *lookup) at(address string) netip.AddrPort {
	if l.address != address {
		return netip.AddrPort{}
	}
	return l.found
}

func (l *lookup) refresh(ctx context.Context, address string) {
	if l.address != address {
		*l = lookup{address: address}
	}
	if !l.lookedUp.IsZero() && time.Since(l.lookedUp) < lookupInterval {
		return
	}
	l.lookedUp = time.Now()
	host, port, _ := net.SplitHostPort(address)
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	for _, network := range []string{"ip4", "ip6"} {
		addresses, err := net.DefaultResolver.LookupNetIP(ctx, network, host)
		if err != nil || len(addresses) == 0 {
			continue
		}
		for i := range addresses {
			addresses[i] = addresses[i].Unmap()
		}
		if !slices.Contains(addresses, l.found.Addr()) {
			l.found = netip.AddrPortFrom(addresses[0], uint16(number))
		}
		return
	}
}

func (t *Tunnel) stillTrustsItsRules() bool {
	now := time.Now()
	if t.unknownSince.IsZero() {
		t.unknownSince = now
	}
	return now.Sub(t.unknownSince) < t.TrustRulesFor
}

func (t *Tunnel) AskPeers(ctx context.Context, from netip.Addr, peers []netip.Addr) (asked []netip.Addr) {
	conn, err := new(net.ListenConfig).ListenPacket(ctx, "udp4", netip.AddrPortFrom(from, 0).String())
	if err != nil {
		return nil
	}
	defer conn.Close()
	for _, to := range peers {
		if _, err := conn.WriteTo([]byte{0}, net.UDPAddrFromAddrPort(netip.AddrPortFrom(to, deploykit.NetworkPort))); err == nil {
			asked = append(asked, to)
		}
	}
	return asked
}

func (t *Tunnel) DeleteTunnel(ctx context.Context) error {
	if t.deleted {
		return nil
	}
	link, err := netlink.LinkByName(deploykit.NetworkInterface)
	if err == nil {
		err = netlink.LinkDel(link)
	}
	if err != nil && !isNoLink(err) {
		return fmt.Errorf("delete %s: %w", deploykit.NetworkInterface, err)
	}
	err = deleteFirewall(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return nil
	}
	t.deleted = err == nil
	return err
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
		peers = append(peers, deploykit.TunnelPeer{
			Key:           deploykit.NetworkKey(p.PublicKey.String()),
			Endpoint:      endpointOf(p),
			LastHandshake: p.LastHandshakeTime,
			Received:      p.ReceiveBytes,
		})
	}
	return peers, nil
}

func (t *Tunnel) FindLocalAddresses(context.Context) ([]netip.Addr, error) {
	links, err := list(netlink.LinkList)
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	defaults, err := defaultRoutes()
	if err != nil {
		return nil, err
	}
	var addresses []netip.Addr
	for _, link := range links {
		isOurs := link.Attrs().Name == deploykit.NetworkInterface
		leadsOutside := slices.ContainsFunc(defaults, func(r netlink.Route) bool { return r.LinkIndex == link.Attrs().Index })
		if isOurs || slices.Contains(virtualLinks, link.Type()) && !leadsOutside {
			continue
		}
		found, err := list(func() ([]netlink.Addr, error) { return netlink.AddrList(link, netlink.FAMILY_ALL) })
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

func list[T any](read func() ([]T, error)) (found []T, err error) {
	for range 5 {
		if found, err = read(); !errors.Is(err, netlink.ErrDumpInterrupted) {
			break
		}
	}
	return found, err
}

func defaultRoutes() ([]netlink.Route, error) {
	routes, err := list(func() ([]netlink.Route, error) { return netlink.RouteList(nil, netlink.FAMILY_ALL) })
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	var defaults []netlink.Route
	for _, r := range routes {
		if !isDefault(r) {
			continue
		}
		if len(r.MultiPath) == 0 {
			defaults = append(defaults, r)
		}
		for _, hop := range r.MultiPath {
			defaults = append(defaults, netlink.Route{LinkIndex: hop.LinkIndex, MTU: r.MTU})
		}
	}
	return defaults, nil
}

func isDefault(r netlink.Route) bool {
	if r.Dst == nil {
		return true
	}
	ones, _ := r.Dst.Mask.Size()
	halfOfAllAsVPNsAdd := ones == 1
	return ones == 0 || halfOfAllAsVPNsAdd
}

func checkRangeIsFree() error {
	routes, err := list(func() ([]netlink.Route, error) {
		inAnyTable := &netlink.Route{Table: unix.RT_TABLE_UNSPEC}
		return netlink.RouteListFiltered(netlink.FAMILY_V4, inAnyTable, netlink.RT_FILTER_TABLE)
	})
	if err != nil {
		return fmt.Errorf("list routes: %w", err)
	}
	ours := 0
	link, err := netlink.LinkByName(deploykit.NetworkInterface)
	if err == nil {
		ours = link.Attrs().Index
	} else if !isNoLink(err) {
		return err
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
	routes, err := defaultRoutes()
	if err != nil {
		return usualMTU
	}
	smallest := 0
	for _, r := range routes {
		link, err := netlink.LinkByIndex(r.LinkIndex)
		if err != nil || link.Attrs().Name == deploykit.NetworkInterface {
			continue
		}
		if mtu := cmp.Or(r.MTU, link.Attrs().MTU); smallest == 0 || mtu < smallest {
			smallest = mtu
		}
	}
	return cmp.Or(smallest, usualMTU)
}

func (t *Tunnel) setPeers(wg *wgctrl.Client, networkSecret deploykit.NetworkSecret, port uint16, peers []deploykit.TunnelPeerConfig) error {
	secret, err := wgtypes.NewKey(networkSecret)
	if err != nil {
		return err
	}
	secret = asTheKernelKeepsIt(secret)
	device, err := wg.Device(deploykit.NetworkInterface)
	if err != nil {
		return fmt.Errorf("read %s: %w", deploykit.NetworkInterface, err)
	}
	var settings wgtypes.Config
	if device.PrivateKey != secret {
		settings.PrivateKey = &secret
	}
	if device.ListenPort != int(port) {
		settings.ListenPort = new(int(port))
	}
	if device.FirewallMark != 0 {
		settings.FirewallMark = new(0)
	}
	surplus := map[wgtypes.Key]wgtypes.Peer{}
	for _, p := range device.Peers {
		surplus[p.PublicKey] = p
	}
	leftAt := map[wgtypes.Key]netip.AddrPort{}
	var changes []wgtypes.PeerConfig
	for _, p := range peers {
		key, err := wgtypes.ParseKey(string(p.Key))
		if err != nil {
			return err
		}
		now, exists := surplus[key]
		delete(surplus, key)
		if exists && p.Renew {
			changes = append(changes, wgtypes.PeerConfig{PublicKey: key, Remove: true})
			now, exists = wgtypes.Peer{}, false
		}
		if last, known := t.leftAt[key]; known && now.Endpoint != nil {
			heardFromElsewhereSince := endpointOf(now) != last
			if heardFromElsewhereSince {
				p.TryAt = netip.AddrPort{}
			}
		}
		leftAt[key] = endpointOf(now)
		if p.TryAt.IsValid() {
			leftAt[key] = p.TryAt
		}
		if peer, differs := changeOf(key, p, now, exists); differs {
			changes = append(changes, peer)
		}
	}
	for key := range surplus {
		changes = append(changes, wgtypes.PeerConfig{PublicKey: key, Remove: true})
	}
	if settings.PrivateKey != nil || settings.ListenPort != nil || settings.FirewallMark != nil {
		if err := configure(wg, settings); err != nil {
			return err
		}
	}
	for some := range slices.Chunk(changes, mostPeersAtOnce) {
		if err := configure(wg, wgtypes.Config{Peers: some}); err != nil {
			return err
		}
	}
	t.leftAt = leftAt
	return nil
}

func configure(wg *wgctrl.Client, change wgtypes.Config) error {
	err := wg.ConfigureDevice(deploykit.NetworkInterface, change)
	if errors.Is(err, unix.EADDRINUSE) {
		return portTaken(err)
	}
	if err != nil {
		return fmt.Errorf("configure %s: %w", deploykit.NetworkInterface, err)
	}
	return nil
}

func endpointOf(p wgtypes.Peer) netip.AddrPort {
	if p.Endpoint == nil {
		return netip.AddrPort{}
	}
	return plain(p.Endpoint.AddrPort())
}

func asTheKernelKeepsIt(k wgtypes.Key) wgtypes.Key {
	k[0] &= 248
	k[31] = k[31]&127 | 64
	return k
}

func portTaken(err error) error {
	return &deploykit.NetworkError{Problem: deploykit.NetworkPortTaken, Err: err}
}

func changeOf(key wgtypes.Key, want deploykit.TunnelPeerConfig, now wgtypes.Peer, exists bool) (change wgtypes.PeerConfig, differs bool) {
	change = wgtypes.PeerConfig{PublicKey: key}
	differs = !exists
	var allowed []net.IPNet
	if want.Address.IsValid() {
		allowed = append(allowed, only(want.Address))
	}
	if !slices.EqualFunc(now.AllowedIPs, allowed, func(a, b net.IPNet) bool { return a.String() == b.String() }) {
		change.ReplaceAllowedIPs, change.AllowedIPs, differs = true, allowed, true
	}
	if now.PersistentKeepaliveInterval != keepalive {
		change.PersistentKeepaliveInterval, differs = new(keepalive), true
	}
	if now.PresharedKey != (wgtypes.Key{}) {
		change.PresharedKey, differs = new(wgtypes.Key{}), true
	}
	if want.TryAt.IsValid() && endpointOf(now) != want.TryAt {
		change.Endpoint, differs = net.UDPAddrFromAddrPort(want.TryAt), true
	}
	return change, differs
}

func plain(e netip.AddrPort) netip.AddrPort { return netip.AddrPortFrom(e.Addr().Unmap(), e.Port()) }

func only(a netip.Addr) net.IPNet {
	return net.IPNet{IP: a.AsSlice(), Mask: net.CIDRMask(addressLen, addressLen)}
}

func setAddress(link netlink.Link, want netip.Addr) error {
	have, err := list(func() ([]netlink.Addr, error) { return netlink.AddrList(link, netlink.FAMILY_ALL) })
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

func setRoutes(link netlink.Link, want *deploykit.TunnelConfig) error {
	have, err := list(func() ([]netlink.Route, error) { return netlink.RouteList(link, netlink.FAMILY_ALL) })
	if err != nil {
		return fmt.Errorf("list routes of %s: %w", deploykit.NetworkInterface, err)
	}
	missing := map[string]netlink.Route{}
	for _, p := range want.Peers {
		to := only(p.Address)
		missing[to.String()] = netlink.Route{LinkIndex: link.Attrs().Index, Scope: netlink.SCOPE_LINK, Dst: &to, Src: want.Address.AsSlice()}
	}
	for _, r := range have {
		if wanted, ok := missing[r.Dst.String()]; ok && r.Src.Equal(wanted.Src) {
			delete(missing, r.Dst.String())
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete the route to %s: %w", r.Dst, err)
		}
	}
	for to, r := range missing {
		if err := netlink.RouteReplace(&r); err != nil {
			return fmt.Errorf("add the route to %s: %w", to, err)
		}
	}
	return nil
}
