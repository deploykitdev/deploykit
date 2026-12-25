package ssh

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"time"

	"github.com/deploykitdev/deploykit"
)

// x/crypto refuses a packet over 256 KiB, and an op's result is one packet.
const maxMetricMinutes = 360

const metricPage = 120

const metricsPath = "/var/lib/deploykit-agent/metrics.v1"

type liveMetricsArgs struct {
	After time.Time `json:"after"`
}

type metricMinutesArgs struct {
	After time.Time `json:"after"`
	Until time.Time `json:"until"`

	StreamAtMost int `json:"streamAtMost,omitempty"`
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

func (m *wireMetrics) metrics() *deploykit.ServerMetrics {
	return &deploykit.ServerMetrics{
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

func streamMetrics(w io.Writer, minutes []wireMetrics) error {
	out := bufio.NewWriter(w)
	enc := json.NewEncoder(out)
	for i := range minutes {
		if err := enc.Encode(&minutes[i]); err != nil {
			return err
		}
	}
	return out.Flush()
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
	samples := make([]*deploykit.ServerMetrics, len(live.Samples))
	for i := range live.Samples {
		samples[i] = live.Samples[i].metrics()
	}
	return &deploykit.LiveMetrics{Samples: samples, ClockOffset: live.Now.Sub(s.Now())}, nil
}

func (s *AgentService) collectMetrics(sess *session) {
	ctx := sess.ctx
	phase := mrand.N(s.MetricInterval)
	for wait := phase; ctx.Err() == nil; wait = s.MetricInterval {
		err := s.collectMetricMinutes(ctx, sess)
		if errors.Is(err, errAgentTooOld) {
			return
		}
		if err != nil && ctx.Err() == nil {
			s.Logger.Warn("collect metrics", "server", sess.serverID, "err", err)
		}
		sleep(ctx, wait)
	}
}

func (s *AgentService) collectMetricMinutes(ctx context.Context, sess *session) error {
	last, err := s.metrics.FindLastMetricMinute(ctx, sess.orgID, sess.serverID)
	if err != nil {
		return err
	}
	now := s.Now()
	if oldest := deploykit.OldestMetricMinute(now); last.Before(oldest) {
		last = oldest.Add(-time.Minute)
	}
	for {
		page, err := s.readMetricPage(ctx, sess, last, now)
		if err != nil || len(page) == 0 {
			return err
		}
		if err := s.storeMetrics(ctx, sess, page); err != nil || len(page) < metricPage {
			return err
		}
		last = page[len(page)-1].Time
	}
}

func (s *AgentService) readMetricPage(ctx context.Context, sess *session, last, until time.Time) ([]*deploykit.ServerMetrics, error) {
	var page []*deploykit.ServerMetrics
	add := func(m *wireMetrics) error {
		if !m.Time.After(last) {
			return fmt.Errorf("the agent sent the minute %s, which is not after %s", m.Time, last)
		}
		if len(page) == maxMetricMinutes {
			return fmt.Errorf("the agent sent more than %d minutes", maxMetricMinutes)
		}
		last = m.Time
		page = append(page, m.metrics())
		return nil
	}
	args := metricMinutesArgs{After: last, Until: until, StreamAtMost: metricPage}
	var unstreamed metricMinutesResult
	if err := sess.call(ctx, opMetricMinutes, args, nil, jsonLines(usualLine, add), nil, &unstreamed); err != nil {
		return nil, refusal(err, nil)
	}
	for i := range unstreamed.Minutes {
		if err := add(&unstreamed.Minutes[i]); err != nil {
			return nil, err
		}
	}
	return page, nil
}

func (s *AgentService) storeMetrics(ctx context.Context, sess *session, minutes []*deploykit.ServerMetrics) error {
	select {
	case s.storingMetrics <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.storingMetrics }()
	return s.metrics.CreateMetricMinutes(ctx, sess.orgID, sess.serverID, minutes)
}
