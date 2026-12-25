package ssh

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type session struct {
	serverID   deploykit.ServerID
	orgID      deploykit.OrganizationID
	via        deploykit.Carrier
	sshHostKey string
	version    string
	agentKey   string
	conn       *ssh.ServerConn
	heard      *heardConn
	since      time.Time
	ctx        context.Context
	wg         sync.WaitGroup
	leave      func()
}

const (
	maxHandshakes       = 1024
	maxClientHandshakes = 128
)

func (s *AgentService) serveListen(conn net.Conn, bound deploykit.ServerID) error {
	return s.serveDialled(conn, deploykit.CarrierListen, bound, "")
}

func (s *AgentService) serveSSH(conn net.Conn, bound deploykit.ServerID, hostKey string) error {
	return s.serveDialled(conn, deploykit.CarrierSSH, bound, hostKey)
}

func (s *AgentService) serveDialled(conn net.Conn, via deploykit.Carrier, bound deploykit.ServerID, sshHostKey string) error {
	sess, err := s.begin(conn, via, bound, sshHostKey, func() {})
	if err != nil {
		return err
	}
	s.attend(sess)
	return nil
}

func (s *AgentService) clientSlot(client string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handshaking[client] >= maxClientHandshakes {
		return nil, errors.New("too many handshakes from this client at once")
	}
	if s.inbound >= maxHandshakes {
		return nil, errors.New("too many handshakes at once")
	}
	s.handshaking[client]++
	s.inbound++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.handshaking[client]--; s.handshaking[client] == 0 {
			delete(s.handshaking, client)
		}
		s.inbound--
	}, nil
}

var (
	errNotServing    = errors.New("deploykit is not serving agents")
	errUnknownServer = errors.New("unknown server")
)

func (s *AgentService) begin(conn net.Conn, via deploykit.Carrier, bound deploykit.ServerID, sshHostKey string, authenticated func()) (begun *session, err error) {
	s.mu.Lock()
	ctx := s.ctx
	if ctx == nil || ctx.Err() != nil {
		s.mu.Unlock()
		conn.Close()
		return nil, errNotServing
	}
	s.serving.Add(1)
	s.mu.Unlock()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	leave := func() {
		stop()
		s.serving.Done()
	}
	defer func() {
		if begun == nil {
			conn.Close()
			leave()
		}
	}()
	timer := time.AfterFunc(s.HandshakeTimeout, func() { conn.Close() })
	defer timer.Stop()

	pre, err := readPreamble(conn)
	if errors.Is(err, errMajor) {
		fmt.Fprintf(conn, "deploykit: unsupported protocol deploykit-agent/%d\r\n", pre.Major)
	}
	if err != nil {
		return nil, err
	}
	id, err := deploykit.ParseID[deploykit.Server](pre.ServerID)
	if err != nil {
		return nil, errUnknownServer
	}
	if !bound.IsZero() && id != bound {
		return nil, fmt.Errorf("a stream carried to %s claims to be %s", bound, id)
	}
	if _, err := s.agents.FindAgentServer(ctx, id); err != nil {
		return nil, errUnknownServer
	}
	kp := s.keyPair(pre.KeyID)
	heard := newHeardConn(conn)
	sc, chans, reqs, err := ssh.NewServerConn(heard, s.serverConfig(ctx, id, pre.ServerID, via, kp))
	if err != nil {
		return nil, fmt.Errorf("handshake: %w", err)
	}
	authenticated()
	srv, err := s.agents.FindAgentServer(ctx, id)
	if err != nil {
		return nil, err
	}
	whileOpen, closed := context.WithCancel(ctx)
	sess := &session{
		serverID:   id,
		orgID:      srv.OrganizationID,
		via:        via,
		sshHostKey: sshHostKey,
		version:    strings.TrimPrefix(string(sc.ClientVersion()), "SSH-2.0-deploykit-agent_"),
		agentKey:   sc.Permissions.Extensions["key"],
		conn:       sc,
		heard:      heard,
		since:      s.Now(),
		ctx:        whileOpen,
		leave:      leave,
	}
	sess.wg.Go(func() {
		defer closed()
		s.answer(sess, chans, reqs)
	})
	defer func() {
		if begun == nil {
			sc.Close()
			sess.wg.Wait()
		}
	}()
	in, pinned, err := s.settlePins(ctx, sess, srv)
	if !timer.Stop() || err != nil {
		return nil, fmt.Errorf("after the handshake: %v", err)
	}
	if err := s.attach(ctx, sess, in, pinned); err != nil {
		return nil, err
	}
	sc.SendRequest(reqAccepted, false, nil)
	s.Logger.Info("server connected", "server", id, "via", via, "agent", sess.version, "key", kp.id)
	sess.wg.Go(func() { s.checkSSHHostKey(ctx, sess, in.SSHHostKeys) })
	sess.wg.Go(func() { s.deleteEndedJobs(ctx, sess) })
	sess.wg.Go(func() { s.collectMetrics(sess) })
	sess.wg.Go(func() { s.OnSession(sess.ctx, sess.orgID, sess.serverID) })
	return sess, nil
}

