package ssh

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/deploykitdev/deploykit"
)

func (s *AgentService) StartJob(ctx context.Context, orgID deploykit.OrganizationID, job *deploykit.Job) error {
	if len(job.Argv) == 0 {
		return deploykit.Errorf(deploykit.EINVALID, "Give the job a command.")
	}
	if _, err := s.servers.FindServerByID(ctx, orgID, job.ServerID); err != nil {
		return err
	}
	job.State = deploykit.JobRunning
	if err := s.jobs.CreateJob(ctx, orgID, job); err != nil {
		return err
	}
	followed := *job
	s.follow(&followed)
	return nil
}

func (s *AgentService) CancelJob(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID) (*deploykit.Job, error) {
	job, err := s.jobs.FindJobByID(ctx, orgID, id)
	if err != nil || job.State.Done() {
		return job, err
	}
	f := s.follower(id)
	cancelled, err := s.cancelJob(ctx, f, job)
	if err != nil || cancelled != nil {
		return cancelled, err
	}
	if f != nil {
		select {
		case <-f.done:
		case <-ctx.Done():
		}
	}
	return s.jobs.FindJobByID(ctx, orgID, id)
}

func (s *AgentService) cancelJob(ctx context.Context, f *follower, job *deploykit.Job) (*deploykit.Job, error) {
	if f != nil {
		f.startMu.Lock()
		defer f.startMu.Unlock()
	}
	job, err := s.jobs.FindJobByID(ctx, job.OrganizationID, job.ID)
	if err != nil || job.State.Done() {
		return job, err
	}
	if job.AgentKey == "" {
		return s.endUnstarted(ctx, job)
	}
	sess, err := s.session(ctx, job.OrganizationID, job.ServerID)
	if err != nil {
		return nil, err
	}
	err = sess.call(ctx, opJobCancel, jobArgs{ID: job.ID.String()}, nil, nil, nil, nil)
	if err = refusal(err, nil); errors.Is(err, errNoJob) && !job.Started && sess.agentKey == job.AgentKey {
		return s.endUnstarted(ctx, job)
	}
	return nil, err
}

func (s *AgentService) endUnstarted(ctx context.Context, job *deploykit.Job) (*deploykit.Job, error) {
	state, ended := deploykit.JobCancelled, s.Now()
	return s.jobs.UpdateJob(ctx, job.OrganizationID, job.ID, deploykit.JobUpdate{State: &state, EndedAt: &ended})
}

type follower struct {
	done    chan struct{}
	startMu sync.Mutex
}

func (s *AgentService) follower(id deploykit.JobID) *follower {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.following[id]
}

func (s *AgentService) follow(job *deploykit.Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.ctx.Err() != nil || s.following[job.ID] != nil {
		return
	}
	f := &follower{done: make(chan struct{})}
	s.following[job.ID] = f
	s.wg.Go(func() {
		defer close(f.done)
		s.followJob(f, job)
		s.mu.Lock()
		delete(s.following, job.ID)
		s.mu.Unlock()
	})
}

var errGivenToAnother = errors.New("the job was given to another agent")

func (s *AgentService) followJob(f *follower, job *deploykit.Job) {
	ctx := s.ctx
	for ; ctx.Err() == nil; sleep(ctx, time.Second) {
		now, err := s.jobs.FindJobByID(ctx, job.OrganizationID, job.ID)
		if deploykit.ErrorCode(err) == deploykit.ENOTFOUND || err == nil && now.State.Done() {
			return
		}
		if err != nil {
			s.Logger.Error("job: read it", "job", job.ID, "err", err)
			continue
		}
		job = now
		if s.followOnce(ctx, f, job) {
			return
		}
	}
}

func (s *AgentService) followOnce(ctx context.Context, f *follower, job *deploykit.Job) (ended bool) {
	sess, err := s.waitJobSession(ctx, job)
	if errors.Is(err, errServerDeleted) {
		return s.endJob(ctx, job, jobStatus{State: string(deploykit.JobLost)}, err.Error())
	}
	if err != nil {
		return false
	}
	st, err := s.runJob(ctx, f, sess, job)
	switch {
	case errors.Is(err, errJobDone):
		return true
	case errors.Is(err, errNoJob), errors.Is(err, errGivenToAnother):
		return s.endJob(ctx, job, jobStatus{State: string(deploykit.JobLost)}, err.Error())
	case deploykit.ErrorCode(err) == deploykit.EINVALID:
		return s.endJob(ctx, job, jobStatus{State: string(deploykit.JobFailed)}, err.Error())
	case err != nil:
		s.Logger.Info("job: attaching again", "job", job.ID, "via", sess.via, "err", err)
		return false
	case deploykit.JobState(st.State) == deploykit.JobRunning:
		return false
	}
	if !s.endJob(ctx, job, st, "") {
		return false
	}
	s.deleteAgentJob(ctx, sess, job.ID)
	return true
}

var errServerDeleted = errors.New("the server was deleted")

func (s *AgentService) waitJobSession(ctx context.Context, job *deploykit.Job) (*session, error) {
	if _, err := s.servers.FindServerByID(ctx, job.OrganizationID, job.ServerID); deploykit.ErrorCode(err) == deploykit.ENOTFOUND {
		return nil, errServerDeleted
	}
	ctx, cancel := context.WithTimeout(ctx, s.jobServerCheck)
	defer cancel()
	return s.waitSession(ctx, job.ServerID)
}

