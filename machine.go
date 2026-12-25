package deploykit

import (
	"context"
	"io"
	"time"
)

type Machine interface {
	Info(ctx context.Context) (*AgentInfo, error)

	Exec(ctx context.Context, argv []string, stdout, stderr io.Writer) (exitCode int, err error)

	Put(ctx context.Context, upload *Upload) error

	Upkeep(ctx context.Context) *Upkeep

	Reboot(ctx context.Context) error
}

type JobRunner interface {
	StartJob(ctx context.Context, id JobID, argv []string) error

	AttachJob(ctx context.Context, id JobID, offset int64, follow bool, w io.Writer) (*JobStatus, error)

	CancelJob(ctx context.Context, id JobID) (*JobStatus, error)

	FindJobs(ctx context.Context) ([]JobID, error)

	DeleteJob(ctx context.Context, id JobID) error
}

type JobStatus struct {
	State JobState

	ExitCode *int

	Offset int64

	OutputOmitted int64

	StartedAt time.Time
	EndedAt   time.Time
}

type AgentBuild struct {
	Size   int64
	SHA256 string
	Body   io.Reader
}

type AgentUpdater interface {
	Upgrade(ctx context.Context, version string, build *AgentBuild, confirmWithin time.Duration) error

	Confirm() error
}
