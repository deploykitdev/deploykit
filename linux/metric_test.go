//go:build unix

package linux_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/linux"
)

type fakeServer struct {
	t         *testing.T
	dir       string
	start     time.Time
	clockWarp time.Duration
}

func onFakeServer(t *testing.T, test func(t *testing.T, s *fakeServer)) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &fakeServer{t: t, dir: dir, start: time.Now().UTC()}
		for _, dir := range []string{"proc/net", "net/eth0/device", "net/docker0"} {
			if err := os.MkdirAll(filepath.Join(s.dir, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		s.write("proc/meminfo", "MemTotal:        8000 kB\nMemFree:          100 kB\nMemAvailable:    2000 kB\n")
		s.count(0, 0, 0, 0)
		test(t, s)
	})
}

func (s *fakeServer) write(name, content string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *fakeServer) count(busy, idle, in, out int) {
	s.t.Helper()
	s.write("proc/stat", fmt.Sprintf("cpu  %d 0 0 %d 0 0 0 0 99 0\ncpu0 0 0 0 0 0 0 0 0 0 0\ncpu1 0 0 0 0 0 0 0 0 0 0\nintr 1\n", busy, idle))
	s.write("proc/net/dev", fmt.Sprintf("Inter-|   Receive  |  Transmit\n face |bytes packets|bytes packets\n  eth0: %d 0 0 0 0 0 0 0 %d 0 0 0 0 0 0 0\ndocker0: 777777 0 0 0 0 0 0 0 777777 0 0 0 0 0 0 0\n", in, out))
}

func (s *fakeServer) path() string { return filepath.Join(s.dir, "metrics.v1") }

func (s *fakeServer) minute(n int) time.Time { return s.start.Add(time.Duration(n) * time.Minute) }

func (s *fakeServer) record() *testRecorder {
	s.t.Helper()
	r := linux.NewMetricRecorder(s.path())
	r.Proc, r.Networks, r.Disk = filepath.Join(s.dir, "proc"), filepath.Join(s.dir, "net"), s.dir
	r.Now = func() time.Time { return time.Now().Add(s.clockWarp) }
	if err := r.Open(); err != nil {
		s.t.Fatal(err)
	}
	synctest.Wait()
	return &testRecorder{MetricRecorder: r, s: s}
}

type testRecorder struct {
	*linux.MetricRecorder
	s *fakeServer
}

func (r *testRecorder) stop() {
	r.s.t.Helper()
	if err := r.Close(); err != nil {
		r.s.t.Fatal(err)
	}
}

