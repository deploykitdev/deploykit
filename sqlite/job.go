package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.JobService = (*JobService)(nil)

type JobService struct {
	db *DB
}

func NewJobService(db *DB) *JobService {
	return &JobService{db: db}
}

func (s *JobService) FindJobByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID) (*deploykit.Job, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findJobByID(ctx, tx, orgID, id)
}

func (s *JobService) FindJobs(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.JobFilter) ([]*deploykit.Job, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	where, args := []string{"organization_id = ?"}, []any{nullID(&orgID)}
	if v := filter.ServerID; v != nil {
		where, args = append(where, "server_id = ?"), append(args, nullID(v))
	}
	if v := filter.Kind; v != nil {
		where, args = append(where, "kind = ?"), append(args, *v)
	}
	if v := filter.State; v != nil {
		where, args = append(where, "state = ?"), append(args, *v)
	}
	return findJobs(ctx, tx, strings.Join(where, " AND ")+" ORDER BY id DESC "+formatLimitOffset(filter.Limit, filter.Offset), args...)
}

func (s *JobService) FindRunningJobs(ctx context.Context) ([]*deploykit.Job, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	jobs, _, err := findJobs(ctx, tx, "state = ? ORDER BY id ASC", deploykit.JobRunning)
	return jobs, err
}

func (s *JobService) CreateJob(ctx context.Context, orgID deploykit.OrganizationID, job *deploykit.Job) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createJob(ctx, tx, orgID, job); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *JobService) UpdateJob(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID, upd deploykit.JobUpdate) (*deploykit.Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	job, err := updateJob(ctx, tx, orgID, id, upd)
	if err != nil {
		return job, err
	}
	return job, tx.Commit()
}

func (s *JobService) AppendJobOutput(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID, offset int64, output []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := appendJobOutput(ctx, tx, orgID, id, offset, output); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *JobService) FindJobOutput(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.JobID, offset int64) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findJobOutput(ctx, tx, orgID, id, offset)
}

func createJob(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, job *deploykit.Job) error {
	if _, err := findServerByID(ctx, tx, orgID, job.ServerID); err != nil {
		return err
	}
	job.OrganizationID = orgID
	job.State = deploykit.JobRunning
	job.CreatedAt = tx.now
	argv, err := encodeStrings(job.Argv)
	if err != nil {
		return fmt.Errorf("encode argv: %w", err)
	}
	job.ID = newID[deploykit.Job](tx)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO jobs (id, organization_id, server_id, kind, argv, state, exit_code, agent_key, started, output_len, output_omitted, created_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		nullID(&job.ID),
		nullID(&job.OrganizationID),
		nullID(&job.ServerID),
		job.Kind,
		argv,
		job.State,
		nullInt(job.ExitCode),
		job.AgentKey,
		job.Started,
		job.OutputLen,
		job.OutputOmitted,
		(*NullTime)(&job.CreatedAt),
		(*NullTime)(&job.EndedAt),
	); err != nil {
		return fmt.Errorf("insert job: %w", err)
	}
	return nil
}

func findJobs(ctx context.Context, tx *Tx, whereAndOrder string, args ...any) ([]*deploykit.Job, int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, organization_id, server_id, kind, argv, state, exit_code, agent_key, started, output_len, output_omitted, created_at, ended_at, COUNT(*) OVER()
		FROM jobs
		WHERE `+whereAndOrder, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var jobs []*deploykit.Job
	var n int
	for rows.Next() {
		var job deploykit.Job
		var argv string
		var exitCode sql.NullInt64
		if err := rows.Scan(
			nullID(&job.ID),
			nullID(&job.OrganizationID),
			nullID(&job.ServerID),
			&job.Kind,
			&argv,
			&job.State,
			&exitCode,
			&job.AgentKey,
			&job.Started,
			&job.OutputLen,
			&job.OutputOmitted,
			(*NullTime)(&job.CreatedAt),
			(*NullTime)(&job.EndedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		if job.Argv, err = decodeStrings(argv); err != nil {
			return nil, 0, fmt.Errorf("job %s: argv: %w", job.ID, err)
		}
		if exitCode.Valid {
			code := int(exitCode.Int64)
			job.ExitCode = &code
		}
		jobs = append(jobs, &job)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return jobs, n, nil
}

func findJobByID(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.JobID) (*deploykit.Job, error) {
	jobs, _, err := findJobs(ctx, tx, "id = ? AND organization_id = ?", nullID(&id), nullID(&orgID))
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Job not found.")
	}
	return jobs[0], nil
}

func updateJob(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.JobID, upd deploykit.JobUpdate) (*deploykit.Job, error) {
	job, err := findJobByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	if job.State.Done() {
		return job, errJobEnded
	}
	if v := upd.AgentKey; v != nil {
		job.AgentKey = *v
	}
	if v := upd.Started; v != nil {
		job.Started = *v
	}
	if v := upd.State; v != nil {
		job.State = *v
	}
	if v := upd.ExitCode; v != nil {
		code := *v
		job.ExitCode = &code
	}
	if v := upd.OutputOmitted; v != nil {
		job.OutputOmitted = *v
	}
	if v := upd.EndedAt; v != nil {
		job.EndedAt = *v
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE jobs SET agent_key = ?, started = ?, state = ?, exit_code = ?, output_omitted = ?, ended_at = ?
		WHERE id = ? AND organization_id = ?
	`,
		job.AgentKey,
		job.Started,
		job.State,
		nullInt(job.ExitCode),
		job.OutputOmitted,
		(*NullTime)(&job.EndedAt),
		nullID(&job.ID),
		nullID(&orgID),
	); err != nil {
		return job, fmt.Errorf("update job: %w", err)
	}
	return job, nil
}

var errJobEnded = deploykit.Errorf(deploykit.ECONFLICT, "This job has already ended.")

func appendJobOutput(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.JobID, offset int64, output []byte) error {
	job, err := findJobByID(ctx, tx, orgID, id)
	if err != nil {
		return err
	}
	if job.State.Done() {
		return errJobEnded
	}
	if offset != job.OutputLen {
		return fmt.Errorf("append job output at %d: %d bytes are stored", offset, job.OutputLen)
	}
	if len(output) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO job_output (job_id, start, data)
		VALUES (?, ?, ?)
	`, nullID(&id), offset, output); err != nil {
		return fmt.Errorf("insert job output: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE jobs SET output_len = ?
		WHERE id = ? AND organization_id = ?
	`, offset+int64(len(output)), nullID(&id), nullID(&orgID)); err != nil {
		return fmt.Errorf("update job output length: %w", err)
	}
	return nil
}

func findJobOutput(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.JobID, offset int64) ([]byte, error) {
	job, err := findJobByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	if offset < 0 || offset >= job.OutputLen {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT start, data
		FROM job_output
		WHERE job_id = ? AND start + length(data) > ?
		ORDER BY start ASC
	`, nullID(&id), offset)
	if err != nil {
		return nil, fmt.Errorf("select job output: %w", err)
	}
	defer rows.Close()

	output := make([]byte, 0, job.OutputLen-offset)
	for rows.Next() {
		var start int64
		var data []byte
		if err := rows.Scan(&start, (*blob)(&data)); err != nil {
			return nil, err
		}
		output = append(output, data[max(offset-start, 0):]...)
	}
	return output, rows.Err()
}
