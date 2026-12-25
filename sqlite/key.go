package sqlite

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.KeyService = (*KeyService)(nil)

type KeyService struct {
	db *DB
}

func NewKeyService(db *DB) *KeyService {
	return &KeyService{db: db}
}

func (s *KeyService) UseKeys(ctx context.Context, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	known, err := findKeyIDs(ctx, tx)
	if err != nil {
		return err
	}
	if len(known) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(known, id) }) {
		return deploykit.Errorf(deploykit.ECONFLICT, "This database was used with a key that isn't given: {keys}.",
			deploykit.Params{"keys": deploykit.Verbatim(strings.Join(known, ", "))})
	}
	missing, err := findSealedKeyIDsNotIn(ctx, tx, ids)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return deploykit.Errorf(deploykit.ECONFLICT, "Data in this database is encrypted under a key that isn't given: {keys}.",
			deploykit.Params{"keys": deploykit.Verbatim(strings.Join(missing, ", "))})
	}
	if !slices.Contains(known, ids[0]) {
		if err := createKeyID(ctx, tx, ids[0]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func findKeyIDs(ctx context.Context, tx *Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT key_id FROM app_keys ORDER BY created_at DESC, key_id`)
	if err != nil {
		return nil, fmt.Errorf("find key IDs: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan key ID: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find key IDs: %w", err)
	}
	return ids, nil
}

func createKeyID(ctx context.Context, tx *Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_keys (key_id, created_at) VALUES (?, ?)
	`, id, (*NullTime)(&tx.now)); err != nil {
		return fmt.Errorf("insert key ID: %w", err)
	}
	return nil
}

// findSealedKeyIDsNotIn returns the IDs of the keys other than ids that
// data in the database is sealed under, which only those keys can open.
func findSealedKeyIDsNotIn(ctx context.Context, tx *Tx, ids []string) ([]string, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT key_id FROM (
			SELECT credentials_key_id AS key_id FROM connections
			UNION
			SELECT plan_key_id FROM deployments WHERE plan_key_id IS NOT NULL
		)
		WHERE key_id NOT IN (`+strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ")+`)
		ORDER BY key_id
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("find sealed key IDs: %w", err)
	}
	defer rows.Close()
	var missing []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan sealed key ID: %w", err)
		}
		missing = append(missing, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find sealed key IDs: %w", err)
	}
	return missing, nil
}
