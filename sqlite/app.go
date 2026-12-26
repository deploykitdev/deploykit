package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var (
	_ deploykit.AppService       = (*AppService)(nil)
	_ deploykit.ServerAppService = (*ServerAppService)(nil)
)

type AppService struct {
	db     *DB
	sealer *deploykit.Sealer
}

func NewAppService(db *DB, sealer *deploykit.Sealer) *AppService {
	return &AppService{db: db, sealer: sealer}
}

func (s *AppService) FindAppByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID) (*deploykit.App, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findAppByID(ctx, tx, orgID, id)
}

func (s *AppService) FindApps(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.AppFilter) ([]*deploykit.App, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findApps(ctx, tx, orgID, filter)
}

func (s *AppService) CreateApp(ctx context.Context, orgID deploykit.OrganizationID, app *deploykit.App, first *deploykit.Deployment, plan *deploykit.DeploymentPlan) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createApp(ctx, tx, orgID, app); err != nil {
		return err
	}
	first.Domains, first.Ports = app.Domains, app.Ports
	if err := createDeployment(ctx, tx, s.sealer, app, first, plan); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AppService) UpdateApp(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID, upd deploykit.AppUpdate) (*deploykit.App, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	app, err := updateApp(ctx, tx, orgID, id, upd)
	if err != nil {
		return app, err
	}
	return app, tx.Commit()
}

func (s *AppService) ForgetApp(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.AppID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	app, err := findAppByID(ctx, tx, orgID, id)
	if err != nil {
		return err
	}
	if app.Want != deploykit.WantRemoved {
		return deploykit.Errorf(deploykit.ECONFLICT, "Remove this app before you forget it.")
	}
	if err := deleteApp(ctx, tx, app); err != nil {
		return err
	}
	return tx.Commit()
}

type ServerAppService struct {
	PrivateNetwork  bool
	NetworkObserver *deploykit.NetworkObserver

	db     *DB
	sealer *deploykit.Sealer
}

func NewServerAppService(db *DB, sealer *deploykit.Sealer) *ServerAppService {
	return &ServerAppService{PrivateNetwork: true, db: db, sealer: sealer}
}

func (s *ServerAppService) FindServerSpec(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID) (*deploykit.ServerSpec, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	server, err := findServerByID(ctx, tx, orgID, serverID)
	if err != nil {
		return nil, err
	}
	apps, _, err := findApps(ctx, tx, orgID, deploykit.AppFilter{ServerID: &serverID})
	if err != nil {
		return nil, err
	}
	organizationServers, _, err := findServers(ctx, tx, []string{"organization_id = ?"}, []any{nullID(&orgID)}, deploykit.ServerFilter{})
	if err != nil {
		return nil, err
	}
	if !s.PrivateNetwork {
		organizationServers = nil
	}
	spec := &deploykit.ServerSpec{
		Baseline: deploykit.NewBaseline(server),
		Network:  deploykit.NewNetworkSpec(server, organizationServers, s.NetworkObserver),
	}
	var unreadable []error
	for _, app := range apps {
		appSpec, err := findAppSpec(ctx, tx, s.sealer, app)
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("app %s: %w", app.ID, err))
			continue
		}
		spec.Apps = append(spec.Apps, appSpec)
	}
	return spec, errors.Join(unreadable...)
}

func (s *ServerAppService) RecordAppState(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, state *deploykit.AppState) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := recordAppState(ctx, tx, orgID, serverID, state); err != nil {
		return err
	}
	return tx.Commit()
}

var errAppNotFound = deploykit.Errorf(deploykit.ENOTFOUND, "App not found.")

const appNameTaken deploykit.Text = "Another app in this organization has this name."

