package ssh

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/deploykitdev/deploykit"
)

const (
	keyA = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	keyB = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIG6zBzSZbtDyEyYiCMvCEz8GmPXP4dhMV8Gs+zfN0cK/"
)

func TestAgent_SetupAgain(t *testing.T) {
	t.Parallel()
	k1 := pin{ID: "k1", Session: keyA, Tunnel: keyB}
	k2 := pin{ID: "k2", Session: keyB, Tunnel: keyA}
	j := join{ServerID: "srv_a", Token: "dkj_x", Pins: []pin{k1}}
	a := newAgent(t, j.encode(), func(c *config) { c.Pins = []pin{k2, k1} })
	ctx := context.Background()
	key, _ := os.ReadFile(a.paths.Key)
	a.paths.Metrics, a.paths.AppSpecs = filepath.Join(t.TempDir(), "metrics.v1"), t.TempDir()
	a.paths.Baseline = filepath.Join(t.TempDir(), "baseline.json")
	a.paths.Network = filepath.Join(t.TempDir(), "network.json")
	a.Agent.paths = a.paths
	appSpec := filepath.Join(a.paths.AppSpecs, "app.json")
	if err := errors.Join(os.WriteFile(a.paths.Metrics, []byte("minutes"), 0o600), os.WriteFile(appSpec, []byte("{}"), 0o600), os.WriteFile(a.paths.Baseline, []byte("{}"), 0o600), os.WriteFile(a.paths.Network, []byte("{}"), 0o600)); err != nil {
		t.Fatal(err)
	}

	if err := a.Setup(ctx, j.encode()); err != nil {
		t.Fatal(err)
	}
	if ids := a.pins(t); !slices.Equal(ids, []string{"k1", "k2"}) {
		t.Fatalf("pins after running the old install again: %v", ids)
	}
	k3 := pin{ID: "k3", Session: keyA, Tunnel: keyB}
	if err := a.Setup(ctx, join{ServerID: "srv_a", Pins: []pin{k3}}.encode()); err != nil {
		t.Fatal(err)
	}
	if ids := a.pins(t); !slices.Equal(ids, []string{"k3", "k1"}) {
		t.Fatalf("pins after a newer install: %v, want k2 gone", ids)
	}
	if again, _ := os.ReadFile(a.paths.Key); string(again) != string(key) {
		t.Fatal("the key changed")
	}
	b, _ := os.ReadFile(a.paths.AuthorizedKeys)
	if ids := authorizedKeyIDs(string(b)); !slices.Equal(ids, []string{"k3", "k1"}) {
		t.Fatalf("authorized_keys names %v", ids)
	}

	if _, err := os.Stat(a.paths.Metrics); err != nil {
		t.Fatalf("the same server lost its metrics: %v", err)
	}
	if _, err := os.Stat(appSpec); err != nil {
		t.Fatalf("the same server forgot its apps: %v", err)
	}
	if _, err := os.Stat(a.paths.Network); !os.IsNotExist(err) {
		t.Fatalf("err=%v, want a new network key, since another server may have claimed the old one meanwhile", err)
	}
	if err := os.WriteFile(a.paths.Network, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	j.ServerID = "srv_b"
	if err := a.Setup(ctx, j.encode()); err != nil {
		t.Fatal(err)
	}
	if other, _ := os.ReadFile(a.paths.Key); string(other) == string(key) {
		t.Fatal("another server kept the key")
	}
	if _, err := os.Stat(a.paths.Metrics); !os.IsNotExist(err) {
		t.Fatalf("another server kept the metrics: %v", err)
	}
	if _, err := os.Stat(appSpec); !os.IsNotExist(err) {
		t.Fatalf("another server would run the apps of the one before: %v", err)
	}
	if _, err := os.Stat(a.paths.Baseline); !os.IsNotExist(err) {
		t.Fatalf("another server kept the baseline: %v", err)
	}
	if _, err := os.Stat(a.paths.Network); !os.IsNotExist(err) {
		t.Fatalf("another server kept the network key: %v", err)
	}
}

func TestAgent_Carriers(t *testing.T) {
	t.Parallel()
	a := newAgent(t, join{ServerID: "srv_a", Pins: []pin{{ID: "k1", Session: keyA, Tunnel: keyB}}}.encode(), nil)
	if err := a.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		state string
		want  carrier
	}{
		{"", carrier{Name: "ssh", Problem: problemNotInstalled}},
		{"ok 22,2222\n", carrier{Name: "ssh", Available: true}},
		{"unavailable allow_users AllowUsers root admin\n", carrier{Name: "ssh", Problem: problemAllowUsers, Detail: "AllowUsers root admin"}},
	} {
		os.Remove(a.paths.SSHCarrier)
		if tc.state != "" {
			os.WriteFile(a.paths.SSHCarrier, []byte(tc.state), 0o644)
		}
		cs := a.carriers()
		if cs[1] != tc.want || cs[0].Problem != problemNoURL || cs[2].Problem != problemNotConfigured {
			t.Errorf("state %q: carriers %+v", tc.state, cs)
		}
	}
}

