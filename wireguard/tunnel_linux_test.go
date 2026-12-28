package wireguard_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/wireguard"
)

var (
	addressA = netip.MustParseAddr("10.93.0.1")
	addressB = netip.MustParseAddr("10.93.0.2")
)

func TestTunnel_JoinsTwoServers(t *testing.T) {
	for name, cable := range map[string][2]string{
		"IPv4": {"192.0.2.1/24", "192.0.2.2/24"},
		"IPv6": {"2001:db8::1/64", "2001:db8::2/64"},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := joined(t, cable)
			a.ping(b.address)
			b.ping(a.address)

			for _, s := range []*server{a, b} {
				peers := s.peers()
				if len(peers) != 1 || peers[0].Key != s.other.key || time.Since(peers[0].LastHandshake) > time.Hour {
					t.Fatalf("%s: peers=%+v, want one that answered", s.name, peers)
				}
				if peers[0].Endpoint != s.other.endpoint {
					t.Fatalf("%s: endpoint=%s, want %s", s.name, peers[0].Endpoint, s.other.endpoint)
				}
			}
		})
	}
}

func TestTunnel_JoinsTwoServersBehindDifferentRouters(t *testing.T) {
	observer, a, b := behindDifferentRouters(t)
	addresses := map[*server]netip.Addr{a: addressA, b: addressB, observer: netip.MustParseAddr("10.93.0.3")}
	set := func(s *server, peers map[*server]netip.AddrPort) {
		t.Helper()
		config := &deploykit.TunnelConfig{Secret: s.secret, Address: addresses[s], Port: deploykit.NetworkPort}
		for peer, tryAt := range peers {
			config.Peers = append(config.Peers, deploykit.TunnelPeerConfig{Key: peer.key, Address: addresses[peer], TryAt: tryAt})
		}
		s.do(func() {
			if err := s.tunnel.SetTunnel(t.Context(), config); err != nil {
				t.Fatal(err)
			}
		})
	}
	unknown := netip.AddrPort{}
	set(observer, map[*server]netip.AddrPort{a: unknown, b: unknown})
	set(a, map[*server]netip.AddrPort{observer: netip.MustParseAddrPort("192.0.2.1:51830")})
	set(b, map[*server]netip.AddrPort{observer: netip.MustParseAddrPort("192.0.2.5:51830")})
	a.ping(addresses[observer])
	b.ping(addresses[observer])

	observed := map[deploykit.NetworkKey]netip.AddrPort{}
	for _, p := range observer.peers() {
		observed[p.Key] = p.Endpoint
	}
	if observed[a.key] != netip.MustParseAddrPort("192.0.2.2:40001") || observed[b.key] != netip.MustParseAddrPort("192.0.2.6:40002") {
		t.Fatalf("observed %v, want each server at its router", observed)
	}
	set(a, map[*server]netip.AddrPort{observer: unknown, b: observed[b.key]})
	set(b, map[*server]netip.AddrPort{observer: unknown, a: observed[a.key]})
	a.ping(addressB)
	b.ping(addressA)
}

func TestObserver_JoinsTheOnlyTwoServersBehindDifferentRouters(t *testing.T) {
	deploykitHost, a, b := behindDifferentRouters(t)
	a.address, b.address = addressA, addressB
	a.other, b.other = b, a
	sightings := make(chan *deploykit.Sighting, 1000)
	secret, _ := newSecret(t)
	observer := wireguard.NewObserver(secret, 0, func(_ context.Context, saw *deploykit.Sighting) { sightings <- saw })
	deploykitHost.do(func() {
		if err := observer.Open(); err != nil {
			t.Fatal(err)
		}
	})
	t.Cleanup(func() { observer.Close() })
	a.observer, b.observer = observer.ReachedAt("192.0.2.1"), observer.ReachedAt("192.0.2.5")
	setOnceTheObserverIsLookedUp := func(s *server) {
		s.set()
		s.set()
	}
	setOnceTheObserverIsLookedUp(a)
	setOnceTheObserverIsLookedUp(b)

	atItsRouter := map[deploykit.NetworkKey]netip.AddrPort{a.key: netip.MustParseAddrPort("192.0.2.2:40001"), b.key: netip.MustParseAddrPort("192.0.2.6:40002")}
	seen := map[deploykit.NetworkKey]bool{}
	for len(seen) < 2 {
		saw := <-sightings
		if saw.From != atItsRouter[saw.Key] || time.Since(saw.SentAt).Abs() > time.Hour {
			t.Fatalf("saw %+v, want each server at its router %v", saw, atItsRouter)
		}
		seen[saw.Key] = true
	}
	a.endpoint, b.endpoint = atItsRouter[a.key], atItsRouter[b.key]
	a.set()
	b.set()
	a.ping(b.address)
	b.ping(a.address)
}

func TestTunnel_KeepsTheObserverApart(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	_, key := newSecret(t)
	a.observer = &deploykit.NetworkObserver{Key: key, Address: "192.0.2.2:51831"}
	a.set()
	a.set()
	if peers := a.run("sh", "-c", "ip route show dev deploykit0"); strings.Count(peers, "\n") != 1 {
		t.Errorf("routes:\n%s\nwant only the one to b", peers)
	}
	find := func() (observer *deploykit.TunnelPeer) {
		for _, p := range a.peers() {
			if p.Key == key {
				observer = &p
			}
		}
		return observer
	}
	if o := find(); o == nil || o.Endpoint != netip.MustParseAddrPort("192.0.2.2:51831") {
		t.Fatalf("observer=%+v", o)
	}
	a.ping(b.address)
	a.observer = nil
	a.set()
	if o := find(); o != nil {
		t.Errorf("observer=%+v, want it gone", o)
	}

	a.observer = &deploykit.NetworkObserver{Key: key, Address: "no-such-host.invalid:51831"}
	a.set()
	a.set()
	a.ping(b.address)
	if o := find(); o == nil || o.Endpoint.IsValid() {
		t.Errorf("observer=%+v, want one without an address", o)
	}
}

