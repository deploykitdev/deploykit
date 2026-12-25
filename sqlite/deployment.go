package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.DeploymentService = (*DeploymentService)(nil)

type DeploymentService struct {
	db     *DB
	sealer *deploykit.Sealer
}

func NewDeploymentService(db *DB, sealer *deploykit.Sealer) *DeploymentService {
	return &DeploymentService{db: db, sealer: sealer}
}

func (s *DeploymentService) FindDeploymentByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.DeploymentID) (*deploykit.Deployment, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findDeploymentByID(ctx, tx, orgID, id)
}

func (s *DeploymentService) FindDeployments(ctx context.Context, orgID deploykit.OrganizationID, appID deploykit.AppID, filter deploykit.DeploymentFilter) ([]*deploykit.Deployment, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findDeployments(ctx, tx, orgID, "app_id = ?", nullID(&appID), filter)
}

func (s *DeploymentService) FindDeploymentPlan(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.DeploymentID) (*deploykit.DeploymentPlan, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	d, err := findDeploymentByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	return findDeploymentPlan(ctx, tx, s.sealer, d)
}

func (s *DeploymentService) CreateDeployment(ctx context.Context, orgID deploykit.OrganizationID, after deploykit.DeploymentID, next *deploykit.Deployment, plan *deploykit.DeploymentPlan) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	app, err := findAppByID(ctx, tx, orgID, next.AppID)
	if err != nil {
		return err
	}
	if app.Want == deploykit.WantRemoved {
		return errAppRemoved
	}
	newest, err := findNewestDeployment(ctx, tx, app)
	if err != nil {
		return err
	}
	if newest.ID != after {
		return deploykit.Errorf(deploykit.ECONFLICT, "This app was deployed again meanwhile. Check it and try again.")
	}
	if !next.RollbackTo.IsZero() {
		target, err := findDeploymentByID(ctx, tx, orgID, next.RollbackTo)
		if err != nil {
			return err
		}
		if target.AppID != app.ID {
			return errDeploymentNotFound
		}
	}

	app.Domains, app.Ports = next.Domains, next.Ports
	app.Want = deploykit.WantRunning
	app.UpdatedAt = tx.now
	if err := app.Validate(); err != nil {
		return err
	}
	if err := saveApp(ctx, tx, app); err != nil {
		return err
	}
	if err := supersedeUnfinished(ctx, tx, app); err != nil {
		return err
	}
	if err := createDeployment(ctx, tx, s.sealer, app, next, plan); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DeploymentService) Reseal(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stale, err := findDeploymentsSealedUnderOtherKeys(ctx, tx, s.sealer.CurrentKeyID())
	if err != nil {
		return 0, err
	}
	for _, id := range stale {
		plaintext, err := openPlan(ctx, tx, s.sealer, id)
		if err != nil {
			return 0, err
		}
		if err := savePlan(ctx, tx, s.sealer, id, plaintext); err != nil {
			return 0, err
		}
	}
	return len(stale), tx.Commit()
}

var errDeploymentNotFound = deploykit.Errorf(deploykit.ENOTFOUND, "Deployment not found.")

