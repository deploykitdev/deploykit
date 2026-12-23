package deploykit

import (
	"context"
	"time"
)

type Job struct {
	ID             JobID          `json:"id"`
	OrganizationID OrganizationID `json:"organizationId"`
	ServerID       ServerID       `json:"serverId"`
	Argv           []string       `json:"argv"`
	State          JobState       `json:"state"`

	AgentKey string `json:"-"`
	Started  bool   `json:"started"`

	ExitCode *int `json:"exitCode,omitempty"`

	OutputLen     int64 `json:"outputLen"`
	OutputOmitted int64 `json:"outputOmitted"`

	CreatedAt time.Time `json:"createdAt"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
}

func (Job) IDPrefix() string { return "job" }

type JobID = ID[Job]

const (
	MaxJobOutput  = 16 << 20
	JobOutputHead = MaxJobOutput / 2
)

type JobState string

const (
	JobRunning   JobState = "running"
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"

	JobLost JobState = "lost"
)

func (s JobState) Valid() bool {
	switch s {
	case JobRunning, JobSucceeded, JobFailed, JobCancelled, JobLost:
		return true
	}
	return false
}

func (s JobState) Done() bool { return s.Valid() && s != JobRunning }

type JobService interface {
	FindJobByID(ctx context.Context, orgID OrganizationID, id JobID) (*Job, error)

	FindRunningJobs(ctx context.Context) ([]*Job, error)

	CreateJob(ctx context.Context, orgID OrganizationID, job *Job) error

	UpdateJob(ctx context.Context, orgID OrganizationID, id JobID, upd JobUpdate) (*Job, error)

	AppendJobOutput(ctx context.Context, orgID OrganizationID, id JobID, offset int64, output []byte) error

	FindJobOutput(ctx context.Context, orgID OrganizationID, id JobID, offset int64) ([]byte, error)
}

type JobUpdate struct {
	AgentKey      *string
	Started       *bool
	State         *JobState
	ExitCode      *int
	OutputOmitted *int64
	EndedAt       *time.Time
}