type addrConn struct {
	net.Conn
	addr   net.Addr
	closed bool
}

func (c *addrConn) RemoteAddr() net.Addr { return c.addr }
func (c *addrConn) Close() error         { c.closed = true; return nil }

func TestPendingConns_ManyAddressesInOneSlash64DontEvictDeploykitsDial(t *testing.T) {
	t.Parallel()
	var p pendingConns
	deploykit := &addrConn{addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: 40000}}
	p.add(deploykit)
	for i := range maxPending {
		ip := net.ParseIP("2001:db8::1").To16()
		ip[14], ip[15] = byte(i>>8), byte(i)
		p.add(&addrConn{addr: &net.TCPAddr{IP: ip, Port: 50000}})
	}
	if deploykit.closed {
		t.Errorf("%d streams from as many addresses in one /64 ended deploykit's dial in its handshake", maxPending)
	}
}

func TestAgent_IdleListenConnectionsDontStarveDeploykit(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	port := freePort(t)
	a := newAgent(t, join, func(c *config) { c.URL, c.Listen = "", "127.0.0.1:"+strconv.Itoa(port) })
	d.enroll(t, srv, a)
	a.run(t)
	waitFor(t, "the listen port", func() bool { return dialable(port) })

	var idle []net.Conn
	for range maxClientPending * 2 {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		idle = append(idle, c)
	}
	for _, evicted := range idle[:maxClientPending] {
		io.Copy(io.Discard, evicted)
	}
	srv = d.st.server(srv.ID)
	srv.IPv4, srv.ListenPort = loopback, port
	go d.dial(srv, deploykit.CarrierListen)
	waitFor(t, "the listen session", func() bool { return d.status(org, srv.ID).Connected })
}

func TestAgent_RunReturnsOnlyOnceItsOpsHaveEnded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		a.HTTPClient = d.httpClient
		path := filepath.Join(t.TempDir(), "f")
		writing, finish := make(chan struct{}), make(chan struct{})
		a.machine.putErr = func(p string) error {
			if p == path {
				close(writing)
				<-finish
			}
			return nil
		}
		stop := a.run(t)
		synctest.Wait()
		go d.Put(context.Background(), org, srv.ID, &deploykit.Upload{Path: path, SHA256: sha256Hex(nil), Body: strings.NewReader("")})
		<-writing

		returned := make(chan struct{})
		go func() {
			stop()
			close(returned)
		}()
		synctest.Wait()
		select {
		case <-returned:
			t.Error("the agent's Run returned while it was still writing a file")
		default:
		}
		close(finish)
		<-returned
	})
}

func TestRestrictBridge_OnlyOwnerAndGroupMayConnect(t *testing.T) {
	t.Parallel()
	socket := filepath.Join(shortDir(t), "run", "b.sock")
	if err := os.MkdirAll(filepath.Dir(socket), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := restrictBridge(socket, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{filepath.Dir(socket): 0o750, socket: 0o660} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s: mode %v, want %v", path, got, want)
		}
	}
}
