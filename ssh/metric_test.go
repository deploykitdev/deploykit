package ssh

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"golang.org/x/crypto/ssh"
)

func minutesFrom(start time.Time, n int) []time.Time {
	minutes := make([]time.Time, n)
	for i := range minutes {
		minutes[i] = start.Add(time.Duration(i) * time.Minute)
	}
	return minutes
}

func newMetricDeploykit(t *testing.T) (*testDeploykit, *deploykit.Server, *testAgent) {
	t.Helper()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.MetricInterval = 20 * time.Millisecond
	srv, join := d.newServer(t, nil)
	return d, srv, newAgent(t, join, nil)
}

func TestAgentService_CollectsMetrics(t *testing.T) {
	t.Parallel()
	d, srv, a := newMetricDeploykit(t)
	now := time.Now().UTC().Truncate(time.Minute)
	stored := func(want ...time.Time) func() bool {
		return func() bool { return slices.EqualFunc(d.st.minuteTimes(srv.ID), want, time.Time.Equal) }
	}

	outage := minutesFrom(now.Add(-24*time.Hour), 6*metricPage+7)
	a.metrics.record(outage...)
	stop := a.run(t)
	waitFor(t, "a long outage's minutes, over several pages", stored(outage...))
	d.st.mu.Lock()
	first := d.st.minutes[srv.ID][0]
	d.st.mu.Unlock()
	if want := fullMetrics(outage[0]); !reflect.DeepEqual(first, want) {
		t.Errorf("stored %+v, want %+v", first, want)
	}

	next := now.Add(-2 * time.Minute)
	a.metrics.record(next)
	waitFor(t, "the next minute, on the same session", stored(append(outage, next)...))

	stop()
	waitFor(t, "the session's end", func() bool { return !d.status(org, srv.ID).Connected })
	missed := now.Add(-time.Minute)
	a.metrics.record(missed)
	b := agentOn(t, a.paths, &fakeMachine{}, newFakeJobs(), &fakeUpdater{})
	b.metrics.record(append(slices.Clone(outage), next, missed)...)
	b.run(t)
	waitFor(t, "the minute missed while disconnected, once", stored(append(outage, next, missed)...))
}

func TestAgentService_CollectsALongOutagesMetricsAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		a.HTTPClient = d.httpClient
		outage := minutesFrom(time.Now().UTC().Truncate(time.Minute).Add(-24*time.Hour), 2*metricPage+1)
		a.metrics.record(outage...)
		a.run(t)
		synctest.Wait()
		if n := len(d.st.minuteTimes(srv.ID)); n != len(outage) {
			t.Errorf("%d minutes were stored before the next collection, want all %d", n, len(outage))
		}
	})
}

func TestAgentService_CollectsNoMinuteOutOfRange(t *testing.T) {
	t.Parallel()
	d, srv, a := newMetricDeploykit(t)
	now := time.Now().UTC().Truncate(time.Minute)
	good := now.Add(-time.Minute)
	a.metrics.record(now.Add(-8*24*time.Hour), good, now.Add(2*time.Hour))
	a.run(t)
	waitFor(t, "several collections", func() bool { return a.metrics.readCount() > 5 })
	if got := d.st.minuteTimes(srv.ID); len(got) != 1 || !got[0].Equal(good) {
		t.Fatalf("stored %v, want %s alone: not the one older than a week, nor the future one", got, good)
	}
}

func TestAgentService_RefusesMinutesOutOfTurn(t *testing.T) {
	t.Parallel()
	d, srv, a := newMetricDeploykit(t)
	now := time.Now().UTC().Truncate(time.Minute)
	a.metrics.record(now.Add(-2*time.Minute), now.Add(-2*time.Minute))
	a.run(t)
	waitFor(t, "several collections", func() bool { return a.metrics.readCount() > 5 })
	if got := d.st.minuteTimes(srv.ID); len(got) != 0 {
		t.Fatalf("stored %v from an agent that repeats a minute, want none", got)
	}
}

type slowMetrics struct {
	*store

	storing, most atomic.Int32
}

func (m *slowMetrics) CreateMetricMinutes(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, minutes []*deploykit.ServerMetrics) error {
	if now := m.storing.Add(1); now > m.most.Load() {
		m.most.Store(now)
	}
	defer m.storing.Add(-1)
	time.Sleep(5 * time.Millisecond)
	return m.store.CreateMetricMinutes(ctx, orgID, id, minutes)
}

func TestAgentService_StoresOneServersMetricsAtATime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		metrics := &slowMetrics{store: d.st}
		d.metrics = metrics
		outage := minutesFrom(time.Now().UTC().Truncate(time.Minute).Add(-time.Hour), 2)
		servers := make([]*deploykit.Server, 5)
		for i := range servers {
			srv, join := d.newServer(t, nil)
			servers[i] = srv
			a := newAgent(t, join, nil)
			a.HTTPClient = d.httpClient
			a.metrics.record(outage...)
			a.run(t)
		}
		for _, srv := range servers {
			waitFor(t, "every server's minutes", func() bool { return len(d.st.minuteTimes(srv.ID)) == len(outage) })
		}
		if n := metrics.most.Load(); n != 1 {
			t.Errorf("%d servers' minutes were stored at once, keeping other writes waiting", n)
		}
	})
}

