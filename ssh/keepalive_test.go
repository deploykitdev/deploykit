package ssh

import (
	"context"
	"encoding/json"
	"io"
	"net"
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
	in, out chan []byte
	unread  []byte
	closed  chan struct{}
	close   *sync.Once
}

func bufferedPipe() (a, b net.Conn) {
	ab, ba, closed, once := make(chan []byte, 64), make(chan []byte, 64), make(chan struct{}), &sync.Once{}
	return &bufferedConn{in: ba, out: ab, closed: closed, close: once}, &bufferedConn{in: ab, out: ba, closed: closed, close: once}
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	if len(c.unread) == 0 {
		select {
		case c.unread = <-c.in:
		case <-c.closed:
			return 0, io.EOF
		}
	}
	n := copy(p, c.unread)
	c.unread = c.unread[n:]
	return n, nil
}

func (c *bufferedConn) Write(p []byte) (int, error) {
	select {
	case c.out <- slices.Clone(p):
		return len(p), nil
	case <-c.closed:
		return 0, net.ErrClosed
	}
}

func (c *bufferedConn) Close() error {
	c.close.Do(func() { close(c.closed) })
	return nil
}

func (c *bufferedConn) RemoteAddr() net.Addr { return addr("peer") }
func (c *bufferedConn) LocalAddr() net.Addr  { return addr("here") }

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
			if !keepAlive(ctx, deploykitEnd, deploykitEnd.heard, s.agentPingsFirst(), s.Keepalive) {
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

func TestAgentService_CollectsMetricsFromAnAgentThatCannotStream(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, _ := d.newServer(t, nil)
	deploykitEnd, agentEnd := sshPair(t, unwrapped)
	defer agentEnd.Close()
	now := time.Now().UTC().Truncate(time.Minute)
	page := metricMinutesResult{Minutes: wireMetricsOf([]*deploykit.ServerMetrics{fullMetrics(now.Add(-2 * time.Minute)), fullMetrics(now.Add(-time.Minute))})}
	go func() {
		for nc := range agentEnd.chans {
			ch, reqs, err := nc.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(reqs)
			value, _ := json.Marshal(page)
			res, _ := json.Marshal(result{Value: value})
			ch.SendRequest(reqResult, false, res)
			ch.Close()
		}
	}()
	sess := &session{serverID: srv.ID, orgID: org, conn: &ssh.ServerConn{Conn: deploykitEnd}}
	if err := d.collectMetricMinutes(t.Context(), sess); err != nil {
		t.Fatal(err)
	}
	if got := d.st.minuteTimes(srv.ID); len(got) != len(page.Minutes) {
		t.Errorf("stored %v, want the %d minutes in the result", got, len(page.Minutes))
	}
}

func TestAgent_AnswersADeploykitThatCannotReadAStream(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Minute)
	a := agentOn(t, Paths{}, &fakeMachine{}, newFakeJobs(), &fakeUpdater{})
	a.metrics.record(now.Add(-2*time.Minute), now.Add(-time.Minute))
	value, err := a.do(t.Context(), nil, request{Op: opMetricMinutes, Args: json.RawMessage(`{"after":"0001-01-01T00:00:00Z","until":"` + now.Format(time.RFC3339) + `"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if res, ok := value.(metricMinutesResult); !ok || len(res.Minutes) != 2 {
		t.Errorf("answered %+v, want both minutes in the result", value)
	}
}

type writeSizes struct {
	io.Writer
	largest int
}

func (w *writeSizes) Write(p []byte) (int, error) {
	w.largest = max(w.largest, len(p))
	return w.Writer.Write(p)
}

func TestStreamMetrics_LeavesNoLargePacketForTheReaderToKeep(t *testing.T) {
	t.Parallel()
	page := make([]*deploykit.ServerMetrics, maxMetricMinutes)
	for i := range page {
		page[i] = fullMetrics(time.Now())
	}
	sizes := &writeSizes{Writer: io.Discard}
	if err := streamMetrics(sizes, wireMetricsOf(page)); err != nil {
		t.Fatal(err)
	}
	if sizes.largest > 4<<10 {
		t.Errorf("a page of metrics was written in pieces of up to %d bytes", sizes.largest)
	}
}
