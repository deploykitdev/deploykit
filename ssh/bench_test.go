package ssh

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func BenchmarkReadLogs(b *testing.B) {
	d := newDeploykit(b, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(b, nil)
	a := newAgent(b, join, nil)
	const lines = 10_000
	at := time.Now().UTC()
	for i := range lines {
		a.apps.lines = append(a.apps.lines, &deploykit.LogLine{Time: at.Add(time.Duration(i) * time.Microsecond), Container: "web", Text: fmt.Sprintf("GET /orders/%d 200 %s", i, strings.Repeat("x", 80))})
	}
	a.run(b)
	waitFor(b, "a session", func() bool { return d.status(org, srv.ID).Connected })
	apps := d.Apps(org, srv.ID)
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		if err := apps.ReadLogs(b.Context(), newAppID(), deploykit.LogFilter{}, func(*deploykit.LogLine) error { n++; return nil }); err != nil || n != lines {
			b.Fatalf("%d lines, %v", n, err)
		}
	}
	b.ReportMetric(float64(b.N)*lines/b.Elapsed().Seconds(), "lines/s")
}

func BenchmarkIdleSession(b *testing.B) {
	d := newDeploykit(b, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.MetricInterval = time.Hour
	const servers = 100
	minutes := minutesFrom(time.Now().UTC().Truncate(time.Minute).Add(-6*time.Hour), 359)
	agents := make([]*testAgent, servers)
	for i := range agents {
		_, join := d.newServer(b, nil)
		agents[i] = newAgent(b, join, nil)
		agents[i].metrics.record(minutes...)
	}
	for range 3 {
		runtime.GC()
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	goroutines := runtime.NumGoroutine()
	for _, a := range agents {
		a.run(b)
	}
	waitFor(b, "every session, and its metrics", func() bool {
		d.st.mu.Lock()
		defer d.st.mu.Unlock()
		done := 0
		for _, m := range d.st.minutes {
			if len(m) == len(minutes) {
				done++
			}
		}
		return done == servers
	})
	for range 5 {
		time.Sleep(100 * time.Millisecond)
		runtime.GC()
	}
	runtime.ReadMemStats(&after)
	stored := float64(len(minutes)) * 128
	for b.Loop() {
	}
	b.ReportMetric(float64(after.HeapInuse-before.HeapInuse)/servers-stored, "heap-B/session")
	b.ReportMetric(float64(after.StackInuse-before.StackInuse)/servers, "stack-B/session")
	b.ReportMetric(float64(runtime.NumGoroutine()-goroutines)/servers, "goroutines/session")
}

func newAppID() deploykit.AppID {
	return deploykit.NewID[deploykit.App](&deploykit.IDGenerator{}, time.Now())
}