func (r *testRecorder) run(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (r *testRecorder) wantMinutes(want ...time.Time) []*deploykit.ServerMetrics {
	r.s.t.Helper()
	got := r.FinishedMetricMinutes(time.Time{}, r.s.start.Add(24*time.Hour), 1<<20)
	times := make([]time.Time, len(got))
	for i, m := range got {
		times[i] = m.Time
	}
	if fmt.Sprint(times) != fmt.Sprint(want) {
		r.s.t.Fatalf("minutes %v, want %v", times, want)
	}
	return got
}

func TestMetricRecorder_Samples(t *testing.T) {
	onFakeServer(t, func(t *testing.T, s *fakeServer) {
		r := s.record()
		defer r.stop()
		if live := r.LiveMetrics(time.Time{}); len(live) != 0 {
			t.Fatalf("%d samples before there is a change to measure", len(live))
		}

		s.count(30, 70, 4000, 10_000)
		r.run(2 * time.Second)
		m := r.LiveMetrics(time.Time{})[0]
		if !m.Time.Equal(s.start.Add(2*time.Second)) || m.Samples != 1 || m.Cores != 2 || m.CPU != 0.3 || m.CPUPeak != 0.3 {
			t.Errorf("CPU %+v, want 0.3 of 2 cores", m)
		}
		if m.MemoryUsed != 6000<<10 || m.MemoryPeak != 6000<<10 || m.MemoryTotal != 8000<<10 {
			t.Errorf("memory %+v, want what isn't available", m)
		}
		if m.DiskTotal <= 0 || m.DiskUsed <= 0 || m.DiskUsed > m.DiskTotal {
			t.Errorf("disk %d of %d", m.DiskUsed, m.DiskTotal)
		}
		if m.NetworkInPerSecond != 2000 || m.NetworkOutPerSecond != 5000 {
			t.Errorf("network %d in, %d out; want the physical interface's 2000 and 5000", m.NetworkInPerSecond, m.NetworkOutPerSecond)
		}

		s.count(10, 20, 100, 100)
		r.run(2 * time.Second)
		if m := r.LiveMetrics(time.Time{})[1]; m.CPU != 0 || m.NetworkInPerSecond != 0 || m.NetworkOutPerSecond != 0 {
			t.Errorf("%+v, want zeros when the counters start over", m)
		}

		r.run(10 * time.Minute)
		if n := len(r.LiveMetrics(time.Time{})); n != deploykit.LiveMetricSamples {
			t.Errorf("%d live samples, want %d", n, deploykit.LiveMetricSamples)
		}
		live := r.LiveMetrics(time.Time{})
		if got := r.LiveMetrics(live[57].Time); len(got) != 2 || got[0] != live[58] {
			t.Errorf("%d samples after the 58th, want the last 2", len(got))
		}
		if got := r.LiveMetrics(live[59].Time); len(got) != 0 {
			t.Errorf("%d samples after the last, want none", len(got))
		}
		if got := r.LiveMetrics(live[59].Time.Add(time.Hour)); len(got) != len(live) {
			t.Errorf("%d samples after one it doesn't have, want them all", len(got))
		}
	})
}

func TestMetricRecorder_KeepsFinishedMinutes(t *testing.T) {
	onFakeServer(t, func(t *testing.T, s *fakeServer) {
		r := s.record()
		r.run(58 * time.Second)
		r.wantMinutes()
		r.run(2 * time.Second)
		if m := r.wantMinutes(s.minute(0))[0]; m.Samples != 29 {
			t.Errorf("%d samples, want one every 2 seconds after the first read", m.Samples)
		}
		r.run(time.Minute)
		r.wantMinutes(s.minute(0), s.minute(1))

		if got := r.FinishedMetricMinutes(s.minute(0), s.minute(60), 10); len(got) != 1 || !got[0].Time.Equal(s.minute(1)) {
			t.Errorf("after the first: %v, want the second alone", got)
		}
		if got := r.FinishedMetricMinutes(time.Time{}, s.minute(0), 10); len(got) != 1 || !got[0].Time.Equal(s.minute(0)) {
			t.Errorf("until the first: %v, want it alone", got)
		}
		if got := r.FinishedMetricMinutes(time.Time{}, s.minute(60), 1); len(got) != 1 || !got[0].Time.Equal(s.minute(0)) {
			t.Errorf("limit 1: %v, want the oldest", got)
		}
		r.stop()

		r = s.record()
		defer r.stop()
		r.wantMinutes(s.minute(0), s.minute(1))
	})
}

func TestMetricRecorder_RestartWithinAMinute(t *testing.T) {
	onFakeServer(t, func(t *testing.T, s *fakeServer) {
		r := s.record()
		r.run(20 * time.Second)
		r.stop()

		r = s.record()
		r.wantMinutes()
		r.run(40 * time.Second)
		if m := r.wantMinutes(s.minute(0))[0]; m.Samples != 29 {
			t.Errorf("%d samples, want the 10 before the restart and the 19 after", m.Samples)
		}
		r.run(10 * time.Second)
		r.stop()

		time.Sleep(10 * time.Minute)
		r = s.record()
		defer r.stop()
		if m := r.wantMinutes(s.minute(0), s.minute(1))[1]; m.Samples != 6 {
			t.Errorf("%d samples, want the 6 before it stopped", m.Samples)
		}
	})
}

func TestMetricRecorder_AMinuteRecordedTwice(t *testing.T) {
	onFakeServer(t, func(t *testing.T, s *fakeServer) {
		s.clockWarp = time.Minute
		r := s.record()
		r.run(20 * time.Second)
		r.stop()
		s.clockWarp = 0
		r = s.record()
		defer r.stop()
		r.run(100 * time.Second)
		if m := r.wantMinutes(s.minute(0), s.minute(1))[1]; m.Samples != 30 {
			t.Errorf("%d samples, want the 30 of the later recording", m.Samples)
		}
	})
}

func TestMetricRecorder_DamagedFile(t *testing.T) {
	onFakeServer(t, func(t *testing.T, s *fakeServer) {
		r := s.record()
		r.run(3 * time.Minute)
		r.stop()
		f, err := os.OpenFile(s.path(), os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteAt([]byte("torn"), s.minute(1).Unix()/60%(7*24*60)*128+40); err != nil {
			t.Fatal(err)
		}
		f.Close()

		time.Sleep(time.Hour)
		r = s.record()
		defer r.stop()
		r.wantMinutes(s.minute(0), s.minute(2), s.minute(3))
	})
}

func TestMetricRecorder_WritesOnceItCan(t *testing.T) {
	onFakeServer(t, func(t *testing.T, s *fakeServer) {
		if err := os.Mkdir(s.path(), 0o700); err != nil {
			t.Fatal(err)
		}
		r := s.record()
		r.run(time.Minute)
		r.wantMinutes()
		if err := os.Remove(s.path()); err != nil {
			t.Fatal(err)
		}
		r.run(time.Minute)
		r.stop()

		time.Sleep(time.Hour)
		r = s.record()
		defer r.stop()
		r.wantMinutes(s.minute(1), s.minute(2))
	})
}
