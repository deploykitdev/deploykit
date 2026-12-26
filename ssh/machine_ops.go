package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type agentSession struct {
	a       *Agent
	conn    ssh.Conn
	heard   *heardConn
	via     deploykit.Carrier
	pinID   string
	started time.Time
}

func (s *agentSession) serve(chans <-chan ssh.NewChannel, reqs <-chan *ssh.Request) {
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wg.Go(func() { s.keepalive(ctx) })
	wg.Go(func() {
		for r := range reqs {
			if r.Type == reqAccepted {
				s.a.accepted()
				wg.Go(func() { s.events(ctx) })
			}
			r.Reply(r.Type == reqKeepalive || r.Type == reqAccepted, nil)
		}
	})
	wg.Go(func() {
		for nc := range chans {
			if nc.ChannelType() != chanOp {
				nc.Reject(ssh.UnknownChannelType, "unknown channel type")
				continue
			}
			wg.Go(func() { s.op(ctx, nc) })
		}
	})
	err := s.conn.Wait()
	s.a.removeSession(s)
	s.a.Logger.Info("session down", "via", s.via, "after", time.Since(s.started).Round(time.Millisecond), "err", err)
}

func (s *agentSession) keepalive(ctx context.Context) {
	interval := s.a.config().keepalive()
	if !keepAlive(ctx, s.conn, s.heard, interval, interval) {
		s.a.Logger.Info("deploykit stopped answering", "via", s.via)
		s.conn.Close()
	}
}

func (s *agentSession) events(ctx context.Context) {
	ch, reqs, err := s.conn.OpenChannel(chanEvents, nil)
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	enc := json.NewEncoder(ch)
	for {
		if err := enc.Encode(event{Time: time.Now().UTC(), Carriers: s.a.carriers()}); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-s.a.carriersChanged:
		}
	}
}

func (s *agentSession) op(ctx context.Context, nc ssh.NewChannel) {
	var req request
	if err := json.Unmarshal(nc.ExtraData(), &req); err != nil {
		nc.Reject(ssh.ConnectionFailed, "malformed request")
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		ssh.DiscardRequests(reqs)
		cancel()
	}()
	value, err := s.a.do(ctx, ch, req)
	var res result
	var oe *opError
	switch {
	case err == nil:
		res.Value, _ = json.Marshal(value)
	case errors.As(err, &oe):
		res.Error = oe
	default:
		res.Error = &opError{Code: deploykit.ErrorCode(err), Message: err.Error()}
	}
	b, _ := json.Marshal(res)
	ch.SendRequest(reqResult, false, b)
	if req.Op == opUpgrade && err == nil {
		ch.Close()
		s.a.upgrade.Do(func() { close(s.a.upgraded) })
	}
}

