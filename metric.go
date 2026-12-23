package deploykit

import (
	"context"
	"math"
	"time"
)

const (
	MetricSampleInterval = 2 * time.Second
	LiveMetricSamples    = 60

	MetricMinutesKept = 7 * 24 * time.Hour
	MetricHoursKept   = 365 * 24 * time.Hour

	maxMetricRangeInMinutes = 25 * time.Hour
)

type ServerMetrics struct {
	Time    time.Time `json:"time"`
	Samples int       `json:"samples"`

	Cores   int     `json:"cores"`
	CPU     float64 `json:"cpu"`
	CPUPeak float64 `json:"cpuPeak"`

	MemoryUsed  int64 `json:"memoryUsed"`
	MemoryPeak  int64 `json:"memoryPeak"`
	MemoryTotal int64 `json:"memoryTotal"`

	DiskUsed  int64 `json:"diskUsed"`
	DiskTotal int64 `json:"diskTotal"`

	NetworkInPerSecond      int64 `json:"networkInPerSecond"`
	NetworkInPerSecondPeak  int64 `json:"networkInPerSecondPeak"`
	NetworkOutPerSecond     int64 `json:"networkOutPerSecond"`
	NetworkOutPerSecondPeak int64 `json:"networkOutPerSecondPeak"`
}

type LiveMetrics struct {
	Samples     []*ServerMetrics
	ClockOffset time.Duration
}

type MetricService interface {
	FindLastMetricMinute(ctx context.Context, orgID OrganizationID, id ServerID) (time.Time, error)

	FindMetrics(ctx context.Context, orgID OrganizationID, id ServerID, filter MetricFilter) ([]*ServerMetrics, error)

	CreateMetricMinutes(ctx context.Context, orgID OrganizationID, id ServerID, minutes []*ServerMetrics) error
}

type MetricFilter struct {
	From time.Time
	To   time.Time
	Step time.Duration
}

type MetricRecorder interface {
	LiveMetrics(after time.Time) []*ServerMetrics

	FinishedMetricMinutes(after, until time.Time, limit int) []*ServerMetrics
}

func OldestMetricMinute(now time.Time) time.Time {
	return now.Add(-MetricMinutesKept).Truncate(time.Hour)
}

func OldestMetricHour(now time.Time) time.Time {
	return now.Add(-MetricHoursKept).Truncate(time.Hour)
}

func MetricStep(from, to, now time.Time) time.Duration {
	if to.Sub(from) > maxMetricRangeInMinutes || from.Before(OldestMetricMinute(now)) {
		return time.Hour
	}
	return time.Minute
}

func FoldMetrics(parts []*ServerMetrics, step time.Duration) []*ServerMetrics {
	var folded []*ServerMetrics
	for start := 0; start < len(parts); {
		at := parts[start].Time.Truncate(step)
		end := start + 1
		for end < len(parts) && parts[end].Time.Truncate(step).Equal(at) {
			end++
		}
		folded = append(folded, foldMetrics(at, parts[start:end]))
		start = end
	}
	return folded
}

func foldMetrics(at time.Time, parts []*ServerMetrics) *ServerMetrics {
	last := parts[len(parts)-1]
	m := &ServerMetrics{
		Time:        at,
		Cores:       last.Cores,
		MemoryTotal: last.MemoryTotal,
		DiskUsed:    last.DiskUsed,
		DiskTotal:   last.DiskTotal,
	}
	var cpu, memory, in, out float64
	for _, p := range parts {
		weight := float64(p.Samples)
		m.Samples += p.Samples
		cpu += p.CPU * weight
		memory += float64(p.MemoryUsed) * weight
		in += float64(p.NetworkInPerSecond) * weight
		out += float64(p.NetworkOutPerSecond) * weight
		m.CPUPeak = max(m.CPUPeak, p.CPUPeak)
		m.MemoryPeak = max(m.MemoryPeak, p.MemoryPeak)
		m.NetworkInPerSecondPeak = max(m.NetworkInPerSecondPeak, p.NetworkInPerSecondPeak)
		m.NetworkOutPerSecondPeak = max(m.NetworkOutPerSecondPeak, p.NetworkOutPerSecondPeak)
	}
	n := float64(m.Samples)
	m.CPU = roundShare(cpu / n)
	m.MemoryUsed = int64(memory / n)
	m.NetworkInPerSecond = int64(in / n)
	m.NetworkOutPerSecond = int64(out / n)
	return m
}

func roundShare(share float64) float64 {
	return math.Round(share*10_000) / 10_000
}
