package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/deploykitdev/deploykit"
)

type store struct {
	mu      sync.Mutex
	ids     deploykit.IDGenerator
	servers map[deploykit.ServerID]*deploykit.Server
	jobs    map[deploykit.JobID]*deploykit.Job
	outputs map[deploykit.JobID][]byte
	minutes map[deploykit.ServerID][]*deploykit.ServerMetrics

	failAppends int
	appended    int64

	carrierWrites int
	agentReads    map[deploykit.ServerID]int

	beforeUpdate func(s *deploykit.Server, upd deploykit.ServerUpdate)
}

func newStore() *store {
	return &store{
		servers: map[deploykit.ServerID]*deploykit.Server{},
		jobs:    map[deploykit.JobID]*deploykit.Job{},
		outputs: map[deploykit.JobID][]byte{},
		minutes: map[deploykit.ServerID][]*deploykit.ServerMetrics{},

		agentReads: map[deploykit.ServerID]int{},
	}
}

var notFound = deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")

func cloneServer(s *deploykit.Server) *deploykit.Server {
	c := *s
	c.AgentPins = slices.Clone(s.AgentPins)
	c.Carriers = slices.Clone(s.Carriers)
	c.JoinNonce = slices.Clone(s.JoinNonce)
	return &c
}

func (st *store) FindServerByID(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.servers[id]
	if !ok || orgID.IsZero() || s.OrganizationID != orgID {
		return nil, notFound
	}
	return cloneServer(s), nil
}

func (st *store) FindServers(context.Context, deploykit.OrganizationID, deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
	panic("not used")
}

func (st *store) FindServersInProgress(context.Context) ([]*deploykit.Server, error) {
	panic("not used")
}

func (st *store) CreateServer(_ context.Context, orgID deploykit.OrganizationID, s *deploykit.Server) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	s.ID = deploykit.NewID[deploykit.Server](&st.ids, now)
	s.OrganizationID = orgID
	s.CreatedAt, s.UpdatedAt = now, now
	if s.Status == "" {
		s.Status = deploykit.ServerRunning
	}
	st.servers[s.ID] = cloneServer(s)
	return nil
}

func (st *store) UpdateServer(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.servers[id]
	if !ok || orgID.IsZero() || s.OrganizationID != orgID {
		return nil, notFound
	}
	if st.beforeUpdate != nil {
		st.beforeUpdate(s, upd)
	}
	if upd.IfStatus != nil && s.Status != *upd.IfStatus {
		return cloneServer(s), deploykit.Errorf(deploykit.ECONFLICT, "The server changed meanwhile.")
	}
	set(&s.Status, upd.Status)
	set(&s.IPv4, upd.IPv4)
	set(&s.IPv6, upd.IPv6)
	set(&s.SSHPort, upd.SSHPort)
	set(&s.ListenPort, upd.ListenPort)
	set(&s.AgentVersion, upd.AgentVersion)
	set(&s.ConnectedAt, upd.ConnectedAt)
	set(&s.Via, upd.Via)
	set(&s.SSHHostKey, upd.SSHHostKey)
	if upd.Carriers != nil {
		s.Carriers = slices.Clone(*upd.Carriers)
		st.carrierWrites++
	}
	if upd.AgentPins != nil {
		s.AgentPins = slices.Clone(*upd.AgentPins)
	}
	return cloneServer(s), nil
}

func set[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func (st *store) DeleteServer(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, _ deploykit.ServerStatus) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.servers[id]
	if !ok || s.OrganizationID != orgID {
		return notFound
	}
	delete(st.servers, id)
	return nil
}

func (st *store) FindAgentServer(_ context.Context, id deploykit.ServerID) (*deploykit.Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.agentReads[id]++
	s, ok := st.servers[id]
	if !ok {
		return nil, notFound
	}
	return cloneServer(s), nil
}

func (st *store) FindAgentServers(_ context.Context, now time.Time) ([]*deploykit.Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []*deploykit.Server
	for _, s := range st.servers {
		if s.AgentKey != "" || (s.JoinNonce != nil && now.Before(s.JoinExpiresAt)) {
			out = append(out, cloneServer(s))
		}
	}
	return out, nil
}

func (st *store) EnrollAgent(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, key string, now time.Time) (*deploykit.Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.servers[id]
	if !ok || s.OrganizationID != orgID {
		return nil, notFound
	}
	if s.AgentKey != "" || !bytes.Equal(s.JoinNonce, nonce) || !now.Before(s.JoinExpiresAt) {
		return nil, deploykit.Errorf(deploykit.ECONFLICT, "The join was spent.")
	}
	s.AgentKey, s.JoinNonce = key, nil
	return cloneServer(s), nil
}

func (st *store) ReissueJoin(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, expires time.Time) (*deploykit.Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.servers[id]
	if !ok || s.OrganizationID != orgID {
		return nil, notFound
	}
	s.AgentKey, s.JoinNonce, s.JoinExpiresAt = "", nonce, expires
	return cloneServer(s), nil
}