func TestAgentService_LiveMetrics(t *testing.T) {
	t.Parallel()
	d, srv, a := newMetricDeploykit(t)
	ctx := context.Background()
	if _, err := d.LiveMetrics(ctx, org, srv.ID, time.Time{}); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Fatalf("disconnected: %v, want ECONFLICT", err)
	}
	for i := range deploykit.LiveMetricSamples {
		a.metrics.live = append(a.metrics.live, fullMetrics(time.Now().UTC().Round(0).Add(time.Duration(i)*2*time.Second)))
	}
	a.run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })

	live, err := d.LiveMetrics(ctx, org, srv.ID, time.Time{})
	if err != nil || !reflect.DeepEqual(live.Samples, a.metrics.live) {
		t.Fatalf("live: %d samples, %v; want the agent's %d as they were", len(live.Samples), err, len(a.metrics.live))
	}
	last := a.metrics.live[len(a.metrics.live)-2:]
	if next, err := d.LiveMetrics(ctx, org, srv.ID, last[0].Time); err != nil || !reflect.DeepEqual(next.Samples, last[1:]) {
		t.Errorf("after the one before last: %v, %v; want the last", next, err)
	}
	for _, orgID := range []deploykit.OrganizationID{other, {}} {
		if _, err := d.LiveMetrics(ctx, orgID, srv.ID, time.Time{}); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Errorf("org %q: %v, want ENOTFOUND", orgID, err)
		}
	}
}

func TestAgentService_LiveMetrics_SaysHowFarTheServersClockIsAhead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		st := newStore()
		s := newTestService(t, st, deploykit.Keyring{Current: deploykit.NewKey()})
		s.Now = func() time.Time { return time.Now().Add(-5 * time.Minute) }
		d := serveInMemory(t, s, st)
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		a.HTTPClient = d.httpClient
		a.run(t)
		synctest.Wait()
		live, err := d.LiveMetrics(context.Background(), org, srv.ID, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if live.ClockOffset != 5*time.Minute {
			t.Errorf("ClockOffset=%s, want 5m0s", live.ClockOffset)
		}
	})
}

func sessionAnsweringMinutes(t *testing.T, d *testDeploykit, minutes []time.Time) *session {
	t.Helper()
	srv, _ := d.newServer(t, nil)
	deploykitEnd, agentEnd := sshPair(t, unwrapped)
	t.Cleanup(func() { agentEnd.Close() })
	page := make([]*deploykit.ServerMetrics, len(minutes))
	for i, at := range minutes {
		page[i] = fullMetrics(at)
	}
	go func() {
		for nc := range agentEnd.chans {
			ch, reqs, err := nc.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(reqs)
			value, _ := json.Marshal(metricMinutesResult{Minutes: wireMetricsOf(page)})
			res, _ := json.Marshal(result{Value: value})
			ch.SendRequest(reqResult, false, res)
			ch.Close()
		}
	}()
	return &session{serverID: srv.ID, orgID: org, conn: &ssh.ServerConn{Conn: deploykitEnd}}
}

func TestAgentService_CollectsMetricsFromAnAgentThatCannotStream(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	minutes := minutesFrom(time.Now().UTC().Truncate(time.Minute).Add(-2*time.Minute), 2)
	sess := sessionAnsweringMinutes(t, d, minutes)
	if err := d.collectMetricMinutes(t.Context(), sess); err != nil {
		t.Fatal(err)
	}
	if got := d.st.minuteTimes(sess.serverID); len(got) != len(minutes) {
		t.Errorf("stored %v, want the %d minutes in the result", got, len(minutes))
	}
}

func TestAgentService_RefusesAPageOfTooManyMinutes(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	start := time.Now().UTC().Truncate(time.Minute).Add(-24 * time.Hour)
	sess := sessionAnsweringMinutes(t, d, minutesFrom(start, maxMetricMinutes+1))
	err := d.collectMetricMinutes(t.Context(), sess)
	if stored := len(d.st.minuteTimes(sess.serverID)); err == nil || stored != 0 {
		t.Errorf("err=%v with %d minutes stored, want an answer of %d refused", err, stored, maxMetricMinutes+1)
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
	page := make([]*deploykit.ServerMetrics, metricPage)
	for i := range page {
		page[i] = fullMetrics(time.Now())
	}
	sizes := &writeSizes{Writer: io.Discard}
	if err := streamMetrics(sizes, wireMetricsOf(page)); err != nil {
		t.Fatal(err)
	}
	if sizes.largest > packetSize {
		t.Errorf("a page of metrics was written in pieces of up to %d bytes", sizes.largest)
	}
}