func createDeployment(ctx context.Context, tx *Tx, sealer *deploykit.Sealer, app *deploykit.App, d *deploykit.Deployment, plan *deploykit.DeploymentPlan) error {
	if plan == nil || plan.Spec == nil {
		return errors.New("create deployment: no plan")
	}
	if d.Domains == nil {
		d.Domains = []deploykit.AppDomain{}
	}
	if d.Ports == nil {
		d.Ports = []deploykit.AppPort{}
	}
	app.Domains, app.Ports = d.Domains, d.Ports
	d.ID = newID[deploykit.Deployment](tx)
	d.AppID, app.DeploymentID = app.ID, d.ID
	d.Status, d.Problem = deploykit.DeploymentInProgress, nil
	d.CreatedAt, d.EndedAt = tx.now, time.Time{}
	d.HasPlan = true

	plan.Spec.AppID, plan.Spec.DeploymentID = app.ID, d.ID
	plan.Spec.Want, plan.Spec.DeleteVolumes = deploykit.WantRunning, false
	if err := plan.Spec.Validate(); err != nil {
		return err
	}
	domains, err := json.Marshal(d.Domains)
	if err != nil {
		return fmt.Errorf("encode domains: %w", err)
	}
	ports, err := json.Marshal(d.Ports)
	if err != nil {
		return fmt.Errorf("encode ports: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO deployments (id, app_id, number, version, domains, ports, rollback_to, created_by, status, created_at)
		VALUES (?, ?, (SELECT COALESCE(MAX(number), 0) + 1 FROM deployments WHERE app_id = ?), ?, ?, ?, ?, ?, ?, ?)
	`,
		nullID(&d.ID),
		nullID(&d.AppID),
		nullID(&d.AppID),
		d.Version,
		string(domains),
		string(ports),
		nullID(&d.RollbackTo),
		nullID(&d.CreatedBy),
		d.Status,
		(*NullTime)(&d.CreatedAt),
	); err != nil {
		return fmt.Errorf("insert deployment: %w", err)
	}
	plaintext, err := json.Marshal(plan)
	if err != nil {
		return fmt.Errorf("encode deployment plan: %w", err)
	}
	if err := savePlan(ctx, tx, sealer, d.ID, plaintext); err != nil {
		return err
	}
	if err := claimAddresses(ctx, tx, app, d); err != nil {
		return err
	}
	return clearOldPlans(ctx, tx, app)
}

func findDeployments(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, where string, arg any, filter deploykit.DeploymentFilter) ([]*deploykit.Deployment, int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT
			id, app_id, version, domains, ports, rollback_to, created_by, status, problem, plan_key_id IS NOT NULL,
			created_at, ended_at, COUNT(*) OVER()
		FROM deployments
		WHERE app_id IN (SELECT id FROM apps WHERE organization_id = ?) AND `+where+`
		ORDER BY number DESC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		nullID(&orgID), arg,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var deployments []*deploykit.Deployment
	var n int
	for rows.Next() {
		var d deploykit.Deployment
		var domains, ports string
		var problem sql.NullString
		if err := rows.Scan(
			nullID(&d.ID),
			nullID(&d.AppID),
			&d.Version,
			&domains,
			&ports,
			nullID(&d.RollbackTo),
			nullID(&d.CreatedBy),
			&d.Status,
			&problem,
			&d.HasPlan,
			(*NullTime)(&d.CreatedAt),
			(*NullTime)(&d.EndedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		if d.Domains, d.Ports, err = decodeAddresses(domains, ports); err != nil {
			return nil, 0, fmt.Errorf("deployment %s: %w", d.ID, err)
		}
		if problem.Valid {
			if err := json.Unmarshal([]byte(problem.String), &d.Problem); err != nil {
				return nil, 0, fmt.Errorf("deployment %s: decode problem: %w", d.ID, err)
			}
		}
		deployments = append(deployments, &d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return deployments, n, nil
}

func findDeploymentByID(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.DeploymentID) (*deploykit.Deployment, error) {
	deployments, _, err := findDeployments(ctx, tx, orgID, "id = ?", nullID(&id), deploykit.DeploymentFilter{})
	if err != nil {
		return nil, err
	}
	if len(deployments) == 0 {
		return nil, errDeploymentNotFound
	}
	return deployments[0], nil
}

func findNewestDeployment(ctx context.Context, tx *Tx, app *deploykit.App) (*deploykit.Deployment, error) {
	deployments, _, err := findDeployments(ctx, tx, app.OrganizationID, "app_id = ?", nullID(&app.ID), deploykit.DeploymentFilter{Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(deployments) == 0 {
		return nil, errDeploymentNotFound
	}
	return deployments[0], nil
}

func supersedeUnfinished(ctx context.Context, tx *Tx, app *deploykit.App) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE deployments SET status = ?, ended_at = ?
		WHERE app_id = ? AND status = ?
	`, deploykit.DeploymentSuperseded, (*NullTime)(&tx.now), nullID(&app.ID), deploykit.DeploymentInProgress); err != nil {
		return fmt.Errorf("supersede deployments: %w", err)
	}
	return nil
}

func endDeployment(ctx context.Context, tx *Tx, app *deploykit.App, state *deploykit.AppState) error {
	d, err := findDeploymentByID(ctx, tx, app.OrganizationID, state.DeploymentID)
	if deploykit.ErrorCode(err) == deploykit.ENOTFOUND || err == nil && d.AppID != app.ID {
		return nil
	}
	if err != nil {
		return err
	}
	switch state.Phase {
	case deploykit.AppRunning, deploykit.AppDegraded:
		if d.Status == deploykit.DeploymentSucceeded {
			return nil
		}
		return succeed(ctx, tx, app, d)
	case deploykit.AppFailed:
		if d.Status != deploykit.DeploymentInProgress && d.Status != deploykit.DeploymentFailed {
			return nil
		}
		return fail(ctx, tx, d, state.Problem)
	}
	return nil
}

func succeed(ctx context.Context, tx *Tx, app *deploykit.App, d *deploykit.Deployment) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE deployments SET status = ?, problem = NULL, ended_at = ?
		WHERE id = ? AND app_id = ?
	`, deploykit.DeploymentSucceeded, (*NullTime)(&tx.now), nullID(&d.ID), nullID(&app.ID)); err != nil {
		return fmt.Errorf("update deployment: %w", err)
	}
	newest, err := findNewestDeployment(ctx, tx, app)
	if err != nil {
		return err
	}
	if newest.ID == d.ID {
		if err := releaseOldAddresses(ctx, tx, app, d); err != nil {
			return err
		}
	}
	return clearOldPlans(ctx, tx, app)
}

func fail(ctx context.Context, tx *Tx, d *deploykit.Deployment, problem *deploykit.AppProblem) error {
	var encoded any
	if problem != nil {
		b, err := json.Marshal(problem)
		if err != nil {
			return fmt.Errorf("encode problem: %w", err)
		}
		encoded = string(b)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE deployments SET status = ?, problem = ?, ended_at = COALESCE(ended_at, ?)
		WHERE id = ? AND app_id = ? AND (status != ? OR problem IS NOT ?)
	`,
		deploykit.DeploymentFailed, encoded, (*NullTime)(&tx.now),
		nullID(&d.ID), nullID(&d.AppID), deploykit.DeploymentFailed, encoded,
	); err != nil {
		return fmt.Errorf("update deployment: %w", err)
	}
	return nil
}