func createApp(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, app *deploykit.App) error {
	app.OrganizationID = orgID
	app.Name = strings.TrimSpace(app.Name)
	app.Want, app.DeleteVolumes = deploykit.WantRunning, false
	app.State = nil
	app.CreatedAt = tx.now
	app.UpdatedAt = app.CreatedAt

	if err := app.Validate(); err != nil {
		return err
	}
	server, err := findServerByID(ctx, tx, orgID, app.ServerID)
	if err != nil {
		return err
	}
	if server.Status == deploykit.ServerDeleting || server.Status == deploykit.ServerFailed {
		var v deploykit.Invalid
		v.Add("serverId", deploykit.FieldInvalid, "Choose a server that hasn't failed and isn't being deleted.")
		return v.Err()
	}
	app.ID = newID[deploykit.App](tx)

	_, err = tx.ExecContext(ctx, `
		INSERT INTO apps (id, organization_id, server_id, name, template, want, delete_volumes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		nullID(&app.ID),
		nullID(&app.OrganizationID),
		nullID(&app.ServerID),
		app.Name,
		app.Template,
		app.Want,
		app.DeleteVolumes,
		(*NullTime)(&app.CreatedAt),
		(*NullTime)(&app.UpdatedAt),
	)
	if isUniqueViolation(err) {
		return deploykit.Taken("name", appNameTaken)
	}
	if err != nil {
		return fmt.Errorf("insert app: %w", err)
	}
	return nil
}

func findApps(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, filter deploykit.AppFilter) ([]*deploykit.App, int, error) {
	where, args := []string{"a.organization_id = ?"}, []any{nullID(&orgID)}
	if v := filter.ID; v != nil {
		where, args = append(where, "a.id = ?"), append(args, nullID(v))
	}
	if v := filter.ServerID; v != nil {
		where, args = append(where, "a.server_id = ?"), append(args, nullID(v))
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT
			a.id, a.organization_id, a.server_id, a.name, a.template, newest.id, newest.domains, newest.ports,
			a.want, a.delete_volumes, a.state, a.created_at, a.updated_at, COUNT(*) OVER()
		FROM apps a
		JOIN deployments newest ON newest.app_id = a.id
			AND newest.number = (SELECT MAX(number) FROM deployments WHERE app_id = a.id)
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY a.id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var apps []*deploykit.App
	var n int
	for rows.Next() {
		var app deploykit.App
		var domains, ports string
		var state sql.NullString
		if err := rows.Scan(
			nullID(&app.ID),
			nullID(&app.OrganizationID),
			nullID(&app.ServerID),
			&app.Name,
			&app.Template,
			nullID(&app.DeploymentID),
			&domains,
			&ports,
			&app.Want,
			&app.DeleteVolumes,
			&state,
			(*NullTime)(&app.CreatedAt),
			(*NullTime)(&app.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		if app.Domains, app.Ports, err = decodeAddresses(domains, ports); err != nil {
			return nil, 0, fmt.Errorf("app %s: %w", app.ID, err)
		}
		if state.Valid {
			if err := json.Unmarshal([]byte(state.String), &app.State); err != nil {
				return nil, 0, fmt.Errorf("app %s: decode state: %w", app.ID, err)
			}
		}
		apps = append(apps, &app)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return apps, n, nil
}

func findAppByID(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.AppID) (*deploykit.App, error) {
	apps, _, err := findApps(ctx, tx, orgID, deploykit.AppFilter{ID: &id})
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, errAppNotFound
	}
	return apps[0], nil
}

func updateApp(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.AppID, upd deploykit.AppUpdate) (*deploykit.App, error) {
	app, err := findAppByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	before := *app
	if v := upd.Want; v != nil {
		app.Want = *v
	}
	if v := upd.DeleteVolumes; v != nil {
		app.DeleteVolumes = *v
	}
	if before.Want == deploykit.WantRemoved && (app.Want != before.Want || app.DeleteVolumes != before.DeleteVolumes) {
		return &before, errAppRemoved
	}
	if v := upd.Name; v != nil {
		app.Name = strings.TrimSpace(*v)
	}
	app.UpdatedAt = tx.now

	if err := app.Validate(); err != nil {
		return app, err
	}
	return app, saveApp(ctx, tx, app)
}

var errAppRemoved = deploykit.Errorf(deploykit.ECONFLICT, "This app is being removed.")

func saveApp(ctx context.Context, tx *Tx, app *deploykit.App) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE apps SET name = ?, want = ?, delete_volumes = ?, updated_at = ?
		WHERE id = ? AND organization_id = ?
	`, app.Name, app.Want, app.DeleteVolumes, (*NullTime)(&app.UpdatedAt), nullID(&app.ID), nullID(&app.OrganizationID))
	if isUniqueViolation(err) {
		return deploykit.Taken("name", appNameTaken)
	}
	if err != nil {
		return fmt.Errorf("update app: %w", err)
	}
	return nil
}

