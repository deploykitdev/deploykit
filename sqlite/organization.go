package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.OrganizationService = (*OrganizationService)(nil)

type OrganizationService struct {
	db *DB
}

func NewOrganizationService(db *DB) *OrganizationService {
	return &OrganizationService{db: db}
}

func (s *OrganizationService) FindOrganizationByID(ctx context.Context, id deploykit.OrganizationID) (*deploykit.Organization, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findOrganizationByID(ctx, tx, id)
}

func (s *OrganizationService) FindOrganizations(ctx context.Context, userID deploykit.UserID, filter deploykit.OrganizationFilter) ([]*deploykit.Organization, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findOrganizations(ctx, tx, []string{"id IN (SELECT organization_id FROM members WHERE user_id = ?)"}, []any{nullID(&userID)}, filter)
}

func (s *OrganizationService) CreateOrganization(ctx context.Context, org *deploykit.Organization, owner deploykit.UserID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createOrganization(ctx, tx, org, owner); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *OrganizationService) UpdateOrganization(ctx context.Context, id deploykit.OrganizationID, upd deploykit.OrganizationUpdate) (*deploykit.Organization, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	org, err := updateOrganization(ctx, tx, id, upd)
	if err != nil {
		return org, err
	}
	return org, tx.Commit()
}

func (s *OrganizationService) DeleteOrganization(ctx context.Context, id deploykit.OrganizationID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteOrganization(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func createOrganization(ctx context.Context, tx *Tx, org *deploykit.Organization, owner deploykit.UserID) error {
	org.Name = strings.TrimSpace(org.Name)
	org.CreatedAt = tx.now
	org.UpdatedAt = org.CreatedAt

	if err := org.Validate(); err != nil {
		return err
	}
	if _, err := findUserByID(ctx, tx, owner); err != nil {
		return err
	}
	org.PersonalUserID = deploykit.UserID{}
	if org.Type == deploykit.OrganizationPersonal {
		org.PersonalUserID = owner
	}
	org.ID = newID[deploykit.Organization](tx)

	_, err := tx.ExecContext(ctx, `
		INSERT INTO organizations (id, name, type, personal_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, nullID(&org.ID), org.Name, org.Type, nullID(&org.PersonalUserID), (*NullTime)(&org.CreatedAt), (*NullTime)(&org.UpdatedAt))
	if isUniqueViolation(err) {
		return deploykit.Errorf(deploykit.ECONFLICT, "This user already has a personal organization.")
	}
	if err != nil {
		return fmt.Errorf("insert organization: %w", err)
	}

	return createMember(ctx, tx, &deploykit.Member{OrganizationID: org.ID, UserID: owner, Role: deploykit.RoleOwner})
}

// where is
// never empty: every caller scopes the read.
func findOrganizations(ctx context.Context, tx *Tx, where []string, args []any, filter deploykit.OrganizationFilter) ([]*deploykit.Organization, int, error) {
	if v := filter.ID; v != nil {
		where, args = append(where, "id = ?"), append(args, nullID(v))
	}
	if v := filter.Type; v != nil {
		where, args = append(where, "type = ?"), append(args, *v)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, type, personal_user_id, created_at, updated_at, COUNT(*) OVER()
		FROM organizations
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var orgs []*deploykit.Organization
	var n int
	for rows.Next() {
		var org deploykit.Organization
		if err := rows.Scan(
			nullID(&org.ID),
			&org.Name,
			&org.Type,
			nullID(&org.PersonalUserID),
			(*NullTime)(&org.CreatedAt),
			(*NullTime)(&org.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		orgs = append(orgs, &org)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return orgs, n, nil
}

func findOrganizationByID(ctx context.Context, tx *Tx, id deploykit.OrganizationID) (*deploykit.Organization, error) {
	orgs, _, err := findOrganizations(ctx, tx, []string{"id = ?"}, []any{nullID(&id)}, deploykit.OrganizationFilter{})
	if err != nil {
		return nil, err
	}
	if len(orgs) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Organization not found.")
	}
	return orgs[0], nil
}

// lockOrganization reads an organization at the start of a write whose
// rule reads rows the write doesn't change, such as the last-owner check.
// SQLite's one writer serializes those writes; a store whose writes run
// at once must lock the organization's row here, since locking only the
// rows a write changes lets two owners each demote themselves.
func lockOrganization(ctx context.Context, tx *Tx, id deploykit.OrganizationID) (*deploykit.Organization, error) {
	return findOrganizationByID(ctx, tx, id)
}

func updateOrganization(ctx context.Context, tx *Tx, id deploykit.OrganizationID, upd deploykit.OrganizationUpdate) (*deploykit.Organization, error) {
	org, err := findOrganizationByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if v := upd.Name; v != nil {
		org.Name = strings.TrimSpace(*v)
	}
	org.UpdatedAt = tx.now

	if err := org.Validate(); err != nil {
		return org, err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE organizations SET name = ?, updated_at = ?
		WHERE id = ?
	`, org.Name, (*NullTime)(&org.UpdatedAt), nullID(&org.ID)); err != nil {
		return org, fmt.Errorf("update organization: %w", err)
	}
	return org, nil
}

func deleteOrganization(ctx context.Context, tx *Tx, id deploykit.OrganizationID) error {
	org, err := findOrganizationByID(ctx, tx, id)
	if err != nil {
		return err
	}
	if org.Type == deploykit.OrganizationPersonal {
		return deploykit.Errorf(deploykit.EFORBIDDEN, "A personal organization can't be deleted.")
	}
	var hasServers bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM servers WHERE organization_id = ?)`, nullID(&id)).Scan(&hasServers); err != nil {
		return fmt.Errorf("find organization's servers: %w", err)
	}
	if hasServers {
		return deploykit.Errorf(deploykit.ECONFLICT, "Delete the organization's servers first.")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM organizations WHERE id = ?`, nullID(&id)); err != nil {
		return fmt.Errorf("delete organization: %w", err)
	}
	return nil
}