func clearOldPlans(ctx context.Context, tx *Tx, app *deploykit.App) error {
	const liveAndRollbacks = 1 + deploykit.MaxRollbacks
	if _, err := tx.ExecContext(ctx, `
		UPDATE deployments SET plan = NULL, plan_key_id = NULL
		WHERE app_id = ?1 AND plan_key_id IS NOT NULL
			AND number < (SELECT MAX(number) FROM deployments WHERE app_id = ?1)
			AND number NOT IN (
				SELECT number FROM deployments
				WHERE app_id = ?1 AND status = ?2
				ORDER BY number DESC
				LIMIT ?3
			)
	`, nullID(&app.ID), deploykit.DeploymentSucceeded, liveAndRollbacks); err != nil {
		return fmt.Errorf("clear old deployment plans: %w", err)
	}
	return nil
}

func findDeploymentPlan(ctx context.Context, tx *Tx, sealer *deploykit.Sealer, d *deploykit.Deployment) (*deploykit.DeploymentPlan, error) {
	if !d.HasPlan {
		return nil, deploykit.Errorf(deploykit.ECONFLICT, "This deployment is too old. Its settings are no longer kept.")
	}
	plaintext, err := openPlan(ctx, tx, sealer, d.ID)
	if err != nil {
		return nil, err
	}
	plan := &deploykit.DeploymentPlan{}
	if err := json.Unmarshal(plaintext, plan); err != nil {
		return nil, fmt.Errorf("deployment %s: decode plan: %w", d.ID, err)
	}
	return plan, nil
}

func openPlan(ctx context.Context, tx *Tx, sealer *deploykit.Sealer, id deploykit.DeploymentID) ([]byte, error) {
	var keyID string
	var sealed []byte
	if err := tx.QueryRowContext(ctx, `SELECT plan_key_id, plan FROM deployments WHERE id = ?`, nullID(&id)).Scan(&keyID, &sealed); err != nil {
		return nil, fmt.Errorf("deployment %s: find plan: %w", id, err)
	}
	plaintext, err := sealer.Open(keyID, sealed, []byte(id.String()))
	if err != nil {
		return nil, fmt.Errorf("deployment %s: %w", id, err)
	}
	return plaintext, nil
}

func savePlan(ctx context.Context, tx *Tx, sealer *deploykit.Sealer, id deploykit.DeploymentID, plaintext []byte) error {
	keyID, sealed := sealer.Seal(plaintext, []byte(id.String()))
	if _, err := tx.ExecContext(ctx, `
		UPDATE deployments SET plan = ?, plan_key_id = ?
		WHERE id = ?
	`, sealed, keyID, nullID(&id)); err != nil {
		return fmt.Errorf("save deployment plan: %w", err)
	}
	return nil
}

func findDeploymentsSealedUnderOtherKeys(ctx context.Context, tx *Tx, keyID string) ([]deploykit.DeploymentID, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM deployments WHERE plan_key_id != ? ORDER BY id`, keyID)
	if err != nil {
		return nil, fmt.Errorf("find plans to reseal: %w", err)
	}
	defer rows.Close()
	var ids []deploykit.DeploymentID
	for rows.Next() {
		var id deploykit.DeploymentID
		if err := rows.Scan(nullID(&id)); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