func behindDifferentRouters(t *testing.T) (public, a, b *server) {
	t.Helper()
	public, a, b = newServer(t, "public"), newServer(t, "a"), newServer(t, "b")
	routerA, routerB := newServer(t, "router-a"), newServer(t, "router-b")
	connect(t, public, routerA, "192.0.2.1/30", "192.0.2.2/30")
	connect(t, public, routerB, "192.0.2.5/30", "192.0.2.6/30")
	public.run("sysctl", "-qw", "net.ipv4.ip_forward=1")
	for i, router := range []*server{routerA, routerB} {
		connect(t, router, []*server{a, b}[i], "192.168.1.1/24", "192.168.1.2/24")
		router.run("ip", "route", "add", "default", "via", []string{"192.0.2.1", "192.0.2.5"}[i])
		[]*server{a, b}[i].run("ip", "route", "add", "default", "via", "192.168.1.1")
		router.run("sysctl", "-qw", "net.ipv4.ip_forward=1")
		router.run("nft", `table ip router {
			chain out { type nat hook postrouting priority srcnat; ip saddr 192.168.1.0/24 ip daddr 192.0.2.0/24 udp sport 51830 masquerade to :`+[]string{"40001", "40002"}[i]+`; }
			chain through { type filter hook forward priority filter; policy drop; ip saddr 192.168.1.0/24 accept; ct state established,related accept; }
			chain in { type filter hook input priority filter; policy drop; ip saddr 192.168.1.0/24 accept; ct state established,related accept; }
		}`)
	}
	return public, a, b
}

func TestTunnel_RefusesEverythingButPings(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})

	var listener *net.UDPConn
	b.do(func() { listener = must(net.ListenUDP("udp4", &net.UDPAddr{Port: 5000}))(t) })
	defer listener.Close()

	send := func(to string) {
		a.do(func() {
			conn := must(net.Dial("udp4", net.JoinHostPort(to, "5000")))(t)
			defer conn.Close()
			must(conn.Write([]byte(to)))(t)
		})
	}
	send(b.address.String())
	a.ping(b.address)
	send("192.0.2.2")

	got := make([]byte, 100)
	listener.SetReadDeadline(time.Now().Add(time.Minute))
	n, _, err := listener.ReadFromUDP(got)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(got[:n]); s != "192.0.2.2" {
		t.Fatalf("a packet for %s got through the tunnel", s)
	}
}

func TestTunnel_RefusesContainersAndNeighbours(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	container := newServer(t, "container")
	connect(t, a, container, "172.30.0.1/24", "172.30.0.2/24")
	connect(t, a, container, "2001:db8:1::1/64", "2001:db8:1::2/64")
	container.run("ip", "route", "add", "default", "via", "172.30.0.1")
	container.run("ip", "route", "add", "default", "via", "2001:db8:1::1")
	a.run("sysctl", "-qw", "net.ipv4.ip_forward=1", "net.ipv6.conf.all.forwarding=1")

	a.do(func() { serve(t, "tcp", ":80") })
	b.do(func() { serve(t, "tcp", ":80") })
	container.do(func() {
		for _, address := range []netip.Addr{a.address, b.address} {
			conn, err := net.DialTimeout("tcp", netip.AddrPortFrom(address, 80).String(), time.Minute)
			if err == nil {
				conn.Close()
			}
			if !errors.Is(err, syscall.ECONNREFUSED) {
				t.Errorf("connect to %s: err=%v, want it refused at once", address, err)
			}
		}
	})

	container.reaches("172.30.0.1:80")
	container.reaches("[2001:db8:1::1]:80")
}

func TestTunnel_LetsNoPingThroughToWhatIsBehindAServer(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	container := newServer(t, "container")
	connect(t, b, container, "172.30.0.1/24", "172.30.0.2/24")
	container.run("ip", "route", "add", "default", "via", "172.30.0.1")
	container.run("nft", `table inet count {
		counter pings { }
		chain in { type filter hook input priority 0; icmp type echo-request counter name pings; }
	}`)
	b.run("sysctl", "-qw", "net.ipv4.ip_forward=1")

	everything := net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)}
	a.do(func() {
		wg := must(wgctrl.New())(t)
		defer wg.Close()
		peer := wgtypes.PeerConfig{PublicKey: must(wgtypes.ParseKey(string(b.key)))(t), AllowedIPs: []net.IPNet{everything}}
		if err := wg.ConfigureDevice("deploykit0", wgtypes.Config{Peers: []wgtypes.PeerConfig{peer}}); err != nil {
			t.Fatal(err)
		}
	})
	a.run("ip", "route", "add", "172.30.0.0/24", "dev", "deploykit0", "src", a.address.String())
	a.run("sh", "-c", "ping -c 1 -W 1 172.30.0.2; true")
	a.ping(b.address)
	if counted := container.run("nft", "list", "counter", "inet", "count", "pings"); !strings.Contains(counted, "packets 0 ") {
		t.Fatalf("a ping got through:\n%s", counted)
	}
	b.run("ping", "-c", "1", "172.30.0.2")
	if counted := container.run("nft", "list", "counter", "inet", "count", "pings"); !strings.Contains(counted, "packets 1 ") {
		t.Fatalf("pings aren't counted:\n%s", counted)
	}
}

