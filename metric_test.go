package deploykit_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

var metricNoon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func TestFoldMetrics(t *testing.T) {
	t.Parallel()

	sample := func(at time.Duration, samples int, cpu float64, used int64) *deploykit.ServerMetrics {
		return &deploykit.ServerMetrics{
			Time: metricNoon.Add(at), Samples: samples, Cores: 4,
			CPU: cpu, CPUPeak: cpu,
			MemoryUsed: used, MemoryPeak: used, MemoryTotal: 8000,
			DiskUsed: used, DiskTotal: 9000,
			NetworkInPerSecond: used, NetworkInPerSecondPeak: used,
			NetworkOutPerSecond: 2 * used, NetworkOutPerSecondPeak: 2 * used,
		}
	}
	got := deploykit.FoldMetrics([]*deploykit.ServerMetrics{
		sample(58*time.Second, 1, 0.5, 100),
		sample(time.Minute, 1, 0.8, 400),
		sample(time.Minute+2*time.Second, 3, 0.4, 200),
		sample(5*time.Minute, 1, 0, 0),
	}, time.Minute)

	want := []*deploykit.ServerMetrics{
		{
			Time: metricNoon, Samples: 1, Cores: 4, CPU: 0.5, CPUPeak: 0.5,
			MemoryUsed: 100, MemoryPeak: 100, MemoryTotal: 8000, DiskUsed: 100, DiskTotal: 9000,
			NetworkInPerSecond: 100, NetworkInPerSecondPeak: 100, NetworkOutPerSecond: 200, NetworkOutPerSecondPeak: 200,
		},
		{
			Time: metricNoon.Add(time.Minute), Samples: 4, Cores: 4, CPU: 0.5, CPUPeak: 0.8,
			MemoryUsed: 250, MemoryPeak: 400, MemoryTotal: 8000, DiskUsed: 200, DiskTotal: 9000,
			NetworkInPerSecond: 250, NetworkInPerSecondPeak: 400, NetworkOutPerSecond: 500, NetworkOutPerSecondPeak: 800,
		},
		{Time: metricNoon.Add(5 * time.Minute), Samples: 1, Cores: 4, MemoryTotal: 8000, DiskTotal: 9000},
	}
	if !reflect.DeepEqual(got, want) {
		for i := range got {
			t.Logf("got %d: %+v", i, got[i])
		}
		t.Fatalf("got %d minutes, want each weighted by its samples, with the last disk", len(got))
	}
}

func TestMetricStep(t *testing.T) {
	t.Parallel()

	day := 24 * time.Hour
	for _, tt := range []struct {
		name     string
		from, to time.Duration
		want     time.Duration
	}{
		{"LastDay", -day, 0, time.Minute},
		{"LastDayAskedASlowRequestAgo", -day - 30*time.Second, 0, time.Minute},
		{"LongerThanADay", -26 * time.Hour, 0, time.Hour},
		{"OldestDayInMinutes", -7 * day, -6 * day, time.Minute},
		{"PastTheMinutesKept", -8 * day, -7 * day, time.Hour},
	} {
		if got := deploykit.MetricStep(metricNoon.Add(tt.from), metricNoon.Add(tt.to), metricNoon); got != tt.want {
			t.Errorf("%s: step=%s, want %s", tt.name, got, tt.want)
		}
	}
}
