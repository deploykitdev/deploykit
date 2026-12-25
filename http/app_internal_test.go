package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/mock"
)

func TestAppLogs(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	type logs struct {
		Lines     []deploykit.LogLine
		Truncated bool
	}

	t.Run("InOrderOfTime", func(t *testing.T) {
		t.Parallel()
		f := newLogsFixture(
			&deploykit.LogLine{Time: at, Container: "db", Text: "first"},
			&deploykit.LogLine{Time: at.Add(2 * time.Second), Container: "db", Text: "third"},
			&deploykit.LogLine{Time: at.Add(time.Second), Container: "web", Text: "second"},
		)
		var got logs
		f.mustGet(t, "?container=web&tail=50&after=2026-12-25T08:59:59.5Z", &got)
		var texts []string
		for _, line := range got.Lines {
			texts = append(texts, line.Text)
		}
		if strings.Join(texts, " ") != "first second third" || got.Truncated {
			t.Errorf("got %+v, want the lines by time", got)
		}
		want := deploykit.LogFilter{Container: "web", Tail: 50, After: at.Add(-500 * time.Millisecond)}
		if f.filter != want || f.appID != f.app.ID || f.serverID != f.app.ServerID || f.orgID != f.app.OrganizationID {
			t.Errorf("asked %+v of app %s, want %+v of the app's own server", f.filter, f.appID, want)
		}
	})

	t.Run("NoneIsAnEmptyList", func(t *testing.T) {
		t.Parallel()
		f := newLogsFixture()
		if body := f.get("").Body.String(); body != "{\"lines\":[]}\n" {
			t.Errorf("body=%q", body)
		}
		if f.filter.Tail != defaultLogTail {
			t.Errorf("Tail=%d, want %d when none is asked for", f.filter.Tail, defaultLogTail)
		}
	})

	t.Run("KeepsTheNewestWhenThereIsTooMuch", func(t *testing.T) {
		t.Parallel()
		var lines []*deploykit.LogLine
		for i := range 30 {
			lines = append(lines, &deploykit.LogLine{Time: at.Add(time.Duration(i) * time.Second), Container: "db", Text: strings.Repeat("x", 1<<20)})
		}
		crash := &deploykit.LogLine{Time: at.Add(time.Minute), Container: "web", Text: "panic"}
		old := &deploykit.LogLine{Time: at, Container: "web", Text: "starting"}
		f := newLogsFixture(append(lines, old, crash)...)
		var got logs
		f.mustGet(t, "", &got)
		if len(got.Lines) != 4 || !got.Truncated || got.Lines[3].Text != "panic" || !got.Lines[0].Time.Equal(at.Add(27*time.Second)) {
			t.Errorf("%d lines, truncated=%t; want the newest 3 of db's and the crash", len(got.Lines), got.Truncated)
		}
	})

	t.Run("ErrReading", func(t *testing.T) {
		t.Parallel()
		f := newLogsFixture(&deploykit.LogLine{Time: at, Text: "first"})
		f.err = errors.New("the session closed")
		if resp := f.get(""); resp.Code != http.StatusInternalServerError {
			t.Errorf("status=%d: %s", resp.Code, resp.Body)
		}
	})
}

type logsFixture struct {
	app     *deploykit.App
	handler http.Handler
	err     error

	orgID    deploykit.OrganizationID
	serverID deploykit.ServerID
	appID    deploykit.AppID
	filter   deploykit.LogFilter
}

func newLogsFixture(lines ...*deploykit.LogLine) *logsFixture {
	f := &logsFixture{app: &deploykit.App{ID: deploykit.AppID{1}, OrganizationID: deploykit.OrganizationID{2}, ServerID: deploykit.ServerID{3}}}
	apps := &mock.AppService{FindAppByIDFn: func(context.Context, deploykit.OrganizationID, deploykit.AppID) (*deploykit.App, error) {
		return f.app, nil
	}}
	runner := &mock.AppRunner{ReadLogsFn: func(_ context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
		f.appID, f.filter = id, filter
		for _, line := range lines {
			if err := each(line); err != nil {
				return fmt.Errorf("receive: %w", err)
			}
		}
		return f.err
	}}
	agents := &mock.AgentService{AppsFn: func(orgID deploykit.OrganizationID, id deploykit.ServerID) deploykit.AppRunner {
		f.orgID, f.serverID = orgID, id
		return runner
	}}
	f.handler = handleAppLogsView(slog.New(slog.DiscardHandler), apps, agents)
	return f
}

func (f *logsFixture) get(query string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/logs"+query, nil)
	r.SetPathValue("app", f.app.ID.String())
	r = r.WithContext(newContextWithMember(r.Context(), &deploykit.Member{OrganizationID: f.app.OrganizationID}))
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

func (f *logsFixture) mustGet(tb testing.TB, query string, v any) {
	tb.Helper()
	resp := f.get(query)
	if resp.Code != http.StatusOK {
		tb.Fatalf("status=%d: %s", resp.Code, resp.Body)
	}
	if err := json.Unmarshal(resp.Body.Bytes(), v); err != nil {
		tb.Fatal(err)
	}
}
