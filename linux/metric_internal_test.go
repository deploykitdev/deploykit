//go:build unix

package linux

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestMetricRecorder_AFullFileNeverGrows(t *testing.T) {
	t.Parallel()
	const past = 5
	start := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "metrics.v1")
	last := start.Add(time.Duration(metricSlots+past-1) * time.Minute)
	r := NewMetricRecorder(path)
	r.Now = func() time.Time { return last.Add(time.Minute) }
	if err := r.openFileLocked(); err != nil {
		t.Fatal(err)
	}
	defer r.file.Close()
	for n := range metricSlots + past {
		slot := newMetricSlot(&deploykit.ServerMetrics{Time: start.Add(time.Duration(n) * time.Minute), Samples: 30})
		if _, err := r.file.WriteAt(slot.bytes(), slotOffset(slot.Time)); err != nil {
			t.Fatal(err)
		}
	}

	fi, err := os.Stat(path)
	if err != nil || fi.Size() != 1_290_240 {
		t.Fatalf("the file is %v, %v; want 1290240 bytes", fi, err)
	}
	got := r.FinishedMetricMinutes(time.Time{}, last, 1<<20)
	if int64(len(got)) != metricSlots || !got[0].Time.Equal(start.Add(past*time.Minute)) {
		t.Fatalf("%d minutes from %s, want the last %d", len(got), got[0].Time, metricSlots)
	}
}