func TestTunnel_LeavesOtherForwardedTrafficAlone(t *testing.T) {
	a, _ := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	left, right := newServer(t, "left"), newServer(t, "right")
	connect(t, a, left, "172.30.1.1/24", "172.30.1.2/24")
	connect(t, a, left, "2001:db8:1::1/64", "2001:db8:1::2/64")
	connect(t, a, right, "172.30.2.1/24", "172.30.2.2/24")
	connect(t, a, right, "2001:db8:2::1/64", "2001:db8:2::2/64")
	a.run("sysctl", "-qw", "net.ipv4.ip_forward=1", "net.ipv6.conf.all.forwarding=1")
	for s, gateways := range map[*server][2]string{left: {"172.30.1.1", "2001:db8:1::1"}, right: {"172.30.2.1", "2001:db8:2::1"}} {
		s.run("ip", "route", "add", "default", "via", gateways[0])
		s.run("ip", "route", "add", "default", "via", gateways[1])
	}

	right.do(func() { serve(t, "tcp", ":80") })
	left.reaches("172.30.2.2:80")
	left.reaches("[2001:db8:2::2]:80")
}

func TestTunnel_LeavesTheRestOfItsAddressesToAnotherNetwork(t *testing.T) {
	a, _ := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	container, office := newServer(t, "container"), newServer(t, "office")
	connect(t, a, container, "172.30.0.1/24", "172.30.0.2/24")
	connect(t, a, office, "198.51.100.1/24", "198.51.100.2/24")
	container.run("ip", "route", "add", "default", "via", "172.30.0.1")
	a.run("ip", "route", "add", "default", "via", "198.51.100.2")
	office.run("ip", "route", "add", "default", "via", "198.51.100.1")
	office.run("ip", "addr", "add", "10.93.5.5/32", "dev", "lo")
	a.run("sysctl", "-qw", "net.ipv4.ip_forward=1")
	a.set()

	office.do(func() { serve(t, "tcp", ":80") })
	a.reaches("10.93.5.5:80")
	container.reaches("10.93.5.5:80")
}

func TestTunnel_WorksBesideAVPNThatTakesAllTraffic(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.run("ip", "link", "add", "vpn0", "type", "dummy")
	a.run("ip", "link", "set", "vpn0", "up")
	a.run("ip", "route", "add", "0.0.0.0/1", "dev", "vpn0")
	a.run("ip", "route", "add", "128.0.0.0/1", "dev", "vpn0")
	a.set()
	a.ping(b.address)
}

func TestTunnel_ChangesNothingThatIsRight(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)

	before := a.state()
	a.set()
	if after := a.state(); after != before {
		t.Fatalf("state changed:\n%s\nwas\n%s", after, before)
	}
}

func TestTunnel_KeepsItsSessionWhenNothingChanged(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)

	b.run("nft", `table inet no_new_sessions {
		chain in { type filter hook input priority -300; udp dport 51830 @th,64,8 { 1, 2 } drop; }
	}`)
	a.set()
	a.ping(b.address)
}

func TestTunnel_IsDownWithoutProtection(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(s *server)
		want   deploykit.NetworkProblem
	}{
		"no nftables": {func(s *server) {
			s.run("nft", "delete", "table", "inet", "deploykit0")
			s.tunnel.TrustRulesFor = 0
			s.t.Setenv("PATH", s.t.TempDir())
		}, deploykit.NetworkNoFirewall},
		"rules flushed and refused": {func(s *server) {
			s.run("nft", "flush", "table", "inet", "deploykit0")
			s.breakNft(`[ "$1" != -f ]`)
		}, deploykit.NetworkNoFirewall},
		"rules deleted and refused": {func(s *server) {
			s.run("nft", "delete", "table", "inet", "deploykit0")
			s.breakNft(`[ "$1" != -f ]`)
		}, deploykit.NetworkNoFirewall},
		"addresses in use": {useThePrivateRange, deploykit.NetworkAddressTaken},
	} {
		t.Run(name, func(t *testing.T) {
			path := os.Getenv("PATH")
			a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
			a.ping(b.address)
			tt.change(a)
			var problem *deploykit.NetworkError
			if err := a.trySet(); !errors.As(err, &problem) || problem.Problem != tt.want {
				t.Fatalf("err=%v, want %s", err, tt.want)
			}
			t.Setenv("PATH", path)
			left := a.setup()
			if tt.want == deploykit.NetworkNoFirewall {
				left = a.run("sh", "-c", "ip link; ip route")
			}
			if strings.Contains(left, "deploykit0") {
				t.Fatalf("left behind:\n%s", left)
			}
			if tt.want == deploykit.NetworkNoFirewall {
				a.set()
				a.ping(b.address)
			}
		})
	}
}

func TestTunnel_StaysUpWhileNftFailsForAMoment(t *testing.T) {
	path := os.Getenv("PATH")
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)
	before := a.setup()
	a.tunnel.TrustRulesFor = time.Hour
	a.breakNft("false")
	var problem *deploykit.NetworkError
	for range 2 {
		if err := a.trySet(); !errors.As(err, &problem) || problem.Problem != deploykit.NetworkNoFirewall {
			t.Fatalf("err=%v, want %s", err, deploykit.NetworkNoFirewall)
		}
	}
	t.Setenv("PATH", path)
	if after := a.setup(); after != before {
		t.Fatalf("setup:\n%s\nwant\n%s", after, before)
	}
	a.set()

	a.tunnel.TrustRulesFor = time.Nanosecond
	a.breakNft("false")
	if err := a.trySet(); err == nil {
		t.Fatal("set without nftables")
	}
	t.Setenv("PATH", path)
	if after := a.setup(); after != before {
		t.Fatalf("setup after a second failure:\n%s\nwant\n%s", after, before)
	}
	a.breakNft("false")
	if err := a.trySet(); err == nil {
		t.Fatal("set without nftables")
	}
	t.Setenv("PATH", path)
	if left := a.run("ip", "link"); strings.Contains(left, "deploykit0") {
		t.Fatalf("the tunnel is up:\n%s", left)
	}
}