func (s *AgentService) attend(sess *session) {
	defer sess.leave()
	if !keepAlive(sess.ctx, sess.conn, sess.heard, s.quietBeforePinging(), s.Keepalive) {
		s.Logger.Info("agent stopped answering", "server", sess.serverID, "via", sess.via)
		sess.conn.Close()
	}
	sess.conn.Wait()
	s.detach(sess)
	sess.wg.Wait()
}

func (s *AgentService) quietBeforePinging() time.Duration { return s.Keepalive * 3 / 2 }

func (s *AgentService) serverConfig(ctx context.Context, id deploykit.ServerID, user string, via deploykit.Carrier, kp keyPair) *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-deploykit",
		MaxAuthTries:  3,
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() != user {
				return nil, errors.New("SSH user is not the server the preamble named")
			}
			srv, err := s.agents.FindAgentServer(ctx, id)
			if err != nil {
				return nil, errUnknownServer
			}
			switch {
			case srv.AgentKey != "" && keyIs(srv.AgentKey, key):
				return &ssh.Permissions{Extensions: map[string]string{"key": authorizedKey(key)}}, nil
			case srv.AgentKey != "":
				return nil, errors.New("agent key does not match the enrolled key")
			case srv.JoinNonce != nil:
				return &ssh.Permissions{Extensions: map[string]string{"enroll": "1"}}, nil
			}
			return nil, errors.New("server has no agent key and no join pending")
		},
		VerifiedPublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey, perms *ssh.Permissions, _ string) (*ssh.Permissions, error) {
			if perms.Extensions["enroll"] == "" {
				return perms, nil
			}
			return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
				PasswordCallback: func(_ ssh.ConnMetadata, token []byte) (*ssh.Permissions, error) {
					if err := s.enroll(ctx, id, string(token), key); err != nil {
						return nil, err
					}
					s.Logger.Info("agent enrolled", "server", id, "via", via, "key", ssh.FingerprintSHA256(key))
					return &ssh.Permissions{Extensions: map[string]string{"key": authorizedKey(key)}}, nil
				},
			}}
		},
		AuthLogCallback: func(meta ssh.ConnMetadata, method string, err error) {
			if err != nil && method != "none" && !errors.As(err, new(*ssh.PartialSuccessError)) {
				s.Logger.Warn("agent refused", "server", id, "via", via, "method", method, "err", err)
			}
		},
	}
	cfg.AddHostKey(kp.session)
	return cfg
}

func (s *AgentService) attach(ctx context.Context, sess *session, in info, pinned []string) error {
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	srv, err := s.agents.FindAgentServer(ctx, sess.serverID)
	if err != nil {
		return err
	}
	if srv.AgentKey == "" || srv.AgentKey != sess.agentKey {
		return errors.New("the agent's key is no longer the server's")
	}
	s.mu.Lock()
	old := s.sessions[sess.serverID]
	s.sessions[sess.serverID] = sess
	s.signalLocked(sess.serverID)
	s.mu.Unlock()
	if old != nil {
		s.Logger.Info("session replaced", "server", sess.serverID, "old", old.via, "new", sess.via)
		old.conn.Close()
	}
	carriers := withCarrier(reportedCarriers(in.Carriers), deploykit.CarrierStatus{Carrier: sess.via, Available: true})
	upd := deploykit.ServerUpdate{
		AgentPins:    &pinned,
		AgentVersion: &sess.version,
		ConnectedAt:  &sess.since,
		Via:          &sess.via,
		Carriers:     &carriers,
	}
	if err := s.recordSession(ctx, sess, srv.Status, upd); err != nil {
		s.Logger.Error("record a session", "server", sess.serverID, "err", err)
	}
	return nil
}