func deleteApp(ctx context.Context, tx *Tx, app *deploykit.App) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM apps WHERE id = ? AND organization_id = ?`, nullID(&app.ID), nullID(&app.OrganizationID)); err != nil {
		return fmt.Errorf("delete app: %w", err)
	}
	return nil
}

func checkNoApps(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, serverID deploykit.ServerID) error {
	var used bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM apps WHERE organization_id = ? AND server_id = ?)
	`, nullID(&orgID), nullID(&serverID)).Scan(&used); err != nil {
		return fmt.Errorf("find server's apps: %w", err)
	}
	if used {
		return deploykit.Errorf(deploykit.ECONFLICT, "Remove the server's apps first.")
	}
	return nil
}

func findAppSpec(ctx context.Context, tx *Tx, sealer *deploykit.Sealer, app *deploykit.App) (*deploykit.AppSpec, error) {
	if app.Want == deploykit.WantRemoved {
		return &deploykit.AppSpec{AppID: app.ID, DeploymentID: app.DeploymentID, Want: app.Want, DeleteVolumes: app.DeleteVolumes}, nil
	}
	newest, err := findDeploymentByID(ctx, tx, app.OrganizationID, app.ID, app.DeploymentID)
	if err != nil {
		return nil, err
	}
	plan, err := findDeploymentPlan(ctx, tx, sealer, newest)
	if err != nil {
		return nil, err
	}
	plan.Spec.Want = app.Want
	return plan.Spec, nil
}

func recordAppState(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, serverID deploykit.ServerID, state *deploykit.AppState) error {
	app, err := findAppByID(ctx, tx, orgID, state.AppID)
	if err != nil {
		return err
	}
	if app.ServerID != serverID {
		return errAppNotFound
	}
	if state.Phase == deploykit.AppRemoved && app.Want == deploykit.WantRemoved {
		return deleteApp(ctx, tx, app)
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode app state: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE apps SET state = ?
		WHERE id = ? AND organization_id = ? AND state IS NOT ?
	`, string(encoded), nullID(&app.ID), nullID(&orgID), string(encoded)); err != nil {
		return fmt.Errorf("update app state: %w", err)
	}
	return endDeployment(ctx, tx, app, state)
}

type claim struct {
	address string
	field   string
	taken   deploykit.Text
}

const (
	portTaken   deploykit.Text = "Another app on this server uses this port."
	domainTaken deploykit.Text = "Another app on this server uses this domain."
)

func claimsOf(d *deploykit.Deployment) []claim {
	hostPort := func(protocol deploykit.Protocol, port int) string {
		return string(protocol) + "/" + strconv.Itoa(port)
	}
	var claims []claim
	for _, x := range d.Domains {
		if x.ThroughProxy() {
			claims = append(claims, claim{"proxy/" + x.Host, "domains." + x.Name + ".host", domainTaken})
			continue
		}
		claims = append(claims, claim{hostPort(deploykit.ProtocolTCP, x.HostPort), "domains." + x.Name + ".hostPort", portTaken})
	}
	for _, x := range d.Ports {
		claims = append(claims, claim{hostPort(x.Protocol, x.HostPort), "ports." + x.Name + ".hostPort", portTaken})
	}
	return claims
}

func claimAddresses(ctx context.Context, tx *Tx, app *deploykit.App, d *deploykit.Deployment) error {
	for _, c := range claimsOf(d) {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO app_addresses (server_id, address, app_id)
			VALUES (?, ?, ?)
			ON CONFLICT (server_id, address) DO UPDATE SET app_id = excluded.app_id
			WHERE app_addresses.app_id = excluded.app_id
		`, nullID(&app.ServerID), c.address, nullID(&app.ID))
		if err != nil {
			return fmt.Errorf("claim address: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if heldByAnother := n == 0; heldByAnother {
			return deploykit.Taken(c.field, c.taken)
		}
	}
	return nil
}

func releaseOldAddresses(ctx context.Context, tx *Tx, app *deploykit.App, live *deploykit.Deployment) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_addresses WHERE app_id = ?`, nullID(&app.ID)); err != nil {
		return fmt.Errorf("release addresses: %w", err)
	}
	return claimAddresses(ctx, tx, app, live)
}

func decodeAddresses(domains, ports string) ([]deploykit.AppDomain, []deploykit.AppPort, error) {
	var d []deploykit.AppDomain
	if err := json.Unmarshal([]byte(domains), &d); err != nil {
		return nil, nil, fmt.Errorf("decode domains: %w", err)
	}
	var p []deploykit.AppPort
	if err := json.Unmarshal([]byte(ports), &p); err != nil {
		return nil, nil, fmt.Errorf("decode ports: %w", err)
	}
	return d, p, nil
}