func TestTunnel_AnIdlePeerAnswersWhenAsked(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)
	ask := func() (asked []netip.Addr) {
		a.do(func() { asked = a.tunnel.AskPeers(t.Context(), a.address, []netip.Addr{b.address}) })
		return asked
	}
	before := a.peers()[0].Received
	if asked := ask(); !slices.Equal(asked, []netip.Addr{b.address}) {
		t.Fatalf("asked %v", asked)
	}
	for a.peers()[0].Received == before {
		time.Sleep(100 * time.Millisecond)
	}

	a.run("nft", `table inet lockdown {
		chain out { type filter hook output priority 0; oifname "deploykit0" drop; }
	}`)
	if asked := ask(); len(asked) != 0 {
		t.Errorf("asked %v past a firewall that refuses it", asked)
	}
}

func TestTunnel_RenewsAPeer(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)
	b.run("ip", "link", "set", "deploykit0", "down")
	config := a.config()
	config.Peers[0].Renew = true
	a.do(func() {
		if err := a.tunnel.SetTunnel(t.Context(), config); err != nil {
			t.Fatal(err)
		}
	})
	if peers := a.peers(); len(peers) != 1 || peers[0].Received != 0 || peers[0].Endpoint != b.endpoint {
		t.Fatalf("peers=%+v, want one made anew at %s", peers, b.endpoint)
	}
	b.set()
	a.ping(b.address)
}

func TestTunnel_MovesToAnotherPort(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)
	b.port = 52002
	b.set()
	b.ping(a.address)
	if got, want := a.peers()[0].Endpoint, netip.AddrPortFrom(b.endpoint.Addr(), b.port); got != want {
		t.Fatalf("endpoint=%s, want %s", got, want)
	}
	a.ping(b.address)
}