func (a *Agent) do(ctx context.Context, ch ssh.Channel, req request) (any, error) {
	switch req.Op {
	case opInfo:
		return a.info(ctx)
	case opExec:
		var args execArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		code, err := a.machine.Exec(ctx, args.Argv, smallPackets{ch}, smallPackets{ch.Stderr()})
		return execResult{ExitCode: code}, err
	case opPut:
		var args putArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		return nil, a.machine.Put(ctx, &deploykit.Upload{Path: args.Path, Mode: fs.FileMode(args.Mode).Perm(), Size: args.Size, SHA256: args.SHA256, Body: ch})
	case opJobStart:
		var args jobStartArgs
		id, err := decodeJob(req.Args, &args, &args.ID)
		if err != nil {
			return nil, err
		}
		return nil, a.jobs.StartJob(ctx, id, args.Argv)
	case opJobAttach:
		var args jobAttachArgs
		id, err := decodeJob(req.Args, &args, &args.ID)
		if err != nil {
			return nil, err
		}
		st, err := a.jobs.AttachJob(ctx, id, args.Offset, args.Follow, smallPackets{ch})
		return wireStatus(st), err
	case opJobCancel:
		var args jobArgs
		id, err := decodeJob(req.Args, &args, &args.ID)
		if err != nil {
			return nil, err
		}
		st, err := a.jobs.CancelJob(ctx, id)
		return wireStatus(st), err
	case opJobList:
		ids, err := a.jobs.FindJobs(ctx)
		if err != nil {
			return nil, err
		}
		var res jobListResult
		for _, id := range ids[:min(len(ids), maxJobsListed)] {
			res.IDs = append(res.IDs, id.String())
		}
		return res, nil
	case opJobDelete:
		var args jobArgs
		id, err := decodeJob(req.Args, &args, &args.ID)
		if err != nil {
			return nil, err
		}
		return nil, a.jobs.DeleteJob(ctx, id)
	case opUpgrade:
		var args upgradeArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		build := &deploykit.AgentBuild{Size: args.Size, SHA256: args.SHA256, Body: ch}
		if err := a.updater.Upgrade(ctx, args.Version, build, a.config().upgradeConfirm()); err != nil {
			return nil, err
		}
		a.Logger.Info("upgraded; restarting", "from", a.version, "to", args.Version)
		return nil, nil
	case opPins:
		var args pinsArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		if err := a.setPins(ctx, args.Keys); err != nil {
			return nil, err
		}
		a.Logger.Info("pins replaced", "pins", pinIDs(args.Keys))
		return nil, nil
	case opMetrics:
		var args liveMetricsArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		return liveMetricsResult{Now: time.Now().UTC(), Samples: wireMetricsOf(a.metrics.LiveMetrics(args.After))}, nil
	case opUpkeep:
		return nil, a.sendUpkeep(ctx, smallPackets{ch})
	case opUpdatesCheck:
		return nil, a.checkCanInstallUpdates(ctx)
	case opReboot:
		return nil, a.reboot(ctx)
	case opAppsApply:
		return nil, a.applySpec(ctx, ch)
	case opAppsWatch:
		return nil, a.sendAppStates(ctx, ch)
	case opBaselineWatch:
		return nil, a.sendBaseline(ctx, smallPackets{ch})
	case opNetworkWatch:
		return nil, a.sendNetwork(ctx, smallPackets{ch})
	case opAppsLogs:
		var args logsArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		return nil, a.sendLogs(ctx, args, ch)
	case opMetricMinutes:
		var args metricMinutesArgs
		if err := decode(req.Args, &args); err != nil {
			return nil, err
		}
		if args.StreamAtMost > 0 {
			limit := min(args.StreamAtMost, maxMetricMinutes)
			return nil, streamMetrics(ch, wireMetricsOf(a.metrics.FinishedMetricMinutes(args.After, args.Until, limit)))
		}
		return metricMinutesResult{Minutes: wireMetricsOf(a.metrics.FinishedMetricMinutes(args.After, args.Until, maxMetricMinutes))}, nil
	}
	return nil, &opError{Code: codeUnknownOp, Message: fmt.Sprintf("unknown op %q", req.Op)}
}

const maxJobsListed = 1000

func (a *Agent) info(ctx context.Context) (*info, error) {
	m, err := a.machine.Info(ctx)
	if err != nil {
		return nil, err
	}
	cfg := a.config()
	in := &info{
		Hostname:     m.Hostname,
		OS:           m.OS,
		Kernel:       m.Kernel,
		Arch:         m.Arch,
		AgentVersion: a.version,
		Protocol:     protocol,
		Docker:       m.Docker,
		Carriers:     a.carriers(),
		SSHHostKeys:  []string{},
		PinKeyIDs:    pinIDs(cfg.Pins),
	}
	in.AuthorizedKeyIDs = in.PinKeyIDs
	if a.paths.AuthorizedKeys != "" {
		b, _ := os.ReadFile(a.paths.AuthorizedKeys)
		in.AuthorizedKeyIDs = authorizedKeyIDs(string(b))
	}
	root, _ := os.ReadFile(a.paths.RootAuthorizedKeys)
	in.RootKeyIDs = rootKeyIDs(string(root))
	if a.paths.SSHHostKeys != "" {
		keys, _ := filepath.Glob(a.paths.SSHHostKeys)
		for _, k := range keys {
			if b, err := os.ReadFile(k); err == nil {
				in.SSHHostKeys = append(in.SSHHostKeys, strings.TrimSpace(string(b)))
			}
		}
	}
	return in, nil
}

var errMalformed = deploykit.Errorf(deploykit.EINVALID, "The agent couldn't read the request.")

func decode(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w: %w", errMalformed, err)
	}
	return nil
}

func decodeJob(raw json.RawMessage, v any, id *string) (deploykit.JobID, error) {
	if err := decode(raw, v); err != nil {
		return deploykit.JobID{}, err
	}
	return deploykit.ParseID[deploykit.Job](*id)
}

func wireStatus(st *deploykit.JobStatus) *jobStatus {
	if st == nil {
		return nil
	}
	return &jobStatus{State: string(st.State), ExitCode: st.ExitCode, Offset: st.Offset, Omitted: st.OutputOmitted, StartedAt: st.StartedAt, EndedAt: st.EndedAt}
}
