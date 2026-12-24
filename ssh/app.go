package ssh

import (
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

const codeSpecNotUnderstood = "spec_not_understood"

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
	b, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	return r.call(ctx, opAppsApply, nil, bytes.NewReader(b), nil)
}

func (r *serverApps) WatchApps(ctx context.Context, report func([]*deploykit.AppState) error) error {
	return r.call(ctx, opAppsWatch, nil, nil, &jsonLines[deploykit.AppState]{each: func(state *deploykit.AppState) error {
		return report([]*deploykit.AppState{state})
	}})
}

func (r *serverApps) ReadLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	return r.logs(ctx, id, filter, false, each)
}

func (r *serverApps) FollowLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	return r.logs(ctx, id, filter, true, each)
}

func (r *serverApps) logs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, follow bool, each func(*deploykit.LogLine) error) error {
	args := logsArgs{AppID: id, Container: filter.Container, After: filter.After, Tail: filter.Tail, Follow: follow}
	return r.call(ctx, opAppsLogs, args, nil, &jsonLines[deploykit.LogLine]{each: each})
}

func (r *serverApps) call(ctx context.Context, op string, args any, in io.Reader, out io.Writer) error {
	sess, err := r.agents.session(ctx, r.orgID, r.serverID)
	if err != nil {
		return err
	}
	return refusal(sess.call(ctx, op, args, in, out, nil, nil), nil)
}

func (a *Agent) applySpec(ctx context.Context, body io.Reader) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var spec deploykit.ServerSpec
	if err := json.Unmarshal(b, &spec); err != nil {
		return &opError{Code: codeSpecNotUnderstood, Message: err.Error()}
	}
	if err := spec.Validate(); err != nil {
		return &opError{Code: codeSpecNotUnderstood, Message: err.Error()}
	}
	return a.apps.Apply(ctx, &spec)
}

func (a *Agent) sendAppStates(ctx context.Context, ch ssh.Channel) error {
	enc := json.NewEncoder(ch)
	return a.apps.WatchApps(ctx, func(states []*deploykit.AppState) error {
		for _, state := range states {
			if err := enc.Encode(state); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *Agent) sendLogs(ctx context.Context, args logsArgs, ch ssh.Channel) error {
	enc := json.NewEncoder(ch)
	read := a.apps.ReadLogs
	if args.Follow {
		read = a.apps.FollowLogs
	}
	filter := deploykit.LogFilter{Container: args.Container, After: args.After, Tail: args.Tail}
	return read(ctx, args.AppID, filter, func(line *deploykit.LogLine) error { return enc.Encode(line) })
}

const maxJSONLine = 1 << 20

var errLineTooLong = errors.New("the agent sent a line that is too long")

type jsonLines[T any] struct {
	each    func(*T) error
	partial []byte
}

func (l *jsonLines[T]) Write(p []byte) (int, error) {
	written := len(p)
	for {
		line, rest, ended := bytes.Cut(p, []byte("\n"))
		if len(l.partial)+len(line) > maxJSONLine {
			return 0, errLineTooLong
		}
		l.partial = append(l.partial, line...)
		if !ended {
			return written, nil
		}
		var v T
		if err := json.Unmarshal(l.partial, &v); err != nil {
			return 0, fmt.Errorf("read a line from the agent: %w", err)
		}
		if err := l.each(&v); err != nil {
			return 0, err
		}
		l.partial, p = l.partial[:0], rest
	}
}
