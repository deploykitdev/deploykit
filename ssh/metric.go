package ssh

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/deploykitdev/deploykit"
)

// x/crypto refuses a packet over 256 KiB, and an op's result is one packet.
const maxMetricMinutes = 360

const metricsPath = "/var/lib/deploykit-agent/metrics.v1"

type liveMetricsArgs struct {
	After time.Time `json:"after"`
}

type metricMinutesArgs struct {
	After time.Time `json:"after"`
	Until time.Time `json:"until"`
}

type metricMinutesResult struct {
	Minutes []wireMetrics `json:"minutes"`
}

type liveMetricsResult struct {
	Now     time.Time     `json:"now"`
	Samples []wireMetrics `json:"samples"`
}

type wireMetrics struct {
	Time           time.Time `json:"time"`
	Samples        int       `json:"samples"`
	Cores          int       `json:"cores"`
	CPU            float64   `json:"cpu"`
	CPUPeak        float64   `json:"cpuPeak"`
	MemoryUsed     int64     `json:"memoryUsed"`
	MemoryPeak     int64     `json:"memoryPeak"`
	MemoryTotal    int64     `json:"memoryTotal"`
	DiskUsed       int64     `json:"diskUsed"`
	DiskTotal      int64     `json:"diskTotal"`
	NetworkIn      int64     `json:"networkIn"`
	NetworkInPeak  int64     `json:"networkInPeak"`
	NetworkOut     int64     `json:"networkOut"`
	NetworkOutPeak int64     `json:"networkOutPeak"`
}

func wireMetricsOf(metrics []*deploykit.ServerMetrics) []wireMetrics {
	wire := make([]wireMetrics, len(metrics))
	for i, m := range metrics {
		wire[i] = wireMetrics{
			Time:           m.Time,
			Samples:        m.Samples,
			Cores:          m.Cores,
			CPU:            m.CPU,
			CPUPeak:        m.CPUPeak,
			MemoryUsed:     m.MemoryUsed,
			MemoryPeak:     m.MemoryPeak,
			MemoryTotal:    m.MemoryTotal,
			DiskUsed:       m.DiskUsed,
			DiskTotal:      m.DiskTotal,
			NetworkIn:      m.NetworkInPerSecond,
			NetworkInPeak:  m.NetworkInPerSecondPeak,
			NetworkOut:     m.NetworkOutPerSecond,
			NetworkOutPeak: m.NetworkOutPerSecondPeak,
		}
	}
	return wire
}

func reportedMetrics(wire []wireMetrics) []*deploykit.ServerMetrics {
	metrics := make([]*deploykit.ServerMetrics, len(wire))
	for i, m := range wire {
		metrics[i] = &deploykit.ServerMetrics{
			Time:                    m.Time.UTC(),
			Samples:                 m.Samples,
			Cores:                   m.Cores,
			CPU:                     m.CPU,
			CPUPeak:                 m.CPUPeak,
			MemoryUsed:              m.MemoryUsed,
			MemoryPeak:              m.MemoryPeak,
			MemoryTotal:             m.MemoryTotal,
			DiskUsed:                m.DiskUsed,
			DiskTotal:               m.DiskTotal,
			NetworkInPerSecond:      m.NetworkIn,
			NetworkInPerSecondPeak:  m.NetworkInPeak,
			NetworkOutPerSecond:     m.NetworkOut,
			NetworkOutPerSecondPeak: m.NetworkOutPeak,
		}
	}
	return metrics
}

func (s *AgentService) LiveMetrics(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, after time.Time) (*deploykit.LiveMetrics, error) {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	var live liveMetricsResult
	if err := sess.call(ctx, opMetrics, liveMetricsArgs{After: after}, nil, nil, nil, &live); err != nil {
		return nil, refusal(err, nil)
	}
	return &deploykit.LiveMetrics{
		Samples:     reportedMetrics(live.Samples),
		ClockOffset: live.Now.Sub(s.Now()),
	}, nil
}

func (s *AgentService) collectMetrics(ctx context.Context, sess *session) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sess.wg.Go(func() {
		<-sess.closed
		cancel()
	})
	for ; ctx.Err() == nil; sleep(ctx, s.MetricInterval) {
		err := s.collectMetricMinutes(ctx, sess)
		if errors.Is(err, errAgentTooOld) {
			return
		}
		if err != nil && ctx.Err() == nil {
			s.Logger.Warn("collect metrics", "server", sess.serverID, "err", err)
		}
	}
}

func (s *AgentService) collectMetricMinutes(ctx context.Context, sess *session) error {
	after, err := s.metrics.FindLastMetricMinute(ctx, sess.orgID, sess.serverID)
	if err != nil {
		return err
	}
	now := s.Now()
	if oldest := deploykit.OldestMetricMinute(now); after.Before(oldest) {
		after = oldest.Add(-time.Minute)
	}
	for {
		var page metricMinutesResult
		if err := sess.call(ctx, opMetricMinutes, metricMinutesArgs{After: after, Until: now}, nil, nil, nil, &page); err != nil {
			return refusal(err, nil)
		}
		if len(page.Minutes) == 0 {
			return nil
		}
		for _, m := range page.Minutes {
			if !m.Time.After(after) {
				return fmt.Errorf("the agent sent the minute %s, which is not after %s", m.Time, after)
			}
			after = m.Time
		}
		if err := s.metrics.CreateMetricMinutes(ctx, sess.orgID, sess.serverID, reportedMetrics(page.Minutes)); err != nil {
			return err
		}
	}
}
