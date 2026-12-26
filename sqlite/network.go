package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/deploykitdev/deploykit"
)

func (s *ServerAppService) RecordNetwork(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, report *deploykit.NetworkReport) (othersMustKnow bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	othersMustKnow, err = recordNetwork(ctx, tx, orgID, serverID, report)
	if err != nil {
		return false, err
	}
	return othersMustKnow, tx.Commit()
}

func recordNetwork(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, serverID deploykit.ServerID, report *deploykit.NetworkReport) (othersMustKnow bool, err error) {
	server, err := findServerByID(ctx, tx, orgID, serverID)
	if err != nil {
		return false, err
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return false, fmt.Errorf("encode network: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE servers SET network = ?
		WHERE id = ? AND organization_id = ? AND network IS NOT ?
	`, string(encoded), nullID(&serverID), nullID(&orgID), string(encoded))
	if isUniqueViolation(err) {
		return false, deploykit.Errorf(deploykit.ECONFLICT, "Another server has this network key.")
	}
	if err != nil {
		return false, fmt.Errorf("update network: %w", err)
	}
	return !report.TellsOthersTheSameAs(server.Network), nil
}

func (s *ServerAppService) RecordSighting(ctx context.Context, orgID deploykit.OrganizationID, serverID deploykit.ServerID, key deploykit.NetworkKey, from netip.AddrPort) (othersMustKnow bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	othersMustKnow, err = recordSighting(ctx, tx, orgID, serverID, key, from)
	if err != nil {
		return false, err
	}
	return othersMustKnow, tx.Commit()
}

func recordSighting(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, serverID deploykit.ServerID, key deploykit.NetworkKey, from netip.AddrPort) (othersMustKnow bool, err error) {
	server, err := findServerByID(ctx, tx, orgID, serverID)
	if err != nil {
		return false, err
	}
	if server.Network == nil || server.Network.Key != key || server.NetworkSighting == from {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE servers SET network_sighting = ?
		WHERE id = ? AND organization_id = ?
	`, from.String(), nullID(&serverID), nullID(&orgID)); err != nil {
		return false, fmt.Errorf("update network sighting: %w", err)
	}
	return true, nil
}

func nextServerAddress(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID) (netip.Addr, error) {
	rows, err := tx.QueryContext(ctx, `SELECT network_address FROM servers WHERE organization_id = ?`, nullID(&orgID))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("find network addresses: %w", err)
	}
	defer rows.Close()

	var taken []netip.Addr
	for rows.Next() {
		var a netip.Addr
		if err := rows.Scan((*nullAddr)(&a)); err != nil {
			return netip.Addr{}, err
		}
		taken = append(taken, a)
	}
	if err := rows.Err(); err != nil {
		return netip.Addr{}, err
	}
	return deploykit.NextServerAddress(taken)
}