func TestTunnel_DeletesItsRulesOnceNftablesIsBack(t *testing.T) {
	path := os.Getenv("PATH")
	a, _ := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.tunnel.TrustRulesFor = 0
	t.Setenv("PATH", t.TempDir())
	if err := a.trySet(); err == nil {
		t.Fatal("set without nftables")
	}
	t.Setenv("PATH", path)
	a.do(func() {
		if err := a.tunnel.DeleteTunnel(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	if left := a.setup(); strings.Contains(left, "deploykit0") {
		t.Fatalf("left behind:\n%s", left)
	}
}

func TestTunnel_StaysUpWhenTheAgentStops(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	stopped, stop := context.WithCancel(t.Context())
	stop()
	a.do(func() {
		if err := a.tunnel.SetTunnel(stopped, a.config()); err == nil {
			t.Error("set after the agent was stopped")
		}
	})
	a.ping(b.address)
}

func TestTunnel_PutsBackWhatWasChangedByHand(t *testing.T) {
	for name, change := range map[string][]string{
		"rules deleted":      {"nft", "delete", "table", "inet", "deploykit0"},
		"rules flushed":      {"nft", "flush", "table", "inet", "deploykit0"},
		"route deleted":      {"ip", "route", "del", "10.93.0.2"},
		"route's source":     {"ip", "route", "replace", "10.93.0.2", "dev", "deploykit0"},
		"route added":        {"ip", "route", "add", "10.93.77.0/24", "dev", "deploykit0"},
		"address deleted":    {"ip", "addr", "del", "10.93.0.1/32", "dev", "deploykit0"},
		"address added":      {"ip", "addr", "add", "10.93.0.77/32", "dev", "deploykit0"},
		"turned off":         {"ip", "link", "set", "deploykit0", "down"},
		"interface deleted":  {"ip", "link", "del", "deploykit0"},
		"packet size":        {"ip", "link", "set", "deploykit0", "mtu", "1300"},
		"default route":      {"ip", "route", "add", "default", "dev", "deploykit0"},
		"IPv6 default route": {"ip", "route", "add", "::/0", "dev", "deploykit0"},
		"rules turned off":   {"nft", "add table inet deploykit0 { flags dormant; }"},
		"rule added":         {"nft", "insert rule inet deploykit0 only_replies_and_pings accept"},
		"everything deleted": {"sh", "-c", "ip link del deploykit0; nft flush ruleset"},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
			a.ping(b.address)
			before := a.setup()
			a.run(change[0], change[1:]...)
			if a.setup() == before {
				t.Fatal("the change by hand changed nothing")
			}
			a.set()
			if after := a.setup(); after != before {
				t.Fatalf("setup:\n%s\nwant\n%s", after, before)
			}
			a.ping(b.address)
		})
	}
}

func TestTunnel_PutsBackWireGuardsSettingsChangedByHand(t *testing.T) {
	stranger := must(wgtypes.GeneratePrivateKey())(t)
	ofItsPeer := func(change wgtypes.PeerConfig) func(a *server) wgtypes.Config {
		return func(a *server) wgtypes.Config {
			change.PublicKey = must(wgtypes.ParseKey(string(a.other.key)))(t)
			return wgtypes.Config{Peers: []wgtypes.PeerConfig{change}}
		}
	}
	for name, change := range map[string]func(a *server) wgtypes.Config{
		"secret":            func(*server) wgtypes.Config { return wgtypes.Config{PrivateKey: &stranger} },
		"port":              func(*server) wgtypes.Config { return wgtypes.Config{ListenPort: new(4444)} },
		"firewall mark":     func(*server) wgtypes.Config { return wgtypes.Config{FirewallMark: new(77)} },
		"preshared key":     ofItsPeer(wgtypes.PeerConfig{PresharedKey: &stranger}),
		"keepalive":         ofItsPeer(wgtypes.PeerConfig{PersistentKeepaliveInterval: new(time.Duration(0))}),
		"allowed addresses": ofItsPeer(wgtypes.PeerConfig{AllowedIPs: []net.IPNet{{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)}}}),
		"a stranger with its peer's address": func(a *server) wgtypes.Config {
			address := net.IPNet{IP: a.other.address.AsSlice(), Mask: net.CIDRMask(32, 32)}
			return wgtypes.Config{Peers: []wgtypes.PeerConfig{{PublicKey: stranger.PublicKey(), AllowedIPs: []net.IPNet{address}}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
			a.ping(b.address)
			before := a.settings()
			a.configure(change(a))
			if a.settings() == before {
				t.Fatal("the change by hand changed nothing")
			}
			a.set()
			if after := a.settings(); after != before {
				t.Fatalf("settings:\n%s\nwant\n%s", after, before)
			}
			a.ping(b.address)
		})
	}
}

func TestTunnel_KeepsAnEndpointItsPeerWasJustHeardFrom(t *testing.T) {
	a, b := newServer(t, "a"), newServer(t, "b")
	connect(t, a, b, "192.0.2.1/24", "192.0.2.2/24")
	a.address, b.address = addressA, addressB
	a.other, b.other = b, a
	nobody, itsOwn := netip.MustParseAddrPort("192.0.2.99:51830"), netip.MustParseAddrPort("192.0.2.2:51830")
	a.endpoint, b.endpoint = netip.MustParseAddrPort("192.0.2.1:51830"), nobody
	a.set()
	b.set()
	for a.peers()[0].Endpoint == nobody {
		time.Sleep(10 * time.Millisecond)
	}
	b.run("ip", "link", "del", "deploykit0")
	a.set()
	if got := a.peers()[0].Endpoint; got != itsOwn {
		t.Fatalf("endpoint=%s, want %s kept", got, itsOwn)
	}
	a.set()
	if got := a.peers()[0].Endpoint; got != nobody {
		t.Fatalf("endpoint=%s, want %s tried once it wasn't heard from again", got, nobody)
	}
}

func TestTunnel_RenewsManyPeersAtOnce(t *testing.T) {
	s := newServer(t, "a")
	config := &deploykit.TunnelConfig{Secret: s.secret, Address: s.address, Port: s.port}
	for i := range 100 {
		_, key := newSecret(t)
		config.Peers = append(config.Peers, deploykit.TunnelPeerConfig{
			Key:     key,
			Address: netip.AddrFrom4([4]byte{10, 93, 1, byte(i)}),
			TryAt:   netip.AddrPortFrom(netip.MustParseAddr("192.0.2.2"), uint16(1000+i)),
		})
	}
	set := func() {
		t.Helper()
		s.do(func() {
			if err := s.tunnel.SetTunnel(t.Context(), config); err != nil {
				t.Fatal(err)
			}
		})
	}
	set()
	before := s.settings()
	for i := range config.Peers {
		config.Peers[i].Renew = true
	}
	set()
	if after := s.settings(); after != before {
		t.Fatalf("settings:\n%s\nwant\n%s", after, before)
	}
}

func TestTunnel_FitsThroughEveryWayOut(t *testing.T) {
	for name, tt := range map[string]struct {
		routes []string
		want   string
	}{
		"one":                      {[]string{"default via 192.0.2.2"}, "mtu 1420 "},
		"a narrow one":             {[]string{"default via 198.51.100.2"}, "mtu 1320 "},
		"both at once":             {[]string{"default nexthop via 192.0.2.2 nexthop via 198.51.100.2"}, "mtu 1320 "},
		"a narrow route":           {[]string{"default via 192.0.2.2 mtu 1450"}, "mtu 1370 "},
		"narrower with IPv4":       {[]string{"default via 192.0.2.2 mtu 1450", "::/0 via 2001:db8::2"}, "mtu 1370 "},
		"too narrow for WireGuard": {[]string{"default via 192.0.2.2 mtu 1300"}, "mtu 1280 "},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
			connect(t, a, b, "2001:db8::1/64", "2001:db8::2/64")
			connect(t, a, b, "198.51.100.1/24", "198.51.100.2/24")
			a.run("sh", "-c", "ip link set $(ip -o addr show to 198.51.100.1 | cut -d ' ' -f 2) mtu 1400")
			for _, r := range tt.routes {
				a.run("ip", append([]string{"route", "add"}, strings.Fields(r)...)...)
			}
			a.set()
			if link := a.run("ip", "link", "show", "deploykit0"); !strings.Contains(link, tt.want) {
				t.Fatalf("link:\n%s\nwant %s", link, tt.want)
			}
		})
	}
}

func TestTunnel_LetsNobodyInToAPublishedPort(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	container := newServer(t, "container")
	connect(t, b, container, "172.30.0.1/24", "172.30.0.2/24")
	container.run("ip", "route", "add", "default", "via", "172.30.0.1")
	b.run("sysctl", "-qw", "net.ipv4.ip_forward=1")
	b.run("nft", `table ip docker {
		chain published { type nat hook prerouting priority dstnat; fib daddr type local udp dport 80 dnat to 172.30.0.2:5000; }
	}`)
	var listener *net.UDPConn
	container.do(func() { listener = must(net.ListenUDP("udp4", &net.UDPAddr{Port: 5000}))(t) })
	defer listener.Close()

	send := func(to string) {
		a.do(func() {
			conn := must(net.Dial("udp4", net.JoinHostPort(to, "80")))(t)
			defer conn.Close()
			must(conn.Write([]byte(to)))(t)
		})
	}
	send(b.address.String())
	a.ping(b.address)
	send("192.0.2.2")
	got := make([]byte, 100)
	listener.SetReadDeadline(time.Now().Add(time.Minute))
	n, _, err := listener.ReadFromUDP(got)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(got[:n]); s != "192.0.2.2" {
		t.Fatalf("a packet for %s got through the tunnel", s)
	}
}