var errJobDone = errors.New("the job was ended meanwhile")

func (s *AgentService) runJob(ctx context.Context, f *follower, sess *session, job *deploykit.Job) (jobStatus, error) {
	var st jobStatus
	if !job.Started {
		if err := s.startJob(ctx, f, sess, job); err != nil {
			return st, err
		}
	}
	out := &jobOutput{ctx: ctx, jobs: s.jobs, job: job, max: s.MaxJobOutput, stored: job.OutputLen}
	stop := s.storeOutputEvery(ctx, out)
	err := sess.call(ctx, opJobAttach, jobAttachArgs{ID: job.ID.String(), Offset: job.OutputLen, Follow: true}, nil, into(out), nil, &st)
	stop()
	if serr := out.store(); err == nil {
		err = serr
	}
	return st, refusal(err, nil)
}

func (s *AgentService) startJob(ctx context.Context, f *follower, sess *session, job *deploykit.Job) error {
	f.startMu.Lock()
	defer f.startMu.Unlock()
	now, err := s.jobs.FindJobByID(ctx, job.OrganizationID, job.ID)
	if err != nil {
		return err
	}
	if now.State.Done() {
		return errJobDone
	}
	if now.AgentKey == "" {
		if _, err := s.jobs.UpdateJob(ctx, job.OrganizationID, job.ID, deploykit.JobUpdate{AgentKey: &sess.agentKey}); err != nil {
			return err
		}
		now.AgentKey = sess.agentKey
	}
	job.AgentKey = now.AgentKey
	if job.AgentKey != sess.agentKey {
		return errGivenToAnother
	}
	if err := sess.call(ctx, opJobStart, jobStartArgs{ID: job.ID.String(), Argv: job.Argv}, nil, nil, nil, nil); err != nil {
		return refusal(err, errJobRefused)
	}
	started := true
	if _, err := s.jobs.UpdateJob(ctx, job.OrganizationID, job.ID, deploykit.JobUpdate{Started: &started}); err != nil {
		return err
	}
	job.Started = true
	return nil
}

var errJobRefused = deploykit.Errorf(deploykit.EINVALID, "The server's agent couldn't start the job.")

func (s *AgentService) endJob(ctx context.Context, job *deploykit.Job, st jobStatus, why string) bool {
	state, ended := jobState(st), s.Now()
	upd := deploykit.JobUpdate{State: &state, ExitCode: st.ExitCode, OutputOmitted: &st.Omitted, EndedAt: &ended}
	if _, err := s.jobs.UpdateJob(context.WithoutCancel(ctx), job.OrganizationID, job.ID, upd); err != nil {
		s.Logger.Error("job: record its end", "job", job.ID, "err", err)
		return false
	}
	s.Logger.Info("job ended", "job", job.ID, "state", state, "why", why)
	return true
}

func (s *AgentService) deleteAgentJob(ctx context.Context, sess *session, id deploykit.JobID) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := sess.call(ctx, opJobDelete, jobArgs{ID: id.String()}, nil, nil, nil, nil); err != nil {
		s.Logger.Info("job: still on its server", "job", id, "server", sess.serverID, "err", err)
	}
}

func (s *AgentService) deleteEndedJobs(ctx context.Context, sess *session) {
	var held jobListResult
	if err := sess.call(ctx, opJobList, nil, nil, nil, nil, &held); err != nil {
		s.Logger.Info("job: list those on a server", "server", sess.serverID, "err", err)
		return
	}
	for _, v := range held.IDs {
		id, err := deploykit.ParseID[deploykit.Job](v)
		if err != nil {
			continue
		}
		job, err := s.jobs.FindJobByID(ctx, sess.orgID, id)
		if deploykit.ErrorCode(err) == deploykit.ENOTFOUND || err == nil && job.State.Done() {
			s.deleteAgentJob(ctx, sess, id)
		}
	}
}

func jobState(st jobStatus) deploykit.JobState {
	if state := deploykit.JobState(st.State); state.Done() {
		return state
	}
	return deploykit.JobFailed
}

const jobOutputChunk = 256 << 10

type jobOutput struct {
	ctx  context.Context
	jobs deploykit.JobService
	job  *deploykit.Job
	max  int64

	mu      sync.Mutex
	pending []byte
	stored  int64
}

func (o *jobOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if room := o.max - o.stored - int64(len(o.pending)); room > 0 {
		o.pending = append(o.pending, p[:min(int64(len(p)), room)]...)
	}
	if len(o.pending) >= jobOutputChunk {
		if err := o.storeLocked(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (o *jobOutput) store() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.storeLocked()
}

func (o *jobOutput) storeLocked() error {
	if len(o.pending) == 0 {
		return nil
	}
	if err := o.jobs.AppendJobOutput(o.ctx, o.job.OrganizationID, o.job.ID, o.stored, o.pending); err != nil {
		return fmt.Errorf("store job output: %w", err)
	}
	o.stored += int64(len(o.pending))
	o.pending = o.pending[:0]
	return nil
}

func (s *AgentService) storeOutputEvery(ctx context.Context, out *jobOutput) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(s.JobOutputInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if err := out.store(); err != nil {
				s.Logger.Error("job: store its output", "job", out.job.ID, "err", err)
			}
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}
