package ssh

import (
	"context"
	"net"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type sshEnd struct {
	ssh.Conn
	heard *heardConn
	chans <-chan ssh.NewChannel
	pings atomic.Int64
}

func (e *sshEnd) answerPings(reqs <-chan *ssh.Request) {
	for r := range reqs {
		e.pings.Add(1)
		r.Reply(true, nil)
	}
}

type bufferedConn struct {
	net.Conn
	written chan []byte
	closed  chan struct{}
	once    sync.Once
}

func bufferedPipe() (a, b net.Conn) {
	x, y := net.Pipe()
	return newBufferedConn(x), newBufferedConn(y)
}

func newBufferedConn(conn net.Conn) *bufferedConn {
	c := &bufferedConn{Conn: conn, written: make(chan []byte, 64), closed: make(chan struct{})}
	go c.send()
	return c
}

func (c *bufferedConn) send() {
	defer c.Close()
	for {
		select {
		case b := <-c.written:
			if _, err := c.Conn.Write(b); err != nil {
				return
			}
		case <-c.closed:
			return
		}
	}
}

func (c *bufferedConn) Write(p []byte) (int, error) {
	select {
	case c.written <- slices.Clone(p):
		return len(p), nil
	case <-c.closed:
		return 0, net.ErrClosed
	}
}

func (c *bufferedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func sshPair(t *testing.T, wrap func(net.Conn) net.Conn) (deploykitEnd, agentEnd *sshEnd) {
	t.Helper()
	ours, theirs := bufferedPipe()
	deploykitEnd, agentEnd = &sshEnd{heard: newHeardConn(ours)}, &sshEnd{heard: newHeardConn(wrap(theirs))}
	kp := newKeyPair(deploykit.NewKey())
	var wg sync.WaitGroup
	wg.Go(func() {
		cfg := &ssh.ServerConfig{NoClientAuth: true}
		cfg.AddHostKey(kp.session)
		sc, chans, reqs, err := ssh.NewServerConn(deploykitEnd.heard, cfg)
		if err != nil {
			t.Error(err)
			return
		}
		deploykitEnd.Conn, deploykitEnd.chans = sc, chans
		go deploykitEnd.answerPings(reqs)
	})
	c, chans, reqs, err := ssh.NewClientConn(agentEnd.heard, "", &ssh.ClientConfig{HostKeyCallback: ssh.FixedHostKey(kp.session.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	agentEnd.Conn, agentEnd.chans = c, chans
	go agentEnd.answerPings(reqs)
	wg.Wait()
	return deploykitEnd, agentEnd
}

func unwrapped(c net.Conn) net.Conn { return c }

func TestKeepAlive_OnlyTheAgentPingsAQuietSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deploykitEnd, agentEnd := sshPair(t, unwrapped)
		ctx, cancel := context.WithCancel(t.Context())
		s := &AgentService{Keepalive: 10 * time.Second}
		var wg sync.WaitGroup
		wg.Go(func() {
			if !keepAlive(ctx, deploykitEnd, deploykitEnd.heard, s.quietBeforePinging(), s.Keepalive) {
				t.Error("deploykit gave up on an agent that answers")
			}
		})
		wg.Go(func() {
			if !keepAlive(ctx, agentEnd, agentEnd.heard, s.Keepalive, s.Keepalive) {
				t.Error("the agent gave up on a deploykit that answers")
			}
		})
		time.Sleep(time.Hour)
		if fromAgent, fromDeploykit := deploykitEnd.pings.Load(), agentEnd.pings.Load(); fromAgent < 350 || fromDeploykit != 0 {
			t.Errorf("in a quiet hour the agent sent %d pings and deploykit %d, want one every 10s and none", fromAgent, fromDeploykit)
		}
		cancel()
		wg.Wait()
		deploykitEnd.Close()
		agentEnd.Close()
	})
}

func TestKeepAlive_DropsAPeerThatWentSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate, closed := make(chan struct{}), make(chan struct{})
		deploykitEnd, agentEnd := sshPair(t, func(c net.Conn) net.Conn { return &gatedConn{Conn: c, gate: gate, closed: closed} })
		close(gate)
		if keepAlive(t.Context(), deploykitEnd, deploykitEnd.heard, 15*time.Second, 10*time.Second) {
			t.Fatal("a peer that reads nothing counted as answering")
		}
		lastHeard := time.Duration(deploykitEnd.heard.lastHeard.Load())
		if silence := time.Since(deploykitEnd.heard.opened) - lastHeard; silence != 35*time.Second {
			t.Errorf("a silent peer was dropped after %s, want 35s", silence)
		}
		deploykitEnd.Close()
		agentEnd.Close()
	})
}

func TestAgent_LeavesADeploykitThatWentSilent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, func(c *config) { c.KeepaliveSeconds = 10 })
		silent := make(chan struct{})
		var dials atomic.Int32
		tr := d.httpClient.Transport.(*http.Transport).Clone()
		dial := tr.DialContext
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial(ctx, network, addr)
			if err != nil || dials.Add(1) > 1 {
				return c, err
			}
			return &gatedConn{Conn: c, gate: silent, closed: make(chan struct{})}, nil
		}
		a.HTTPClient = &http.Client{Transport: tr}
		a.run(t)
		synctest.Wait()
		first := d.current(srv.ID)
		if first == nil {
			t.Fatal("no session")
		}
		close(silent)
		time.Sleep(time.Minute)
		synctest.Wait()
		if now := d.current(srv.ID); now == nil || now == first {
			t.Errorf("session %+v, want a new one in place of the one deploykit fell silent on", d.status(org, srv.ID))
		}
	})
}