func TestTunnel_KeptByNetworkKeepers(t *testing.T) {
	a, b := newServer(t, "a"), newServer(t, "b")
	connect(t, a, b, "192.0.2.1/24", "192.0.2.2/24")
	a.address, b.address = addressA, addressB
	const nobody = "192.0.2.99:51830"
	addressOf := map[*server]netip.AddrPort{a: netip.MustParseAddrPort("192.0.2.1:51830"), b: netip.MustParseAddrPort("192.0.2.2:51830")}
	keep := func(s, other *server) *deploykit.NetworkKeeper {
		keeper := deploykit.NewNetworkKeeper(tunnelOf{s}, &networkInMemory{deploykit.NetworkRecord{Secret: s.secret}})
		keeper.CheckInterval, keeper.ConnectInterval, keeper.TryEndpointFor = time.Second, 200*time.Millisecond, time.Second
		if err := keeper.Open(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { keeper.Close() })
		if err := keeper.ApplyNetwork(&deploykit.NetworkSpec{Address: s.address, Port: s.port, Peers: []deploykit.NetworkPeer{
			{ServerID: deploykit.ServerID{1}, Address: other.address, Key: other.key, Endpoints: []netip.AddrPort{netip.MustParseAddrPort(nobody), addressOf[other]}},
		}}); err != nil {
			t.Fatal(err)
		}
		return keeper
	}
	mustConnect := func(keeper *deploykit.NetworkKeeper, at netip.AddrPort) {
		t.Helper()
		connected := errors.New("connected")
		if err := keeper.WatchNetwork(t.Context(), func(r *deploykit.NetworkReport) error {
			if len(r.Peers) == 1 && r.Peers[0].State == deploykit.PeerConnected && r.Peers[0].Endpoint == at {
				return connected
			}
			return nil
		}); !errors.Is(err, connected) {
			t.Fatal(err)
		}
	}
	keeperOfA, keeperOfB := keep(a, b), keep(b, a)
	mustConnect(keeperOfA, addressOf[b])
	mustConnect(keeperOfB, addressOf[a])
	a.ping(b.address)

	b.run("sh", "-c", "ip link del deploykit0; nft flush ruleset")
	b.ping(a.address)
	mustConnect(keeperOfB, addressOf[a])

	if err := keeperOfA.ApplyNetwork(&deploykit.NetworkSpec{Address: a.address, Port: a.port}); err != nil {
		t.Fatal(err)
	}
	for strings.Contains(a.run("sh", "-c", "ip link; nft list ruleset"), "deploykit0") {
		time.Sleep(10 * time.Millisecond)
	}
}

type tunnelOf struct{ s *server }

var _ deploykit.Tunnel = tunnelOf{}

func (o tunnelOf) SetTunnel(ctx context.Context, want *deploykit.TunnelConfig) (err error) {
	o.s.do(func() { err = o.s.tunnel.SetTunnel(ctx, want) })
	return err
}

func (o tunnelOf) DeleteTunnel(ctx context.Context) (err error) {
	o.s.do(func() { err = o.s.tunnel.DeleteTunnel(ctx) })
	return err
}

func (o tunnelOf) FindTunnelPeers(ctx context.Context) (peers []deploykit.TunnelPeer, err error) {
	o.s.do(func() { peers, err = o.s.tunnel.FindTunnelPeers(ctx) })
	return peers, err
}

func (o tunnelOf) AskPeers(ctx context.Context, from netip.Addr, peers []netip.Addr) (asked []netip.Addr) {
	o.s.do(func() { asked = o.s.tunnel.AskPeers(ctx, from, peers) })
	return asked
}

func (o tunnelOf) FindLocalAddresses(ctx context.Context) (addresses []netip.Addr, err error) {
	o.s.do(func() { addresses, err = o.s.tunnel.FindLocalAddresses(ctx) })
	return addresses, err
}

type networkInMemory struct{ record deploykit.NetworkRecord }

func (m *networkInMemory) LoadNetwork() (*deploykit.NetworkRecord, error) { return &m.record, nil }

func (m *networkInMemory) SaveNetwork(record *deploykit.NetworkRecord) error {
	m.record = *record
	return nil
}

func TestTunnel_FollowsItsPeers(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)

	b.secret, b.key = newSecret(t)
	b.set()
	a.set()
	a.ping(b.address)
	if peers := a.peers(); len(peers) != 1 || peers[0].Key != b.key {
		t.Fatalf("peers=%+v, want only the new key", peers)
	}

	a.other = nil
	a.set()
	if peers := a.peers(); len(peers) != 0 {
		t.Fatalf("peers=%+v, want none", peers)
	}
	if routes := a.run("ip", "route"); strings.Contains(routes, "deploykit0") {
		t.Fatalf("routes left:\n%s", routes)
	}
}

func TestTunnel_KeepsTheEndpointThatWorks(t *testing.T) {
	a, b := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	a.ping(b.address)
	works := b.endpoint

	b.endpoint = netip.AddrPort{}
	a.set()
	if got := a.peers()[0].Endpoint; got != works {
		t.Fatalf("endpoint=%s, want %s kept", got, works)
	}
	b.endpoint = netip.MustParseAddrPort("192.0.2.99:51830")
	a.set()
	if got := a.peers()[0].Endpoint; got != b.endpoint {
		t.Fatalf("endpoint=%s, want %s tried", got, b.endpoint)
	}
}

