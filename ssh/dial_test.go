package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

func TestDialPlan(t *testing.T) {
	t.Parallel()
	now := time.Now()
	both := deploykit.Server{IPv4: loopback, SSHPort: 22, ListenPort: 8722, AgentKey: "k"}
	with := func(s deploykit.Server, edit func(*deploykit.Server)) deploykit.Server {
		edit(&s)
		return s
	}
	ssh, listen := deploykit.CarrierSSH, deploykit.CarrierListen
	for _, tc := range []struct {
		name     string
		srv      deploykit.Server
		direct   bool
		down     time.Time
		want     []deploykit.Carrier
		wantWait time.Duration
	}{
		{"NoAddress", deploykit.Server{SSHPort: 22, AgentKey: "k"}, true, now.Add(-time.Hour), nil, 0},
		{"IPv6Only", deploykit.Server{IPv6: netip.MustParseAddr("2001:db8::1"), SSHPort: 22, AgentKey: "k"}, false, now, []deploykit.Carrier{ssh}, 0},
		{"NoAgentAndNoJoin", with(both, func(s *deploykit.Server) { s.AgentKey = "" }), true, now.Add(-time.Hour), nil, 0},
		{"JoinPending", with(both, func(s *deploykit.Server) { s.AgentKey, s.JoinNonce = "", []byte{1} }), false, now, []deploykit.Carrier{ssh, listen}, 0},
		{"DownLessThanDialAfter", both, true, now.Add(-10 * time.Second), []deploykit.Carrier{ssh, listen}, 20 * time.Second},
		{"DownForDialAfter", both, true, now.Add(-30 * time.Second), []deploykit.Carrier{ssh, listen}, 0},
		{"LastViaListen", with(both, func(s *deploykit.Server) { s.Via = listen }), true, now, []deploykit.Carrier{listen, ssh}, 0},
		{"LastViaDirect", with(both, func(s *deploykit.Server) { s.Via = deploykit.CarrierDirect }), true, now, []deploykit.Carrier{ssh, listen}, 30 * time.Second},
		{"NoDirectURL", both, false, now, []deploykit.Carrier{ssh, listen}, 0},
		{"NoPorts", with(both, func(s *deploykit.Server) { s.SSHPort, s.ListenPort = 0, 0 }), false, now, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, wait := dialPlan(&tc.srv, tc.direct, tc.down, now, 30*time.Second)
			if !slices.Equal(got, tc.want) || wait != tc.wantWait {
				t.Fatalf("got %v after %s, want %v after %s", got, wait, tc.want, tc.wantWait)
			}
		})
	}
}

func TestAgentService_DialLoopWakesOnlyForItsServer(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	dialledLater := func() *deploykit.Server { return &deploykit.Server{IPv4: loopback, ListenPort: 1} }
	changed, _ := d.newServer(t, dialledLater())
	quiet, _ := d.newServer(t, dialledLater())
	waitFor(t, "both loops to wait", func() bool {
		return d.st.agentReadCount(changed.ID) == 1 && d.st.agentReadCount(quiet.ID) == 1
	})

	d.mu.Lock()
	d.signalLocked(changed.ID)
	d.mu.Unlock()

	waitFor(t, "the changed server's loop to read it again", func() bool { return d.st.agentReadCount(changed.ID) > 1 })
	time.Sleep(50 * time.Millisecond)
	if n := d.st.agentReadCount(quiet.ID); n != 1 {
		t.Fatalf("the other server was read %d times more, want 0", n-1)
	}
}

func TestAgentService_DialLoopSleepsWhileConnected(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		d.addressChangePoll = 10 * time.Millisecond
		d.DialAfter = 0
		d.dialTCP = func(context.Context, netip.AddrPort) (net.Conn, error) { return nil, errors.New("connection refused") }
		srv, join := d.newServer(t, &deploykit.Server{IPv4: loopback, ListenPort: 1})
		a := newAgent(t, join, func(c *config) { c.Listen = "" })
		a.HTTPClient = d.httpClient
		stop := a.run(t)
		waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })

		const longerThanTheBackoff = time.Minute
		time.Sleep(longerThanTheBackoff)
		before := d.st.agentReadCount(srv.ID)
		time.Sleep(longerThanTheBackoff)
		if n := d.st.agentReadCount(srv.ID); n != before {
			t.Fatalf("a connected server was read %d times in %s, want 0", n-before, longerThanTheBackoff)
		}

		stop()
		synctest.Wait()
		if d.st.agentReadCount(srv.ID) == before {
			t.Error("the loop didn't go on once the server disconnected")
		}
	})
}

func TestAgentService_ServerWithNothingToDialIsNotPolled(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.addressChangePoll = 5 * time.Millisecond
	defer d.stop()
	brought, _ := d.newServer(t, &deploykit.Server{Status: deploykit.ServerRunning})
	made, _ := d.newServer(t, &deploykit.Server{Status: deploykit.ServerStarting, ListenPort: 1})
	waitFor(t, "the brought server's loop to end", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return !d.dialing[brought.ID]
	})
	reads := d.st.agentReadCount(brought.ID)
	waitFor(t, "the server being made to be read again and again", func() bool { return d.st.agentReadCount(made.ID) > 5 })
	if n := d.st.agentReadCount(brought.ID); n != reads {
		t.Errorf("a server with no address was read %d times more, want 0", n-reads)
	}
}