func (s *AgentService) recordSession(ctx context.Context, sess *session, status deploykit.ServerStatus, upd deploykit.ServerUpdate) error {
	readyFrom := func(status deploykit.ServerStatus) bool {
		return status == deploykit.ServerRunning || status == deploykit.ServerStarting
	}
	ready := deploykit.ServerReady
	if readyFrom(status) {
		withReady := upd
		withReady.IfStatus, withReady.Status = &status, &ready
		_, err := s.servers.UpdateServer(ctx, sess.orgID, sess.serverID, withReady)
		if deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			return err
		}
	}
	srv, err := s.servers.UpdateServer(ctx, sess.orgID, sess.serverID, upd)
	if err != nil || !readyFrom(srv.Status) {
		return err
	}
	_, err = s.servers.UpdateServer(ctx, sess.orgID, sess.serverID, deploykit.ServerUpdate{IfStatus: &srv.Status, Status: &ready})
	if deploykit.ErrorCode(err) == deploykit.ECONFLICT {
		return nil
	}
	return err
}

func (s *AgentService) detach(sess *session) {
	defer s.startDialing(sess.serverID)
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	s.mu.Lock()
	current := s.sessions[sess.serverID] == sess
	if current {
		delete(s.sessions, sess.serverID)
		s.downSince[sess.serverID] = s.Now()
	}
	s.signalLocked(sess.serverID)
	s.mu.Unlock()
	if current {
		s.Logger.Info("server disconnected", "server", sess.serverID, "via", sess.via, "after", s.Now().Sub(sess.since).Round(time.Millisecond))
		s.recordDisconnected(sess.orgID, sess.serverID)
	}
}

func (s *AgentService) recordDisconnected(orgID deploykit.OrganizationID, id deploykit.ServerID) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 5*time.Second)
	defer cancel()
	var zero time.Time
	if _, err := s.servers.UpdateServer(ctx, orgID, id, deploykit.ServerUpdate{ConnectedAt: &zero}); err != nil && deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
		s.Logger.Error("record a session's end", "server", id, "err", err)
	}
}

func (s *AgentService) settlePins(ctx context.Context, sess *session, srv *deploykit.Server) (info, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.HandshakeTimeout)
	defer cancel()
	var in info
	if err := sess.call(ctx, opInfo, nil, nil, nil, nil, &in); err != nil {
		return in, nil, fmt.Errorf("info: %w", err)
	}
	want := s.pins(srv)
	ids := make([]string, len(want))
	for i, p := range want {
		ids[i] = p.ID
	}
	rootKeysSettled := len(in.RootKeyIDs) == 0 || slices.Equal(in.RootKeyIDs, ids)
	if slices.Equal(in.PinKeyIDs, ids) && slices.Equal(in.AuthorizedKeyIDs, ids) && rootKeysSettled {
		return in, ids, nil
	}
	if err := sess.call(ctx, opPins, pinsArgs{Keys: want}, nil, nil, nil, nil); err != nil {
		s.Logger.Error("push pins", "server", sess.serverID, "err", err)
		return in, in.PinKeyIDs, nil
	}
	s.Logger.Info("agent pins replaced", "server", sess.serverID, "from", in.PinKeyIDs, "to", ids)
	return in, ids, nil
}