func TestTunnel_Delete(t *testing.T) {
	a, _ := joined(t, [2]string{"192.0.2.1/24", "192.0.2.2/24"})
	for range 2 {
		a.do(func() {
			if err := a.tunnel.DeleteTunnel(t.Context()); err != nil {
				t.Fatal(err)
			}
		})
		if left := a.setup(); strings.Contains(left, "deploykit0") || strings.Contains(left, "10.93.") {
			t.Fatalf("left behind:\n%s", left)
		}
		if peers := a.peers(); len(peers) != 0 {
			t.Fatalf("peers=%+v, want none", peers)
		}
	}
	a.set()
	a.do(func() {
		if err := a.tunnel.DeleteTunnel(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	if left := a.setup(); strings.Contains(left, "deploykit0") {
		t.Fatalf("left behind once set again:\n%s", left)
	}
}

func TestTunnel_Problems(t *testing.T) {
	for name, tt := range map[string]struct {
		before func(s *server)
		want   deploykit.NetworkProblem
	}{
		"port taken": {func(s *server) {
			s.do(func() {
				conn := must(net.ListenUDP("udp", &net.UDPAddr{Port: deploykit.NetworkPort}))(s.t)
				s.t.Cleanup(func() { conn.Close() })
			})
		}, deploykit.NetworkPortTaken},
		"addresses in use": {useThePrivateRange, deploykit.NetworkAddressTaken},
		"addresses in use by another table": {func(s *server) {
			s.run("ip", "link", "add", "vpn0", "type", "dummy")
			s.run("ip", "link", "set", "vpn0", "up")
			s.run("ip", "route", "add", "10.0.0.0/8", "dev", "vpn0", "table", "52")
		}, deploykit.NetworkAddressTaken},
		"an address of its own": {func(s *server) {
			s.run("ip", "addr", "add", "10.93.5.5/32", "dev", "lo")
		}, deploykit.NetworkAddressTaken},
		"no nftables": {func(s *server) { s.t.Setenv("PATH", s.t.TempDir()) }, deploykit.NetworkNoFirewall},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, "a")
			s.other = &server{address: addressB}
			_, s.other.key = newSecret(t)
			tt.before(s)
			err := s.trySet()
			var problem *deploykit.NetworkError
			if !errors.As(err, &problem) || problem.Problem != tt.want {
				t.Fatalf("err=%v, want %s", err, tt.want)
			}
			s.do(func() {
				if link, err := netlink.LinkByName("deploykit0"); err == nil && link.Attrs().Flags&net.FlagUp != 0 {
					t.Fatal("the tunnel is up")
				}
			})
		})
	}
}

func useThePrivateRange(s *server) {
	s.run("ip", "link", "add", "lan0", "type", "dummy")
	s.run("ip", "addr", "add", "10.93.200.1/24", "dev", "lan0")
	s.run("ip", "link", "set", "lan0", "up")
}

func TestTunnel_FindLocalAddresses(t *testing.T) {
	a, b := newServer(t, "a"), newServer(t, "b")
	connect(t, a, b, "192.0.2.1/24", "192.0.2.2/24")
	a.run("ip", "route", "add", "default", "via", "192.0.2.2")
	a.run("ip", "link", "add", "docker0", "type", "bridge")
	a.run("ip", "addr", "add", "172.17.0.1/16", "dev", "docker0")
	a.run("ip", "link", "set", "docker0", "up")
	a.run("sh", "-c", "[ -e /dev/net/tun ] || { mkdir -p /dev/net && mknod /dev/net/tun c 10 200; }")
	a.run("ip", "tuntap", "add", "dev", "tailscale0", "mode", "tun")
	a.run("ip", "addr", "add", "100.64.0.7/32", "dev", "tailscale0")
	a.run("ip", "link", "set", "tailscale0", "up")

	a.run("ip", "link", "add", "deploykit0", "type", "wireguard")
	a.run("ip", "addr", "add", "10.93.0.1/32", "dev", "deploykit0")
	a.run("ip", "link", "set", "deploykit0", "up")
	a.run("ip", "route", "add", "default", "dev", "deploykit0", "metric", "500")
	a.run("ip", "link", "add", "br0", "type", "bridge")
	a.run("ip", "addr", "add", "203.0.113.1/24", "dev", "br0")
	a.run("ip", "link", "set", "br0", "up")
	a.run("ip", "route", "add", "default", "metric", "600", "nexthop", "via", "192.0.2.2", "nexthop", "via", "203.0.113.2")

	a.do(func() {
		found, err := a.tunnel.FindLocalAddresses(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if want := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("203.0.113.1")}; !slices.Equal(found, want) {
			t.Fatalf("addresses=%v, want %v", found, want)
		}
	})
}

type server struct {
	t        testing.TB
	name     string
	ns       netns.NsHandle
	tunnel   *wireguard.Tunnel
	address  netip.Addr
	secret   deploykit.NetworkSecret
	key      deploykit.NetworkKey
	endpoint netip.AddrPort
	port     uint16
	other    *server
	observer *deploykit.NetworkObserver
}

func newServer(t testing.TB, name string) *server {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root, for network namespaces of its own")
	}
	s := &server{t: t, name: name, tunnel: wireguard.NewTunnel(), address: addressA, port: deploykit.NetworkPort}
	s.secret, s.key = newSecret(t)
	inThread(func() {
		s.ns = must(netns.New())(t)
	})
	t.Cleanup(func() {
		s.tunnel.Close()
		s.ns.Close()
	})
	s.run("ip", "link", "set", "lo", "up")
	s.run("sysctl", "-qw", "net.ipv6.conf.default.accept_dad=0")
	return s
}

