package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

func (s *AgentService) startDialing(id deploykit.ServerID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.ctx.Err() != nil || s.dialing[id] || s.sessions[id] != nil {
		return
	}
	if s.downSince[id].IsZero() {
		s.downSince[id] = s.Now()
	}
	s.dialing[id] = true
	s.wg.Go(func() { s.dialLoop(id) })
}

func (s *AgentService) stopDialing(id deploykit.ServerID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopDialingLocked(id)
}

func (s *AgentService) stopDialingLocked(id deploykit.ServerID) {
	delete(s.dialing, id)
	s.signalLocked(id)
}

func (s *AgentService) stopDialingOnceConnected(id deploykit.ServerID) (down time.Time, changed <-chan struct{}, stopped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[id] != nil {
		s.stopDialingLocked(id)
		return time.Time{}, nil, true
	}
	return s.downSince[id], s.changedLocked(id), false
}

func (s *AgentService) dialLoop(id deploykit.ServerID) {
	const first, most = time.Second, 15 * time.Second
	backoff := first
	for s.ctx.Err() == nil {
		down, changed, stopped := s.stopDialingOnceConnected(id)
		if stopped {
			return
		}
		srv, err := s.agents.FindAgentServer(s.ctx, id)
		if deploykit.ErrorCode(err) == deploykit.ENOTFOUND || err == nil && !worthDialing(srv) {
			break
		}
		if err != nil {
			s.Logger.Error("dial: find server", "server", id, "err", err)
			sleep(s.ctx, most)
			continue
		}
		carriers, wait := dialPlan(srv, s.URL != "", down, s.Now(), s.DialAfter)
		if len(carriers) == 0 || wait > 0 {
			if wait == 0 {
				wait = s.addressChangePoll
			}
			select {
			case <-s.ctx.Done():
			case <-changed:
			case <-time.After(wait):
			}
			continue
		}
		var up time.Time
		for _, c := range carriers {
			t0 := time.Now()
			err := s.dial(srv, c)
			if err == nil {
				up = t0
				break
			}
			s.Logger.Info("dial failed", "server", id, "carrier", c, "err", err)
			var problem *deploykit.Error
			if errors.As(err, &problem) && !errors.Is(err, errSSHWait) {
				s.recordDialProblem(srv, c, problem)
			}
		}
		if !up.IsZero() && time.Since(up) > 10*time.Second {
			backoff = first
			continue
		}
		sleep(s.ctx, backoff)
		backoff = min(backoff*2, most)
	}
	s.stopDialing(id)
}

func worthDialing(srv *deploykit.Server) bool {
	awaitsAddress := srv.Status == deploykit.ServerCreating || srv.Status == deploykit.ServerStarting
	carriers, _ := dialPlan(srv, false, time.Time{}, time.Time{}, 0)
	return awaitsAddress || len(carriers) > 0
}

func (s *AgentService) recordDialProblem(srv *deploykit.Server, c deploykit.Carrier, problem *deploykit.Error) {
	cs := withCarrier(srv.Carriers, deploykit.CarrierStatus{Carrier: c, Problem: problem})
	if sameCarriers(cs, srv.Carriers) {
		return
	}
	if _, err := s.servers.UpdateServer(s.ctx, srv.OrganizationID, srv.ID, deploykit.ServerUpdate{Carriers: &cs}); err != nil {
		s.Logger.Error("record a dial's problem", "server", srv.ID, "err", err)
	}
}

func dialPlan(srv *deploykit.Server, direct bool, downSince, now time.Time, dialAfter time.Duration) ([]deploykit.Carrier, time.Duration) {
	if !dialAddr(srv).IsValid() || (srv.AgentKey == "" && srv.JoinNonce == nil) {
		return nil, 0
	}
	var cs []deploykit.Carrier
	if srv.SSHPort != 0 {
		cs = append(cs, deploykit.CarrierSSH)
	}
	if srv.ListenPort != 0 {
		cs = append(cs, deploykit.CarrierListen)
	}
	if len(cs) == 0 {
		return nil, 0
	}
	if i := slices.Index(cs, srv.Via); i >= 0 {
		cs[0], cs[i] = cs[i], cs[0]
		return cs, 0
	}
	if !direct {
		return cs, 0
	}
	if wait := downSince.Add(dialAfter).Sub(now); wait > 0 {
		return cs, wait
	}
	return cs, 0
}

func dialAddr(srv *deploykit.Server) netip.Addr {
	if srv.IPv4.IsValid() {
		return srv.IPv4
	}
	return srv.IPv6
}

var (
	errSSHRefused  = deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd refused deploykit's login. Check that it lets the user deploykit in, as AllowUsers, AllowGroups and DenyUsers decide.")
	errSSHHostKey  = deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd showed a host key that isn't the one deploykit trusts.")
	errSSHBridge   = deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd let deploykit in but couldn't reach the agent.")
	errSSHFailed   = deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd didn't complete a login.")
	errNoSession   = deploykit.Errorf(deploykit.ECONFLICT, "The server was reached, but no session with its agent began.")
	errSSHWait     = errors.New("waiting after a failed sshd login, to stay under fail2ban's limit")
	errUnreachable = func(port int) *deploykit.Error {
		return deploykit.Errorf(deploykit.ECONFLICT, "Nothing answered on port {port}.", deploykit.Params{"port": port})
	}
)

