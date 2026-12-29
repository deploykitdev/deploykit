package ssh

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func newID[K deploykit.IDKind]() deploykit.ID[K] {
	return deploykit.NewID[K](&deploykit.IDGenerator{}, time.Now())
}

func connectedApps(t *testing.T) (*testDeploykit, *deploykit.Server, *testAgent) {
	t.Helper()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
	return d, srv, a
}

func specOf(files ...deploykit.TemplateFile) *deploykit.ServerSpec {
	return &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{{
		AppID:        newID[deploykit.App](),
		DeploymentID: newID[deploykit.Deployment](),
		Want:         deploykit.WantRunning,
		Containers:   []deploykit.TemplateContainer{{Name: "web", Image: "shop:1"}},
		Files:        files,
	}}}
}

func TestAgentService_Apps_Apply(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	apps := d.Apps(org, srv.ID)

	t.Run("LargerThanAnSSHPacket", func(t *testing.T) {
		const largestPacket = 256 << 10
		big := bytes.Repeat([]byte{0, 0xff}, largestPacket/2)
		spec := specOf(deploykit.TemplateFile{Path: "files/big", Content: big})
		spec.Apps = append(spec.Apps, specOf(deploykit.TemplateFile{Path: "files/big", Content: big}).Apps...)
		if err := apps.Apply(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
		if got := a.apps.applied; len(got) != 1 || !reflect.DeepEqual(got[0], spec) {
			t.Errorf("the agent applied %d specs, want the one that was sent", len(got))
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		spec := specOf()
		spec.Apps[0].Want = ""
		if err := apps.Apply(t.Context(), spec); err == nil || errors.Is(err, errAgentTooOld) {
			t.Errorf("err=%v, want it refused before it is sent", err)
		}
	})

	t.Run("ErrNotSaved", func(t *testing.T) {
		a.apps.err = errors.New("no space left on device")
		defer func() { a.apps.err = nil }()
		if err := apps.Apply(t.Context(), specOf()); deploykit.ErrorCode(err) != deploykit.EINTERNAL || !strings.Contains(err.Error(), "no space left") {
			t.Errorf("err=%v, want the agent's own words for the log", err)
		}
	})

	t.Run("ErrNewerThanTheAgent", func(t *testing.T) {
		b, err := json.Marshal(specOf())
		if err != nil {
			t.Fatal(err)
		}
		before := len(a.apps.applied)
		newer := strings.Replace(string(b), `"name":"web"`, `"name":"web","gpus":1`, 1)
		err = d.current(srv.ID).call(t.Context(), opAppsApply, nil, strings.NewReader(newer), nil, nil, nil)
		if err := refusal(err, nil); !errors.Is(err, errAgentTooOld) {
			t.Errorf("err=%v, want %v", err, errAgentTooOld)
		}
		if len(a.apps.applied) != before {
			t.Error("the agent ran a spec it only half understood")
		}
	})
}

func TestAgentService_Apps_Watch(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	want := []*deploykit.AppState{
		{AppID: newID[deploykit.App](), DeploymentID: newID[deploykit.Deployment](), Phase: deploykit.AppPulling},
		{
			AppID: newID[deploykit.App](), DeploymentID: newID[deploykit.Deployment](), Phase: deploykit.AppFailed,
			Problem:    &deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "web", ExitCode: new(0), Detail: "a\nb"},
			Containers: []deploykit.ContainerState{{Name: "web", Status: deploykit.ContainerExited, ExitCode: new(3), Restarts: 2, StartedAt: time.Now().UTC().Round(0)}},
			WentBackTo: []deploykit.ContainerState{{Name: "web", Status: deploykit.ContainerHealthy, Ready: true}},
		},
	}
	a.apps.states = want
	var got []*deploykit.AppState
	errEnough := errors.New("enough")
	err := d.Apps(org, srv.ID).WatchApps(t.Context(), func(states []*deploykit.AppState) error {
		if got = append(got, states...); len(got) == len(want) {
			return errEnough
		}
		return nil
	})
	if !errors.Is(err, errEnough) || !reflect.DeepEqual(got, want) {
		t.Errorf("err=%v got=%+v", err, got)
	}

	waitFor(t, "the agent to end a watch nobody reads", func() bool { return !a.apps.isWatched() })

	a.apps.states = nil
	ctx, cancel := context.WithTimeout(t.Context(), hang)
	defer cancel()
	err = d.Apps(org, srv.ID).WatchApps(ctx, func(states []*deploykit.AppState) error {
		if len(states) != 0 {
			t.Errorf("states=%+v, want none", states)
		}
		return errEnough
	})
	if !errors.Is(err, errEnough) {
		t.Errorf("err=%v, want a report at once from a server without apps", err)
	}
	waitFor(t, "that watch to end", func() bool { return !a.apps.isWatched() })

	ended := make(chan error, 1)
	go func() {
		ended <- d.Apps(org, srv.ID).WatchApps(context.Background(), func([]*deploykit.AppState) error { return nil })
	}()
	waitFor(t, "a watch", a.apps.isWatched)
	d.Disconnect(org, srv.ID)
	if err := await(t, "the watch to end with its session", ended); err == nil {
		t.Error("a watch cut off by a lost connection ended as if all was seen")
	}
}

func TestAgentService_OnSession_LastsAsLongAsTheSession(t *testing.T) {
	t.Parallel()
	type start struct {
		org    deploykit.OrganizationID
		server deploykit.ServerID
		ctx    context.Context
	}
	started := make(chan start, 10)
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.OnSession = func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) {
		if err := d.Apps(orgID, id).Apply(ctx, specOf()); err != nil {
			t.Errorf("the session isn't usable yet: %v", err)
		}
		started <- start{orgID, id, ctx}
		<-ctx.Done()
	}
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)

	first := await(t, "the first session", started)
	if first.org != org || first.server != srv.ID {
		t.Errorf("served %s of %s, want %s of %s", first.server, first.org, srv.ID, org)
	}
	if first.ctx.Err() != nil {
		t.Error("it ended while the server was connected")
	}
	d.Disconnect(org, srv.ID)
	await(t, "the first to end", first.ctx.Done())
	second := await(t, "the session after it", started)
	d.stop()
	if second.ctx.Err() == nil {
		t.Error("it outlived deploykit")
	}
}

