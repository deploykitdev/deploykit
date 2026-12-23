package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

func TestAgentService_Rotation(t *testing.T) {
	t.Parallel()
	st := newStore()
	k1, k2 := deploykit.NewKey(), deploykit.NewKey()
	ctx := context.Background()

	d1 := newDeploykit(t, st, deploykit.Keyring{Current: k1})
	addr := d1.addr()
	live, joinLive := d1.newServer(t, nil)
	stopped, joinStopped := d1.newServer(t, nil)
	agentLive := newAgent(t, joinLive, nil)
	agentStopped := newAgent(t, joinStopped, nil)
	if err := agentStopped.check(ctx, d1.url); err != nil {
		t.Fatal(err)
	}
	agentLive.run(t)
	waitFor(t, "the live agent", func() bool { return d1.status(org, live.ID).Connected })
	d1.stop()

	d2 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2, Previous: []deploykit.Key{k1}}, addr)
	waitFor(t, "the live agent to take k2", func() bool { return firstPin(st.server(live.ID)) == k2.ID() })
	if got := agentLive.pins(t); !slices.Equal(got, []string{k2.ID(), k1.ID()}) {
		t.Errorf("the live agent pins %v", got)
	}

	k2alone := NewAgentService(deploykit.Keyring{Current: k2}, st, st, st, st)
	err := k2alone.Open()
	if deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		k2alone.Close()
		t.Fatalf("k2 alone: %v, want ECONFLICT", err)
	}
	if msg := deploykit.ErrorMessage(err); !strings.Contains(msg, stopped.ID.String()) || strings.Contains(msg, live.ID.String()) {
		t.Errorf("k2 alone: %q, want it to name only %s", msg, stopped.ID)
	}

	agentStopped.run(t)
	waitFor(t, "the late agent to take k2", func() bool { return firstPin(st.server(stopped.ID)) == k2.ID() })
	if err := k2alone.Open(); err != nil {
		t.Fatalf("k2 alone once every agent has k2: %v", err)
	}
	k2alone.Close()
	d2.stop()

	d3 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2}, addr)
	for _, id := range []deploykit.ServerID{live.ID, stopped.ID} {
		waitFor(t, "every agent under k2 alone", func() bool { return d3.status(org, id).Connected })
	}
	if got := agentLive.pins(t); !slices.Equal(got, []string{k2.ID()}) {
		t.Errorf("once k1 is dropped the agent pins %v", got)
	}
}

func rogueListenSession(t *testing.T, port int, id deploykit.ServerID, hostKey ssh.Signer) (*ssh.ServerConn, error) {
	t.Helper()
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	io.WriteString(conn, listenHello(id.String()))
	if _, err := readPreamble(conn); err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return &ssh.Permissions{}, nil }}
	cfg.AddHostKey(hostKey)
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return nil, err
	}
	go func() {
		for r := range reqs {
			r.Reply(r.Type == reqKeepalive, nil)
		}
	}()
	go func() {
		for nc := range chans {
			if ch, reqs, err := nc.Accept(); err == nil {
				go ssh.DiscardRequests(reqs)
				go io.Copy(io.Discard, ch)
			}
		}
	}()
	return sc, nil
}

func rogueExec(t *testing.T, sc *ssh.ServerConn, a *testAgent) bool {
	t.Helper()
	before := a.machine.execCount()
	args, _ := json.Marshal(execArgs{Argv: []string{"true"}})
	req, _ := json.Marshal(request{Protocol: protocol, Op: opExec, Args: args})
	if ch, reqs, err := sc.OpenChannel(chanOp, req); err == nil {
		go ssh.DiscardRequests(reqs)
		io.Copy(io.Discard, ch)
	}
	return a.machine.execCount() > before
}

func TestAgentService_DroppedKeyIsRevokedOnTheAgent(t *testing.T) {
	t.Parallel()
	st := newStore()
	k1, k2 := deploykit.NewKey(), deploykit.NewKey()
	d1 := newDeploykit(t, st, deploykit.Keyring{Current: k1})
	addr := d1.addr()
	srv, join := d1.newServer(t, nil)
	port := freePort(t)
	a := newAgent(t, join, func(c *config) { c.Listen = "127.0.0.1:" + strconv.Itoa(port) })
	a.run(t)
	waitFor(t, "a session under k1", func() bool { return d1.status(org, srv.ID).Connected })
	d1.stop()

	d2 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2, Previous: []deploykit.Key{k1}}, addr)
	waitFor(t, "the agent to take k2", func() bool { return firstPin(st.server(srv.ID)) == k2.ID() })
	d2.stop()
	d3 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2}, addr)
	waitFor(t, "a session under k2 alone", func() bool { return d3.status(org, srv.ID).Connected })
	waitFor(t, "k1 to be dropped", func() bool { return slices.Equal(a.pins(t), []string{k2.ID()}) })

	ak, _ := os.ReadFile(a.paths.AuthorizedKeys)
	if strings.Contains(string(ak), authorizedKey(newKeyPair(k1).tunnel.PublicKey())) {
		t.Errorf("authorized_keys still lets k1's tunnel key log in to sshd as deploykit")
	}
	sc, err := rogueListenSession(t, port, srv.ID, newKeyPair(k1).session)
	if err == nil && rogueExec(t, sc, a) {
		t.Errorf("a deploykit holding only the dropped key k1 ran a command on the agent")
	}
}