func (s *AgentService) dial(srv *deploykit.Server, c deploykit.Carrier) error {
	switch c {
	case deploykit.CarrierSSH:
		return s.dialSSH(srv)
	case deploykit.CarrierListen:
		conn, err := s.dialTCP(s.ctx, netip.AddrPortFrom(dialAddr(srv), uint16(srv.ListenPort)))
		if err != nil {
			return fmt.Errorf("%w: %w", errUnreachable(srv.ListenPort), err)
		}
		if _, err := io.WriteString(conn, listenHello(srv.ID.String())); err != nil {
			conn.Close()
			return fmt.Errorf("%w: %w", errNoSession, err)
		}
		if err := s.serveListen(conn, srv.ID); err != nil {
			return fmt.Errorf("%w: %w", errNoSession, err)
		}
		return nil
	}
	return fmt.Errorf("deploykit dials no %s carrier", c)
}

func dialTCP(ctx context.Context, ap netip.AddrPort) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
	return d.DialContext(ctx, "tcp", ap.String())
}

func (s *AgentService) dialSSH(srv *deploykit.Server) error {
	if ok, until := s.sshAllowed(srv.ID); !ok {
		return fmt.Errorf("%w until %s", errSSHWait, until.Format(time.TimeOnly))
	}
	ap := netip.AddrPortFrom(dialAddr(srv), uint16(srv.SSHPort))
	conn, err := s.dialTCP(s.ctx, ap)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnreachable(srv.SSHPort), err)
	}
	var seen string
	var hostKeyErr error
	cfg := &ssh.ClientConfig{
		User: sshUser,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(s.keyPair(firstPin(srv)).tunnel)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = authorizedKey(key)
			if srv.SSHHostKey != "" && srv.SSHHostKey != seen {
				hostKeyErr = fmt.Errorf("%w: sshd's host key is %s", errSSHHostKey, ssh.FingerprintSHA256(key))
				return hostKeyErr
			}
			return nil
		},
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
	}
	conn.SetDeadline(time.Now().Add(s.HandshakeTimeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, ap.String(), cfg)
	if err != nil {
		conn.Close()
		s.sshFailed(srv.ID)
		switch {
		case hostKeyErr != nil:
			return hostKeyErr
		case strings.Contains(err.Error(), "unable to authenticate"):
			return fmt.Errorf("%w: %w", errSSHRefused, err)
		}
		return fmt.Errorf("%w: %w", errSSHFailed, err)
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	ch, chReqs, err := client.OpenChannel("session", nil)
	if err != nil {
		return fmt.Errorf("%w: %w", errSSHBridge, err)
	}
	go ssh.DiscardRequests(chReqs)
	var stderr limitedBuffer
	go stderr.fill(ch.Stderr())
	ok, err := ch.SendRequest("exec", true, ssh.Marshal(struct{ Command string }{bridgeCommand}))
	if err != nil || !ok {
		ch.Close()
		return fmt.Errorf("%w: exec refused (%v)", errSSHBridge, err)
	}
	conn.SetDeadline(time.Time{})
	stream := &chanConn{Channel: ch, carrier: conn, local: addr("deploykit"), remote: addr("ssh:" + ap.String())}
	if err := s.serveSSH(stream, srv.ID, seen); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%w: %w (bridge: %s)", errSSHBridge, err, msg)
		}
		return fmt.Errorf("%w: %w", errNoSession, err)
	}
	return nil
}

func firstPin(srv *deploykit.Server) string {
	if len(srv.AgentPins) == 0 {
		return ""
	}
	return srv.AgentPins[0]
}

func (s *AgentService) sshAllowed(id deploykit.ServerID) (bool, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	recent := slices.DeleteFunc(s.sshFailures[id], func(t time.Time) bool { return now.Sub(t) >= s.SSHFailureWindow })
	s.sshFailures[id] = recent
	if len(recent) == 0 {
		delete(s.sshFailures, id)
		return true, time.Time{}
	}
	next := recent[len(recent)-1].Add(s.SSHFailureWindow / time.Duration(s.SSHFailureLimit))
	if first := recent[0].Add(s.SSHFailureWindow); len(recent) >= s.SSHFailureLimit && first.After(next) {
		next = first
	}
	if now.Before(next) {
		return false, next
	}
	return true, time.Time{}
}

func (s *AgentService) sshFailed(id deploykit.ServerID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sshFailures[id] = append(s.sshFailures[id], s.Now())
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *limitedBuffer) fill(r io.Reader) {
	p := make([]byte, 1024)
	for {
		n, err := r.Read(p)
		b.mu.Lock()
		if room := 1024 - b.buf.Len(); room > 0 {
			b.buf.Write(p[:min(n, room)])
		}
		b.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
