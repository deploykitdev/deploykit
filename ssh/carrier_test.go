package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type fakeSSHD struct {
	port     int
	hostKey  ssh.Signer
	offered  atomic.Bool
	listener net.Listener
	config   *ssh.ServerConfig
	bridge   func(ssh.Channel)
}

func newFakeSSHD(t *testing.T, authorizedKeys, bridge string) *fakeSSHD {
	t.Helper()
	sshd := newFakeSSHDInMemory(t, authorizedKeys, func(ch ssh.Channel) { Bridge(bridge, ch, ch) })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	sshd.listener, sshd.port = l, l.Addr().(*net.TCPAddr).Port
	return sshd
}

func newFakeSSHDInMemory(t *testing.T, authorizedKeys string, bridge func(ssh.Channel)) *fakeSSHD {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	sshd := &fakeSSHD{hostKey: hostKey, bridge: bridge}
	sshd.config = &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			sshd.offered.Store(true)
			b, _ := os.ReadFile(authorizedKeys)
			for line := range strings.SplitSeq(string(b), "\n") {
				k, _, opts, _, err := ssh.ParseAuthorizedKey([]byte(line))
				if err == nil && meta.User() == sshUser && sameKey(k, key) && strings.Contains(strings.Join(opts, ","), `command="`+bridgeCommand+`"`) {
					return &ssh.Permissions{}, nil
				}
			}
			return nil, errors.New("not in authorized_keys")
		},
	}
	sshd.config.AddHostKey(hostKey)
	return sshd
}

func (sshd *fakeSSHD) answerConnections() {
	go func() {
		for {
			conn, err := sshd.listener.Accept()
			if err != nil {
				return
			}
			go sshd.serve(conn)
		}
	}()
}

func (sshd *fakeSSHD) serve(conn net.Conn) {
	sc, chans, reqs, err := ssh.NewServerConn(conn, sshd.config)
	if err != nil {
		conn.Close()
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer ch.Close()
			for r := range creqs {
				if r.Type != "exec" {
					r.Reply(false, nil)
					continue
				}
				r.Reply(true, nil)
				sshd.bridge(ch)
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				return
			}
		}()
	}
}

func exercise(t *testing.T, d *testDeploykit, a *testAgent, srv *deploykit.Server) {
	t.Helper()
	ctx := context.Background()
	if _, err := d.Info(ctx, org, srv.ID); err != nil {
		t.Fatalf("info: %v", err)
	}
	var out strings.Builder
	if code, err := d.Exec(ctx, org, srv.ID, []string{"sh", "-c", "echo oops >&2; echo hi"}, &out, nil); err != nil || code != 0 || out.String() != "hi\n" {
		t.Fatalf("exec: %q, %d, %v", out.String(), code, err)
	}
	job := startJob(t, d, a, srv)
	a.jobs.write(job.ID, "done\n")
	a.jobs.finish(job.ID, 0)
	waitJob(t, d.st, job.ID, deploykit.JobSucceeded)
	if got := d.st.output(job.ID); got != "done\n" {
		t.Fatalf("job output %q", got)
	}
}

func TestCarriers(t *testing.T) {
	t.Parallel()
	t.Run("Direct", func(t *testing.T) {
		d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		a.run(t)
		waitFor(t, "a direct session", func() bool { return d.status(org, srv.ID).Via == deploykit.CarrierDirect })
		exercise(t, d, a, srv)
	})

	t.Run("SSH", func(t *testing.T) {
		d := newDialingDeploykit(t)
		dir := t.TempDir()
		p := Paths{
			Config:         filepath.Join(dir, "config.json"),
			Key:            filepath.Join(dir, "agent_key"),
			AuthorizedKeys: filepath.Join(dir, "authorized_keys"),
			SSHCarrier:     filepath.Join(dir, "ssh-carrier"),
			Bridge:         filepath.Join(shortDir(t), "b.sock"),
			Bin:            agentBin,
			SSHHostKeys:    filepath.Join(dir, "ssh_host_*_key.pub"),
		}
		sshd := newFakeSSHD(t, p.AuthorizedKeys, p.Bridge)
		os.WriteFile(p.SSHCarrier, []byte("ok "+strconv.Itoa(sshd.port)+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "ssh_host_ed25519_key.pub"), []byte(authorizedKey(sshd.hostKey.PublicKey())+" root@test\n"), 0o644)

		srv, join := d.newServer(t, &deploykit.Server{IPv4: loopback, SSHPort: sshd.port})
		a := newAgentAt(t, p, join, func(c *config) { c.URL = "" })
		sshd.answerConnections()
		a.run(t)
		waitFor(t, "an ssh session", func() bool { return d.status(org, srv.ID).Via == deploykit.CarrierSSH })
		exercise(t, d, a, srv)
		waitFor(t, "deploykit to trust the sshd key the agent reported", func() bool {
			return d.st.server(srv.ID).SSHHostKey == authorizedKey(sshd.hostKey.PublicKey())
		})
	})

	t.Run("Listen", func(t *testing.T) {
		d := newDialingDeploykit(t)
		port := freePort(t)
		srv, join := d.newServer(t, &deploykit.Server{IPv4: loopback, ListenPort: port})
		a := newAgent(t, join, func(c *config) { c.URL, c.Listen = "", "127.0.0.1:"+strconv.Itoa(port) })
		a.run(t)
		waitFor(t, "a listen session", func() bool { return d.status(org, srv.ID).Via == deploykit.CarrierListen })
		exercise(t, d, a, srv)
	})
}