func TestAgentService_RevokedKeyLosesItsLiveSession(t *testing.T) {
	t.Parallel()
	st := newStore()
	k1, k2 := deploykit.NewKey(), deploykit.NewKey()
	d1 := newDeploykit(t, st, deploykit.Keyring{Current: k1})
	addr := d1.addr()
	srv, join := d1.newServer(t, nil)
	port := freePort(t)
	a := newAgent(t, join, func(c *config) { c.Listen = "127.0.0.1:" + strconv.Itoa(port) })
	a.run(t)
	waitFor(t, "a session under k1", func() bool { return d1.status(org, srv.ID).Connected })
	d1.stop()
	d2 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2, Previous: []deploykit.Key{k1}}, addr)
	waitFor(t, "the agent to pin k2 and k1", func() bool { return firstPin(st.server(srv.ID)) == k2.ID() })
	d2.stop()
	waitFor(t, "the listen port", func() bool { return dialable(port) })

	rogue, err := rogueListenSession(t, port, srv.ID, newKeyPair(k1).session)
	if err != nil {
		t.Fatalf("rogue refused while its key was pinned: %v", err)
	}
	defer rogue.Close()
	revoked := make(chan struct{})
	go func() {
		rogue.Wait()
		close(revoked)
	}()

	d3 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2}, addr)
	srv = st.server(srv.ID)
	srv.IPv4, srv.ListenPort = loopback, port
	go d3.dial(srv, deploykit.CarrierListen)
	waitFor(t, "the agent to pin k2 alone", func() bool { return slices.Equal(a.pins(t), []string{k2.ID()}) })
	select {
	case <-revoked:
	case <-time.After(5 * time.Second):
		t.Error("after k1 was revoked, a session opened under k1 stayed open")
	}
	if rogueExec(t, rogue, a) {
		t.Errorf("after k1 was revoked, a session opened under k1 still ran a command")
	}
}

func TestAgentService_PinsPushThatFailsHalfwayIsRetried(t *testing.T) {
	t.Parallel()
	halfway := func(t *testing.T) (st *store, a *testAgent, d *testDeploykit, srv *deploykit.Server, k1, k2 deploykit.Key, heal, stop func()) {
		st = newStore()
		k1, k2 = deploykit.NewKey(), deploykit.NewKey()
		d1 := newDeploykit(t, st, deploykit.Keyring{Current: k1})
		srv, join := d1.newServer(t, nil)
		a = newAgent(t, join, nil)
		if err := a.check(context.Background(), d1.url); err != nil {
			t.Fatal(err)
		}
		addr := d1.addr()
		d1.stop()

		var failing atomic.Bool
		failing.Store(true)
		a = agentOn(t, a.paths, &fakeMachine{putErr: func(path string) error {
			if failing.Load() && path == a.paths.AuthorizedKeys {
				return errors.New("read-only file system")
			}
			return nil
		}}, newFakeJobs(), &fakeUpdater{})
		d = newDeploykitAt(t, st, deploykit.Keyring{Current: k2, Previous: []deploykit.Key{k1}}, addr)
		stop = a.run(t)
		waitFor(t, "the config to pin k2 and k1", func() bool { return slices.Equal(a.pins(t), []string{k2.ID(), k1.ID()}) })
		waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
		return st, a, d, srv, k1, k2, func() { failing.Store(false) }, stop
	}
	authorized := func(a *testAgent) []string {
		ak, _ := os.ReadFile(a.paths.AuthorizedKeys)
		return authorizedKeyIDs(string(ak))
	}

	t.Run("AtTheNextSession", func(t *testing.T) {
		_, a, d, srv, k1, k2, heal, _ := halfway(t)
		heal()
		d.Disconnect(org, srv.ID)
		waitFor(t, "authorized_keys to hold k2's tunnel key", func() bool {
			return slices.Equal(authorized(a), []string{k2.ID(), k1.ID()})
		})
	})
	t.Run("AtTheAgentsStart", func(t *testing.T) {
		_, a, d, _, k1, k2, _, stop := halfway(t)
		stop()
		d.stop()
		agentOn(t, a.paths, &fakeMachine{}, newFakeJobs(), &fakeUpdater{}).run(t)
		waitFor(t, "authorized_keys to hold k2's tunnel key", func() bool {
			return slices.Equal(authorized(a), []string{k2.ID(), k1.ID()})
		})
	})
}
