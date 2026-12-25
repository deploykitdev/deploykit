package sqlite

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/deploykitdev/deploykit"
)

func (s *ServerAppService) RecordBaseline(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, reports []*deploykit.BaselineReport) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := recordBaseline(ctx, tx, orgID, serverID, reports); err != nil {
		return err
	}
	return tx.Commit()
}

func recordBaseline(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, serverID deploykit.ServerID, reports []*deploykit.BaselineReport) error {
	if _, err := findServerByID(ctx, tx, orgID, serverID); err != nil {
		return err
	}
	encoded, err := json.Marshal(reports)
	if err != nil {
		return fmt.Errorf("encode baseline: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE servers SET baseline = ?
		WHERE id = ? AND organization_id = ? AND baseline IS NOT ?
	`, string(encoded), nullID(&serverID), nullID(&orgID), string(encoded)); err != nil {
		return fmt.Errorf("update baseline: %w", err)
	}
	return nil
}