func newDialingDeploykit(t *testing.T) *testDeploykit {
	t.Helper()
	st := newStore()
	s := newTestService(t, st, deploykit.Keyring{Current: deploykit.NewKey()})
	s.DialAfter = 0
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &testDeploykit{AgentService: s, st: st, stop: func() { s.Close() }}
}

func bridgeInMemory(a *testAgent) func(ssh.Channel) {
	return func(ch ssh.Channel) {
		ours, theirs := bufferedPipe()
		go a.establish(theirs, deploykit.CarrierSSH)
		go func() {
			io.Copy(ours, ch)
			ours.Close()
		}()
		io.Copy(ch, ours)
	}
}

func TestAgentService_DropsASilentSessionOverSSH(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDialingDeploykit(t)
		d.Keepalive = 10 * time.Second
		srv, join := d.newServer(t, nil)
		withoutPings := func(c *config) { c.KeepaliveSeconds = int(noTimeout.Seconds()) }
		a := newAgent(t, join, withoutPings)
		d.enroll(t, srv, a)
		defer a.endSessions()
		sshd := newFakeSSHDInMemory(t, a.paths.AuthorizedKeys, bridgeInMemory(a))
		silent := make(chan struct{})
		d.dialTCP = func(context.Context, netip.AddrPort) (net.Conn, error) {
			select {
			case <-silent:
				return nil, errors.New("no route to host")
			default:
			}
			ours, theirs := bufferedPipe()
			go sshd.serve(theirs)
			return &gatedConn{Conn: ours, gate: silent, closed: make(chan struct{})}, nil
		}
		srv = d.st.server(srv.ID)
		srv.IPv4, srv.SSHPort = loopback, 22
		go d.dial(srv, deploykit.CarrierSSH)
		waitFor(t, "an ssh session", func() bool { return d.status(org, srv.ID).Via == deploykit.CarrierSSH })

		close(silent)
		time.Sleep(d.quietBeforePinging() + missedKeepalives*d.Keepalive)
		synctest.Wait()
		if d.status(org, srv.ID).Connected {
			t.Error("a session whose server went silent is still up")
		}
		t0 := time.Now()
		d.stop()
		if took := time.Since(t0); took > 0 {
			t.Errorf("Close waited %s for a server that doesn't answer", took)
		}
	})
}

func TestAgentService_GivesUpOnAnSSHDThatGoesQuietAfterTheLogin(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDialingDeploykit(t)
		d.HandshakeTimeout = 10 * time.Second
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		sshd := newFakeSSHDInMemory(t, a.paths.AuthorizedKeys, nil)
		loggedIn := make(chan struct{})
		d.dialTCP = func(context.Context, netip.AddrPort) (net.Conn, error) {
			ours, theirs := bufferedPipe()
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(theirs, sshd.config)
				if err != nil {
					t.Error(err)
					return
				}
				go ssh.DiscardRequests(reqs)
				close(loggedIn)
				for range chans {
				}
			}()
			return ours, nil
		}
		srv = d.st.server(srv.ID)
		srv.IPv4, srv.SSHPort = loopback, 22
		dialled := make(chan error, 1)
		t0 := time.Now()
		go func() { dialled <- d.dial(srv, deploykit.CarrierSSH) }()
		await(t, "the login", loggedIn)
		if err := await(t, "deploykit to give up", dialled); !errors.Is(err, errSSHBridge) {
			t.Errorf("dial: %v, want errSSHBridge", err)
		}
		if took := time.Since(t0); took != d.HandshakeTimeout {
			t.Errorf("deploykit gave up on an sshd that never opens the session after %s, want %s", took, d.HandshakeTimeout)
		}
	})
}

func TestAgentService_SSHRefusalIsReported(t *testing.T) {
	t.Parallel()
	d := newDialingDeploykit(t)
	dir := t.TempDir()
	sshd := newFakeSSHD(t, filepath.Join(dir, "authorized_keys"), filepath.Join(dir, "b.sock"))
	sshd.answerConnections()
	srv, _ := d.newServer(t, &deploykit.Server{IPv4: loopback, SSHPort: sshd.port})
	waitFor(t, "the refusal to be recorded", func() bool {
		cs := d.st.server(srv.ID).Carriers
		return len(cs) == 1 && cs[0].Carrier == deploykit.CarrierSSH && cs[0].Problem != nil && cs[0].Problem.Text == errSSHRefused.Text
	})
}
