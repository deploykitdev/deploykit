package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.ConnectionService = (*ConnectionService)(nil)

type ConnectionService struct {
	db     *DB
	sealer *deploykit.Sealer
}

func NewConnectionService(db *DB, sealer *deploykit.Sealer) *ConnectionService {
	return &ConnectionService{db: db, sealer: sealer}
}

func (s *ConnectionService) FindConnectionByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (*deploykit.Connection, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findConnectionByID(ctx, tx, orgID, id)
}

func (s *ConnectionService) FindConnections(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ConnectionFilter) ([]*deploykit.Connection, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findConnections(ctx, tx, orgID, filter)
}

func (s *ConnectionService) CreateConnection(ctx context.Context, orgID deploykit.OrganizationID, conn *deploykit.Connection, creds deploykit.Credentials) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := s.createConnection(ctx, tx, orgID, conn, creds); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *ConnectionService) UpdateConnection(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID, upd deploykit.ConnectionUpdate) (*deploykit.Connection, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	conn, err := s.updateConnection(ctx, tx, orgID, id, upd)
	if err != nil {
		return conn, err
	}
	return conn, tx.Commit()
}

func (s *ConnectionService) DeleteConnection(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteConnection(ctx, tx, orgID, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *ConnectionService) FindConnectionCredentials(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (deploykit.Credentials, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var keyID string
	var sealed []byte
	err = tx.QueryRowContext(ctx, `
		SELECT credentials_key_id, credentials FROM connections
		WHERE id = ? AND organization_id = ?
	`, nullID(&id), nullID(&orgID)).Scan(&keyID, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errConnectionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find connection credentials: %w", err)
	}
	return s.open(id, keyID, sealed)
}

// Reseal seals again, under the current key, every connection's
// credentials sealed under another, and returns how many it changed. It
// fails, changing nothing, if any credentials are sealed under a key the
// sealer doesn't have.
func (s *ConnectionService) Reseal(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	type row struct {
		id     deploykit.ConnectionID
		orgID  deploykit.OrganizationID
		keyID  string
		sealed []byte
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, organization_id, credentials_key_id, credentials FROM connections
		WHERE credentials_key_id != ?
	`, s.sealer.CurrentKeyID())
	if err != nil {
		return 0, fmt.Errorf("find credentials to reseal: %w", err)
	}
	var stale []row
	for rows.Next() {
		var r row
		if err := rows.Scan(nullID(&r.id), nullID(&r.orgID), &r.keyID, &r.sealed); err != nil {
			rows.Close()
			return 0, err
		}
		stale = append(stale, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	for _, r := range stale {
		creds, err := s.open(r.id, r.keyID, r.sealed)
		if err != nil {
			return 0, err
		}
		if err := s.setCredentials(ctx, tx, r.orgID, r.id, creds); err != nil {
			return 0, err
		}
	}
	return len(stale), tx.Commit()
}

var errConnectionNotFound = deploykit.Errorf(deploykit.ENOTFOUND, "Connection not found.")

// The connection's ID is the additional data, so credentials copied into
// another connection's row don't open there.
func (s *ConnectionService) seal(id deploykit.ConnectionID, creds deploykit.Credentials) (keyID string, sealed []byte) {
	plaintext, _ := json.Marshal(creds) // a map of strings always encodes
	return s.sealer.Seal(plaintext, []byte(id.String()))
}

func (s *ConnectionService) setCredentials(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ConnectionID, creds deploykit.Credentials) error {
	keyID, sealed := s.seal(id, creds)
	if _, err := tx.ExecContext(ctx, `
		UPDATE connections SET credentials = ?, credentials_key_id = ?
		WHERE id = ? AND organization_id = ?
	`, sealed, keyID, nullID(&id), nullID(&orgID)); err != nil {
		return fmt.Errorf("set connection credentials: %w", err)
	}
	return nil
}

func (s *ConnectionService) open(id deploykit.ConnectionID, keyID string, sealed []byte) (deploykit.Credentials, error) {
	plaintext, err := s.sealer.Open(keyID, sealed, []byte(id.String()))
	if err != nil {
		return nil, fmt.Errorf("connection %s: %w", id, err)
	}
	var creds deploykit.Credentials
	if err := json.Unmarshal(plaintext, &creds); err != nil {
		return nil, fmt.Errorf("connection %s: decode credentials: %w", id, err)
	}
	return creds, nil
}

func (s *ConnectionService) createConnection(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, conn *deploykit.Connection, creds deploykit.Credentials) error {
	conn.OrganizationID = orgID
	conn.Name = strings.TrimSpace(conn.Name)
	conn.CreatedAt = tx.now
	conn.UpdatedAt = conn.CreatedAt

	if err := conn.Validate(); err != nil {
		return err
	}
	if _, err := findOrganizationByID(ctx, tx, orgID); err != nil {
		return err
	}
	conn.ID = newID[deploykit.Connection](tx)
	keyID, sealed := s.seal(conn.ID, creds)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO connections (id, organization_id, provider, name, credentials, credentials_key_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, nullID(&conn.ID), nullID(&conn.OrganizationID), conn.Provider, conn.Name, sealed, keyID, (*NullTime)(&conn.CreatedAt), (*NullTime)(&conn.UpdatedAt)); err != nil {
		return fmt.Errorf("insert connection: %w", err)
	}
	return nil
}

func findConnections(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, filter deploykit.ConnectionFilter) ([]*deploykit.Connection, int, error) {
	where, args := []string{"organization_id = ?"}, []any{nullID(&orgID)}
	if v := filter.ID; v != nil {
		where, args = append(where, "id = ?"), append(args, nullID(v))
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, organization_id, provider, name, created_at, updated_at, COUNT(*) OVER()
		FROM connections
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var conns []*deploykit.Connection
	var n int
	for rows.Next() {
		var conn deploykit.Connection
		if err := rows.Scan(
			nullID(&conn.ID),
			nullID(&conn.OrganizationID),
			&conn.Provider,
			&conn.Name,
			(*NullTime)(&conn.CreatedAt),
			(*NullTime)(&conn.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		conns = append(conns, &conn)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return conns, n, nil
}

func findConnectionByID(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (*deploykit.Connection, error) {
	conns, _, err := findConnections(ctx, tx, orgID, deploykit.ConnectionFilter{ID: &id})
	if err != nil {
		return nil, err
	}
	if len(conns) == 0 {
		return nil, errConnectionNotFound
	}
	return conns[0], nil
}

func (s *ConnectionService) updateConnection(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ConnectionID, upd deploykit.ConnectionUpdate) (*deploykit.Connection, error) {
	conn, err := findConnectionByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	if v := upd.Name; v != nil {
		conn.Name = strings.TrimSpace(*v)
	}
	conn.UpdatedAt = tx.now

	if err := conn.Validate(); err != nil {
		return conn, err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE connections SET name = ?, updated_at = ?
		WHERE id = ? AND organization_id = ?
	`, conn.Name, (*NullTime)(&conn.UpdatedAt), nullID(&conn.ID), nullID(&orgID)); err != nil {
		return conn, fmt.Errorf("update connection: %w", err)
	}
	if upd.Credentials != nil {
		if err := s.setCredentials(ctx, tx, orgID, conn.ID, upd.Credentials); err != nil {
			return conn, err
		}
	}
	return conn, nil
}

func deleteConnection(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ConnectionID) error {
	if _, err := findConnectionByID(ctx, tx, orgID, id); err != nil {
		return err
	}
	var used bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM servers WHERE organization_id = ? AND connection_id = ?)
	`, nullID(&orgID), nullID(&id)).Scan(&used); err != nil {
		return fmt.Errorf("find connection's servers: %w", err)
	}
	if used {
		return deploykit.Errorf(deploykit.ECONFLICT, "Delete the servers made with this connection first.")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM connections WHERE id = ? AND organization_id = ?`, nullID(&id), nullID(&orgID)); err != nil {
		return fmt.Errorf("delete connection: %w", err)
	}
	return nil
}