func TestAgentService_DialLoopEndsWithItsServer(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	newAgent(t, join, nil).run(t)
	waitFor(t, "a session", func() bool { return d.st.server(srv.ID).Status == deploykit.ServerReady })

	if err := d.st.DeleteServer(context.Background(), org, srv.ID, deploykit.ServerReady); err != nil {
		t.Fatal(err)
	}
	d.Disconnect(org, srv.ID)
	waitFor(t, "the loop to end", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.sessions[srv.ID] == nil && !d.dialing[srv.ID] && d.changed[srv.ID] == nil
	})
}

// fail2ban bans after 5 failures in 10 minutes by default; the ssh
// carrier must stay under that and spread its tries out.
func TestAgentService_SSHFailuresStayUnderFail2ban(t *testing.T) {
	t.Parallel()
	now := time.Now()
	s := NewAgentService(deploykit.Keyring{Current: deploykit.NewKey()}, nil, nil, nil, nil)
	s.Now = func() time.Time { return now }
	id := deploykit.NewID[deploykit.Server](&deploykit.IDGenerator{}, now)
	var times []time.Time
	for range 30 * 60 {
		if ok, _ := s.sshAllowed(id); ok {
			s.sshFailed(id)
			times = append(times, now)
		}
		now = now.Add(time.Second)
	}
	for i := range times {
		in := 0
		for _, u := range times[i:] {
			if u.Sub(times[i]) < s.SSHFailureWindow {
				in++
			}
		}
		if in > s.SSHFailureLimit {
			t.Fatalf("%d failures within %s of %s", in, s.SSHFailureWindow, times[i])
		}
	}
	if len(times) < 2 || times[1].Sub(times[0]) != s.SSHFailureWindow/time.Duration(s.SSHFailureLimit) {
		t.Fatalf("failures at %v, want them spread one per %s", times, s.SSHFailureWindow/time.Duration(s.SSHFailureLimit))
	}
}

func TestAgentService_RecordDialProblem_WritesOnlyAChange(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, _ := d.newServer(t, nil)
	before := d.st.carrierWriteCount()
	for range 3 {
		d.recordDialProblem(d.st.server(srv.ID), deploykit.CarrierSSH, errSSHRefused)
	}
	if n := d.st.carrierWriteCount() - before; n != 1 {
		t.Fatalf("the same problem three times made %d writes, want 1", n)
	}
	d.recordDialProblem(d.st.server(srv.ID), deploykit.CarrierSSH, errSSHFailed)
	if n := d.st.carrierWriteCount() - before; n != 2 {
		t.Fatalf("another problem made %d writes in all, want 2", n)
	}
}

func TestAgentService_DialSSH_UnexpectedHostKeyNeverGetsTheTunnelKey(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	dir := t.TempDir()
	sshd := newFakeSSHD(t, filepath.Join(dir, "authorized_keys"), filepath.Join(dir, "b.sock"))
	sshd.answerConnections()
	srv, _ := d.newServer(t, nil)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	trusted, err := ssh.NewPublicKey(other.Public())
	if err != nil {
		t.Fatal(err)
	}
	srv = d.st.server(srv.ID)
	srv.IPv4, srv.SSHPort, srv.SSHHostKey = loopback, sshd.port, authorizedKey(trusted)

	if err := d.dialSSH(srv); !errors.Is(err, errSSHHostKey) {
		t.Errorf("dial: %v, want errSSHHostKey", err)
	}
	if sshd.offered.Load() {
		t.Fatal("an sshd whose host key deploykit doesn't trust was offered the tunnel key")
	}
}

func TestAgentService_DialSSH_LoginAloneTrustsNoHostKey(t *testing.T) {
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	dir := t.TempDir()
	srv, _ := d.newServer(t, nil)
	keys, err := authorizedKeys(agentBin, d.pins(srv))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "authorized_keys"), []byte(keys), 0o600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(shortDir(t), "b.sock")
	l, err := net.Listen("unix", bridge)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	for range 2 {
		sshd := newFakeSSHD(t, filepath.Join(dir, "authorized_keys"), bridge)
		sshd.answerConnections()
		srv = d.st.server(srv.ID)
		srv.IPv4, srv.SSHPort = loopback, sshd.port
		d.mu.Lock()
		delete(d.sshFailures, srv.ID)
		d.mu.Unlock()
		if err := d.dialSSH(srv); !errors.Is(err, errNoSession) {
			t.Fatalf("dial: %v, want errNoSession, past the login", err)
		}
		if got := d.st.server(srv.ID).SSHHostKey; got != "" {
			t.Fatalf("a first contact made deploykit trust %q", got)
		}
	}
}