func (s *AgentService) enroll(ctx context.Context, id deploykit.ServerID, token string, key ssh.PublicKey) error {
	srv, err := s.agents.FindAgentServer(ctx, id)
	if err != nil {
		return errUnknownServer
	}
	if srv.JoinNonce == nil {
		return errors.New("no join pending")
	}
	ok := false
	for _, kp := range s.keys {
		ok = ok || hmac.Equal([]byte(token), []byte(joinToken(kp, id, srv.JoinNonce)))
	}
	if !ok {
		return errors.New("join token does not match")
	}
	if !s.Now().Before(srv.JoinExpiresAt) {
		return errors.New("join token expired")
	}
	_, err = s.agents.EnrollAgent(ctx, srv.OrganizationID, id, srv.JoinNonce, authorizedKey(key), s.Now())
	return err
}

func joinToken(kp keyPair, id deploykit.ServerID, nonce []byte) string {
	m := hmac.New(sha256.New, kp.join)
	m.Write([]byte(id.String()))
	m.Write([]byte{0})
	m.Write(nonce)
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *AgentService) answer(sess *session, chans <-chan ssh.NewChannel, reqs <-chan *ssh.Request) {
	events := false
	var eventReqs <-chan *ssh.Request
	for chans != nil || reqs != nil || eventReqs != nil {
		select {
		case nc, ok := <-chans:
			if !ok {
				chans = nil
				continue
			}
			if nc.ChannelType() != chanEvents || events {
				nc.Reject(ssh.Prohibited, "agents open one events channel")
				continue
			}
			ch, r, err := nc.Accept()
			if err != nil {
				continue
			}
			events, eventReqs = true, r
			sess.wg.Go(func() { s.readEvents(sess, ch) })
		case r, ok := <-reqs:
			if !ok {
				reqs = nil
				continue
			}
			r.Reply(r.Type == reqKeepalive, nil)
		case r, ok := <-eventReqs:
			if !ok {
				eventReqs = nil
				continue
			}
			r.Reply(false, nil)
		}
	}
}

func (s *AgentService) readEvents(sess *session, ch ssh.Channel) {
	defer ch.Close()
	reports := &carrierReports{interval: s.carrierWriteInterval, write: func(cs []deploykit.CarrierStatus) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 5*time.Second)
		defer cancel()
		if _, err := s.servers.UpdateServer(ctx, sess.orgID, sess.serverID, deploykit.ServerUpdate{Carriers: &cs}); err != nil {
			s.Logger.Error("record carriers", "server", sess.serverID, "err", err)
		}
	}}
	defer reports.flush()
	sc := bufio.NewScanner(ch)
	sc.Buffer(make([]byte, usualLine), bufio.MaxScanTokenSize)
	for sc.Scan() {
		var ev event
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Carriers != nil {
			reports.add(withCarrier(reportedCarriers(ev.Carriers), deploykit.CarrierStatus{Carrier: sess.via, Available: true}))
		}
	}
}

type carrierReports struct {
	interval time.Duration
	write    func([]deploykit.CarrierStatus)

	mu              sync.Mutex
	stored, pending []deploykit.CarrierStatus
	written         time.Time
	due             *time.Timer
}

func (r *carrierReports) add(cs []deploykit.CarrierStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending = cs
	if wait := r.interval - time.Since(r.written); wait > 0 {
		if r.due == nil && !sameCarriers(cs, r.stored) {
			r.due = time.AfterFunc(wait, r.flush)
		}
		return
	}
	r.flushLocked()
}

func (r *carrierReports) flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushLocked()
}

func (r *carrierReports) flushLocked() {
	if r.due != nil {
		r.due.Stop()
		r.due = nil
	}
	cs := r.pending
	r.pending = nil
	if cs == nil || sameCarriers(cs, r.stored) {
		return
	}
	r.write(cs)
	r.stored, r.written = cs, time.Now()
}