func (st *store) server(id deploykit.ServerID) *deploykit.Server {
	st.mu.Lock()
	defer st.mu.Unlock()
	return cloneServer(st.servers[id])
}

func (st *store) FindJobByID(_ context.Context, orgID deploykit.OrganizationID, id deploykit.JobID) (*deploykit.Job, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	j, ok := st.jobs[id]
	if !ok || j.OrganizationID != orgID {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Job not found.")
	}
	c := *j
	return &c, nil
}

func (st *store) FindJobs(_ context.Context, orgID deploykit.OrganizationID, f deploykit.JobFilter) ([]*deploykit.Job, int, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []*deploykit.Job
	for _, j := range st.jobs {
		if j.OrganizationID == orgID && (f.ServerID == nil || *f.ServerID == j.ServerID) && (f.Kind == nil || *f.Kind == j.Kind) && (f.State == nil || *f.State == j.State) {
			c := *j
			out = append(out, &c)
		}
	}
	return out, len(out), nil
}

func (st *store) FindRunningJobs(context.Context) ([]*deploykit.Job, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []*deploykit.Job
	for _, j := range st.jobs {
		if j.State == deploykit.JobRunning {
			c := *j
			out = append(out, &c)
		}
	}
	return out, nil
}

func (st *store) CreateJob(_ context.Context, orgID deploykit.OrganizationID, job *deploykit.Job) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.servers[job.ServerID]
	if !ok || s.OrganizationID != orgID {
		return notFound
	}
	job.ID = deploykit.NewID[deploykit.Job](&st.ids, time.Now())
	job.OrganizationID, job.State, job.CreatedAt = orgID, deploykit.JobRunning, time.Now()
	c := *job
	st.jobs[job.ID] = &c
	return nil
}

func (st *store) UpdateJob(_ context.Context, orgID deploykit.OrganizationID, id deploykit.JobID, upd deploykit.JobUpdate) (*deploykit.Job, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	j, ok := st.jobs[id]
	if !ok || j.OrganizationID != orgID {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Job not found.")
	}
	if j.State.Done() {
		return nil, deploykit.Errorf(deploykit.ECONFLICT, "The job has ended.")
	}
	set(&j.AgentKey, upd.AgentKey)
	set(&j.Started, upd.Started)
	set(&j.State, upd.State)
	set(&j.OutputOmitted, upd.OutputOmitted)
	set(&j.EndedAt, upd.EndedAt)
	if upd.ExitCode != nil {
		code := *upd.ExitCode
		j.ExitCode = &code
	}
	c := *j
	return &c, nil
}

func (st *store) job(id deploykit.JobID) *deploykit.Job {
	st.mu.Lock()
	defer st.mu.Unlock()
	c := *st.jobs[id]
	return &c
}

func (st *store) AppendJobOutput(_ context.Context, orgID deploykit.OrganizationID, id deploykit.JobID, offset int64, output []byte) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	j, ok := st.jobs[id]
	if !ok || j.OrganizationID != orgID {
		return deploykit.Errorf(deploykit.ENOTFOUND, "Job not found.")
	}
	if j.State.Done() {
		return deploykit.Errorf(deploykit.ECONFLICT, "The job has ended.")
	}
	if offset != j.OutputLen {
		return fmt.Errorf("append at %d, want %d", offset, j.OutputLen)
	}
	if st.failAppends > 0 {
		st.failAppends--
		return errors.New("disk full")
	}
	st.outputs[id] = append(st.outputs[id], output...)
	st.appended += int64(len(output))
	j.OutputLen += int64(len(output))
	return nil
}

func (st *store) FindJobOutput(_ context.Context, orgID deploykit.OrganizationID, id deploykit.JobID, offset int64) ([]byte, error) {
	panic("not used")
}

func (st *store) output(id deploykit.JobID) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return string(st.outputs[id])
}

func (st *store) carrierWriteCount() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.carrierWrites
}

func (st *store) agentReadCount(id deploykit.ServerID) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.agentReads[id]
}

func (st *store) FindLastMetricMinute(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (time.Time, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if s, ok := st.servers[id]; !ok || s.OrganizationID != orgID {
		return time.Time{}, notFound
	}
	if n := len(st.minutes[id]); n > 0 {
		return st.minutes[id][n-1].Time, nil
	}
	return time.Time{}, nil
}

func (st *store) FindMetrics(context.Context, deploykit.OrganizationID, deploykit.ServerID, deploykit.MetricFilter) ([]*deploykit.ServerMetrics, error) {
	panic("not used")
}

func (st *store) CreateMetricMinutes(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, minutes []*deploykit.ServerMetrics) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if s, ok := st.servers[id]; !ok || s.OrganizationID != orgID {
		return notFound
	}
	st.minutes[id] = append(st.minutes[id], minutes...)
	return nil
}

func (st *store) minuteTimes(id deploykit.ServerID) []time.Time {
	st.mu.Lock()
	defer st.mu.Unlock()
	times := make([]time.Time, len(st.minutes[id]))
	for i, m := range st.minutes[id] {
		times[i] = m.Time
	}
	return times
}