func joined(t *testing.T, cable [2]string) (a, b *server) {
	t.Helper()
	a, b = newServer(t, "a"), newServer(t, "b")
	a.address, b.address = addressA, addressB
	a.other, b.other = b, a
	connect(t, a, b, cable[0], cable[1])
	for i, s := range []*server{a, b} {
		s.endpoint = netip.AddrPortFrom(netip.MustParsePrefix(cable[i]).Addr(), s.port)
	}
	a.set()
	b.set()
	return a, b
}

var cables int

func connect(t testing.TB, a, b *server, addressOfA, addressOfB string) {
	t.Helper()
	cables++
	nameA, nameB := "cable"+string(rune('a'+cables%26))+"0", "cable"+string(rune('a'+cables%26))+"1"
	a.do(func() {
		attrs := netlink.NewLinkAttrs()
		attrs.Name = nameA
		if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: attrs, PeerName: nameB, PeerNamespace: netlink.NsFd(b.ns)}); err != nil {
			t.Fatal(err)
		}
	})
	for _, end := range []struct {
		s             *server
		link, address string
	}{{a, nameA, addressOfA}, {b, nameB, addressOfB}} {
		args := []string{"addr", "add", end.address, "dev", end.link}
		if strings.Contains(end.address, ":") {
			args = append(args, "nodad")
		}
		end.s.run("ip", args...)
		end.s.run("ip", "link", "set", end.link, "up")
	}
}

func (s *server) config() *deploykit.TunnelConfig {
	config := &deploykit.TunnelConfig{Secret: s.secret, Address: s.address, Port: s.port, Observer: s.observer}
	if s.other != nil {
		config.Peers = []deploykit.TunnelPeerConfig{{Key: s.other.key, Address: s.other.address, TryAt: s.other.endpoint}}
	}
	return config
}

func (s *server) trySet() (err error) {
	s.do(func() { err = s.tunnel.SetTunnel(s.t.Context(), s.config()) })
	return err
}

func (s *server) set() {
	s.t.Helper()
	if err := s.trySet(); err != nil {
		s.t.Fatalf("%s: %v", s.name, err)
	}
}

func (s *server) peers() (peers []deploykit.TunnelPeer) {
	s.t.Helper()
	s.do(func() { peers = must(s.tunnel.FindTunnelPeers(s.t.Context()))(s.t) })
	return peers
}

func (s *server) ping(to netip.Addr) {
	s.t.Helper()
	s.run("sh", "-c", "for i in $(seq 60); do ping -c 1 -W 1 "+to.String()+" && exit; sleep 1; done; exit 1")
}

func (s *server) reaches(address string) {
	s.t.Helper()
	s.do(func() {
		conn, err := net.DialTimeout("tcp", address, time.Minute)
		if err != nil {
			s.t.Errorf("%s can't reach %s: %v", s.name, address, err)
			return
		}
		conn.Close()
	})
}

func (s *server) breakNft(worksIf string) {
	s.t.Helper()
	real := must(exec.LookPath("nft"))(s.t)
	dir := s.t.TempDir()
	script := "#!/bin/sh\nif " + worksIf + "; then exec " + real + " \"$@\"; fi\necho 'cannot allocate memory' >&2\nexit 1\n"
	if err := os.WriteFile(dir+"/nft", []byte(script), 0o755); err != nil {
		s.t.Fatal(err)
	}
	s.t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func (s *server) setup() string {
	s.t.Helper()
	return s.run("sh", "-c", "ip link show type wireguard | sed 's/^[0-9]*://'; ip -br addr show type wireguard; ip route; ip -6 route show dev deploykit0 2>/dev/null; nft list ruleset; true")
}

func (s *server) configure(change wgtypes.Config) {
	s.t.Helper()
	s.do(func() {
		wg := must(wgctrl.New())(s.t)
		defer wg.Close()
		if err := wg.ConfigureDevice("deploykit0", change); err != nil {
			s.t.Fatal(err)
		}
	})
}

func (s *server) settings() string {
	s.t.Helper()
	var device *wgtypes.Device
	s.do(func() {
		wg := must(wgctrl.New())(s.t)
		defer wg.Close()
		device = must(wg.Device("deploykit0"))(s.t)
	})
	lines := []string{fmt.Sprint(device.PublicKey, device.ListenPort, device.FirewallMark)}
	for _, p := range device.Peers {
		lines = append(lines, fmt.Sprint(p.PublicKey, p.PresharedKey, p.Endpoint, p.PersistentKeepaliveInterval, p.AllowedIPs))
	}
	slices.Sort(lines[1:])
	return strings.Join(lines, "\n")
}

func (s *server) state() string {
	s.t.Helper()
	return s.run("sh", "-c", "ip link; ip addr; ip route; nft -a list ruleset")
}

func (s *server) run(name string, args ...string) string {
	s.t.Helper()
	var out []byte
	var err error
	s.do(func() { out, err = exec.Command(name, args...).CombinedOutput() })
	if err != nil {
		s.t.Fatalf("%s: %s %s: %v\n%s", s.name, name, strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return string(out)
}

func (s *server) do(f func()) {
	s.t.Helper()
	inThread(func() {
		if err := netns.Set(s.ns); err != nil {
			s.t.Error(err)
			return
		}
		f()
	})
}

func inThread(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		f()
	}()
	<-done
}

func serve(t testing.TB, network, address string) {
	listener := must(net.Listen(network, address))(t)
	t.Cleanup(func() { listener.Close() })
}

func newSecret(t testing.TB) (deploykit.NetworkSecret, deploykit.NetworkKey) {
	t.Helper()
	secret := make(deploykit.NetworkSecret, 32)
	rand.Read(secret)
	return secret, must(secret.Key())(t)
}