func (s *AgentService) checkSSHHostKey(ctx context.Context, sess *session, reported []string) {
	var ed string
	for _, k := range reported {
		if pk, err := parseKey(k); err == nil && pk.Type() == ssh.KeyAlgoED25519 {
			ed = authorizedKey(pk)
		}
	}
	if ed == "" {
		return
	}
	srv, err := s.servers.FindServerByID(ctx, sess.orgID, sess.serverID)
	if err != nil {
		return
	}
	if srv.SSHHostKey != ed {
		if srv.SSHHostKey != "" {
			s.Logger.Warn("sshd host key changed; pinning the one the agent reports", "server", sess.serverID)
		}
		if _, err := s.servers.UpdateServer(ctx, sess.orgID, sess.serverID, deploykit.ServerUpdate{SSHHostKey: &ed}); err != nil {
			s.Logger.Error("record the sshd host key", "server", sess.serverID, "err", err)
		}
	}
	if sess.via == deploykit.CarrierSSH && sess.sshHostKey != ed {
		s.Logger.Warn("the session came through an sshd whose host key is not the server's; closing it", "server", sess.serverID)
		sess.conn.Close()
	}
}

type receive func(io.Reader) error

func into(w io.Writer) receive {
	if w == nil {
		w = io.Discard
	}
	return func(r io.Reader) error {
		_, err := io.Copy(w, r)
		return err
	}
}

func (sess *session) call(ctx context.Context, op string, args any, in io.Reader, out, errOut receive, value any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	req, err := json.Marshal(request{Protocol: protocol, Op: op, Args: raw})
	if err != nil {
		return err
	}
	ch, reqs, err := sess.conn.OpenChannel(chanOp, req)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer ch.Close()
	stop := context.AfterFunc(ctx, func() { ch.Close() })
	defer stop()
	results := make(chan result, 1)
	go func() {
		for r := range reqs {
			var res result
			if r.Type == reqResult && json.Unmarshal(r.Payload, &res) == nil {
				select {
				case results <- res:
				default:
				}
			}
		}
		close(results)
	}()
	if in != nil {
		if _, err := io.Copy(smallPackets{ch}, in); err != nil {
			ch.Close()
			if res, ok := <-results; ok && res.Error != nil {
				return res.Error
			}
			return fmt.Errorf("%s: send: %w", op, err)
		}
		ch.CloseWrite()
	}
	if out == nil {
		out = into(io.Discard)
	}
	errOutRead := make(chan struct{})
	if errOut == nil {
		close(errOutRead)
	} else {
		go func() {
			defer close(errOutRead)
			errOut(ch.Stderr())
		}()
	}
	if err := out(ch); err != nil {
		return fmt.Errorf("%s: receive: %w", op, err)
	}
	<-errOutRead
	res, ok := <-results
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case !ok:
		return fmt.Errorf("%s: the channel closed without a result", op)
	case res.Error != nil:
		return res.Error
	case value != nil && len(res.Value) > 0:
		return json.Unmarshal(res.Value, value)
	}
	return nil
}

func refusal(err error, invalid *deploykit.Error) error {
	var e *opError
	if !errors.As(err, &e) {
		return err
	}
	switch {
	case e.Code == codeUnknownOp, e.Code == codeSpecNotUnderstood:
		return fmt.Errorf("%w %w", errAgentTooOld, e)
	case e.Code == codeMidTask:
		return fmt.Errorf("%w %w", errMidTask, e)
	case e.Code == codeInstallingPackages:
		return fmt.Errorf("%w %w", errInstallingPackages, e)
	case e.Code == codeLogsUnreadable:
		return fmt.Errorf("%w %w", errLogsUnreadable, e)
	case e.Code == deploykit.EINVALID && invalid != nil:
		return fmt.Errorf("%w %w", invalid, e)
	case e.Code == deploykit.ENOTFOUND:
		return fmt.Errorf("%w %w", errNoJob, e)
	case e.Code == deploykit.ECONFLICT:
		return fmt.Errorf("%w %w", errAgentBusy, e)
	}
	return e
}

var (
	errAgentTooOld    = deploykit.Errorf(deploykit.ECONFLICT, "The server's agent is too old to do this. Upgrade it first.")
	errLogsUnreadable = deploykit.Errorf(deploykit.ECONFLICT, "The server can't read the app's logs now. Check that Docker is running on it.")
	errAgentBusy      = deploykit.Errorf(deploykit.ECONFLICT, "The server's agent is busy with another upgrade. Try again once it has finished.")
	errNoJob          = deploykit.Errorf(deploykit.ENOTFOUND, "The server's agent has no record of the job.")
)