func TestAgentService_Apps_Logs(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	at := time.Now().UTC().Round(0)
	for i, text := range []string{"hello", "", strings.Repeat("\x01", 64<<10), "olé \"quoted\"\\"} {
		a.apps.lines = append(a.apps.lines, &deploykit.LogLine{Time: at.Add(time.Duration(i)), Container: "web", Stderr: i%2 == 1, Text: text})
	}
	apps, id := d.Apps(org, srv.ID), newID[deploykit.App]()
	filter := deploykit.LogFilter{Container: "web", After: at.Add(-1), Tail: 7}

	var got []*deploykit.LogLine
	keep := func(line *deploykit.LogLine) error { got = append(got, line); return nil }
	if err := apps.ReadLogs(t.Context(), id, filter, keep); err != nil || !reflect.DeepEqual(got, a.apps.lines) {
		t.Errorf("err=%v, %d lines, want the %d that were logged", err, len(got), len(a.apps.lines))
	}
	if !slices.Equal(a.apps.filters, []deploykit.LogFilter{filter}) {
		t.Errorf("filters=%+v, want %+v", a.apps.filters, filter)
	}

	ctx, cancel := context.WithCancel(t.Context())
	got = nil
	err := apps.FollowLogs(ctx, id, filter, func(line *deploykit.LogLine) error {
		if got = append(got, line); len(got) == len(a.apps.lines) {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(got) != len(a.apps.lines) {
		t.Errorf("followed %d lines: %v", len(got), err)
	}
}

func TestAgentService_Apps_ErrLogsUnreadable(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	a.apps.err = errors.New("find containers: connection refused")
	err := d.Apps(org, srv.ID).ReadLogs(t.Context(), newID[deploykit.App](), deploykit.LogFilter{}, nil)
	if !errors.Is(err, errLogsUnreadable) || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("err=%v, want a refusal that keeps the agent's own words", err)
	}
}

func TestAgentService_Apps_ErrOutOfReach(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	away, _ := d.newServer(t, nil)
	for name, tt := range map[string]struct {
		org    deploykit.OrganizationID
		server deploykit.ServerID
		want   string
	}{
		"OtherOrganization": {other, srv.ID, deploykit.ENOTFOUND},
		"NoOrganization":    {deploykit.OrganizationID{}, srv.ID, deploykit.ENOTFOUND},
		"NoServer":          {org, deploykit.ServerID{}, deploykit.ENOTFOUND},
		"Disconnected":      {org, away.ID, deploykit.ECONFLICT},
	} {
		apps := d.Apps(tt.org, tt.server)
		for op, err := range map[string]error{
			"Apply":      apps.Apply(t.Context(), specOf()),
			"WatchApps":  apps.WatchApps(t.Context(), nil),
			"ReadLogs":   apps.ReadLogs(t.Context(), newID[deploykit.App](), deploykit.LogFilter{}, nil),
			"FollowLogs": apps.FollowLogs(t.Context(), newID[deploykit.App](), deploykit.LogFilter{}, nil),
		} {
			if deploykit.ErrorCode(err) != tt.want {
				t.Errorf("%s/%s: %v, want %s", name, op, err, tt.want)
			}
		}
	}
	if len(a.apps.applied)+len(a.apps.filters) > 0 {
		t.Error("a server was reached from outside its organization")
	}
}

type pieces []string

func (p *pieces) Read(b []byte) (int, error) {
	if len(*p) == 0 {
		return 0, io.EOF
	}
	n := copy(b, (*p)[0])
	if (*p)[0] = (*p)[0][n:]; (*p)[0] == "" {
		*p = (*p)[1:]
	}
	return n, nil
}

func TestJSONLines(t *testing.T) {
	t.Parallel()
	read := func(r io.Reader) (texts []string, err error) {
		err = jsonLines(func(line *deploykit.LogLine) error { texts = append(texts, line.Text); return nil })(r)
		return texts, err
	}
	got, err := read(&pieces{`{"text":"a"}` + "\n" + `{"te`, `xt":"b"`, "}\n", `{"text":"cut o`})
	if err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("got=%q err=%v, want the two lines that ended", got, err)
	}
	if _, err := read(strings.NewReader("not JSON\n")); err == nil {
		t.Error("a line that isn't JSON was read")
	}
	endless := io.LimitReader(repeating('x'), 32<<20)
	if _, err := read(endless); !errors.Is(err, bufio.ErrTooLong) {
		t.Errorf("err=%v, want a server that never ends its line cut off", err)
	}
}

type repeating byte

func (r repeating) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = byte(r)
	}
	return len(b), nil
}
