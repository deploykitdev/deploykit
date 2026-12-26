package ssh

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

const appSpecsDir = "/var/lib/deploykit-agent/apps"

const (
	codeSpecNotUnderstood = "spec_not_understood"
	codeLogsUnreadable    = "logs_unreadable"
)

type logsArgs struct {
	AppID     deploykit.AppID `json:"appId"`
	Container string          `json:"container,omitempty"`
	After     time.Time       `json:"after,omitzero"`
	Tail      int             `json:"tail,omitempty"`
	Follow    bool            `json:"follow,omitempty"`
}

func (s *AgentService) Apps(orgID deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
	return &serverApps{agents: s, orgID: orgID, serverID: id}
}

type serverApps struct {
	agents   *AgentService
	orgID    deploykit.OrganizationID
	serverID deploykit.ServerID
}

var _ deploykit.AppRunner = (*serverApps)(nil)

func (r *serverApps) Apply(ctx context.Context, spec *deploykit.ServerSpec) error {
	if err := spec.Validate(); err != nil {
		return err
	}
	err := r.apply(ctx, spec)
	for _, older := range specsForOlderAgents(spec) {
		if !errors.Is(err, errAgentTooOld) {
			break
		}
		err = r.apply(ctx, older)
	}
	return err
}

func specsForOlderAgents(spec *deploykit.ServerSpec) []*deploykit.ServerSpec {
	var older []*deploykit.ServerSpec
	if spec.Network != nil {
		older = append(older, &deploykit.ServerSpec{Baseline: spec.Baseline, Apps: spec.Apps})
	}
	if spec.Baseline != nil {
		older = append(older, &deploykit.ServerSpec{Apps: spec.Apps})
	}
	return older
}

func (r *serverApps) apply(ctx context.Context, spec *deploykit.ServerSpec) error {
	b, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	return r.call(ctx, opAppsApply, nil, bytes.NewReader(b), nil)
}

func (r *serverApps) WatchApps(ctx context.Context, report func([]*deploykit.AppState) error) error {
	return r.call(ctx, opAppsWatch, nil, nil, jsonLines(func(states *[]*deploykit.AppState) error {
		return report(*states)
	}))
}

func (r *serverApps) ReadLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	return r.logs(ctx, id, filter, false, each)
}

func (r *serverApps) FollowLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	return r.logs(ctx, id, filter, true, each)
}

func (r *serverApps) logs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, follow bool, each func(*deploykit.LogLine) error) error {
	args := logsArgs{AppID: id, Container: filter.Container, After: filter.After, Tail: filter.Tail, Follow: follow}
	return r.call(ctx, opAppsLogs, args, nil, jsonLines(each))
}

func (r *serverApps) call(ctx context.Context, op string, args any, in io.Reader, out receive) error {
	sess, err := r.agents.session(ctx, r.orgID, r.serverID)
	if err != nil {
		return err
	}
	return refusal(sess.call(ctx, op, args, in, out, nil, nil), nil)
}

func (a *Agent) applySpec(ctx context.Context, body io.Reader) error {
	var spec deploykit.ServerSpec
	err := json.NewDecoder(body).Decode(&spec)
	if err == nil {
		err = spec.Validate()
	}
	if err != nil {
		return &opError{Code: codeSpecNotUnderstood, Message: err.Error()}
	}
	var baselineErr, networkErr error
	if spec.Baseline != nil {
		baselineErr = a.baseline.ApplyBaseline(spec.Baseline)
	}
	if spec.Network != nil {
		if o := spec.Network.Observer; o != nil {
			spec.Network.Observer = o.ReachedLike(a.config().URL)
		}
		networkErr = a.network.ApplyNetwork(spec.Network)
	}
	return errors.Join(a.apps.Apply(ctx, &spec), baselineErr, networkErr)
}

func (a *Agent) sendAppStates(ctx context.Context, ch ssh.Channel) error {
	out := newBatchWriter(ch)
	defer out.Flush()
	enc := json.NewEncoder(out)
	return a.apps.WatchApps(ctx, func(states []*deploykit.AppState) error {
		return enc.Encode(states)
	})
}

func (a *Agent) sendLogs(ctx context.Context, args logsArgs, ch ssh.Channel) error {
	out := newBatchWriter(ch)
	defer out.Flush()
	enc := json.NewEncoder(out)
	read := a.apps.ReadLogs
	if args.Follow {
		read = a.apps.FollowLogs
	}
	filter := deploykit.LogFilter{Container: args.Container, After: args.After, Tail: args.Tail}
	if err := read(ctx, args.AppID, filter, func(line *deploykit.LogLine) error { return enc.Encode(line) }); err != nil {
		return &opError{Code: codeLogsUnreadable, Message: err.Error()}
	}
	return nil
}

const (
	usualLine   = 512
	maxJSONLine = 1 << 20
)

func jsonLines[T any](each func(*T) error) receive {
	return func(r io.Reader) error {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, usualLine), maxJSONLine)
		sc.Split(endedLines)
		for sc.Scan() {
			var v T
			if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
				return fmt.Errorf("read a line from the agent: %w", err)
			}
			if err := each(&v); err != nil {
				return err
			}
		}
		return sc.Err()
	}
}

func endedLines(data []byte, _ bool) (advance int, line []byte, err error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i], nil
	}
	return 0, nil, nil
}
