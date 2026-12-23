package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.MemberService = (*MemberService)(nil)

type MemberService struct {
	db *DB
}

func NewMemberService(db *DB) *MemberService {
	return &MemberService{db: db}
}

func (s *MemberService) FindMemberByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.MemberID) (*deploykit.Member, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findMemberByID(ctx, tx, orgID, id)
}

func (s *MemberService) FindMembers(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.MemberFilter) ([]*deploykit.Member, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findMembers(ctx, tx, orgID, filter)
}

func (s *MemberService) UpdateMember(ctx context.Context, orgID deploykit.OrganizationID, by deploykit.UserID, id deploykit.MemberID, upd deploykit.MemberUpdate) (*deploykit.Member, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	member, err := updateMember(ctx, tx, orgID, by, id, upd)
	if err != nil {
		return member, err
	}
	return member, tx.Commit()
}

func (s *MemberService) DeleteMember(ctx context.Context, orgID deploykit.OrganizationID, by deploykit.UserID, id deploykit.MemberID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteMember(ctx, tx, orgID, by, id); err != nil {
		return err
	}
	return tx.Commit()
}

var errLastOwner = deploykit.Errorf(deploykit.ECONFLICT, "An organization needs an owner. Make another member an owner first.")

func createMember(ctx context.Context, tx *Tx, member *deploykit.Member) error {
	member.CreatedAt = tx.now
	member.UpdatedAt = member.CreatedAt

	if err := member.Validate(); err != nil {
		return err
	}
	member.ID = newID[deploykit.Member](tx)

	_, err := tx.ExecContext(ctx, `
		INSERT INTO members (id, organization_id, user_id, role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, nullID(&member.ID), nullID(&member.OrganizationID), nullID(&member.UserID), member.Role, (*NullTime)(&member.CreatedAt), (*NullTime)(&member.UpdatedAt))
	if isUniqueViolation(err) {
		return deploykit.Taken("userId", "This user is already a member of the organization.")
	}
	if err != nil {
		return fmt.Errorf("insert member: %w", err)
	}
	return nil
}

func findMembers(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, filter deploykit.MemberFilter) ([]*deploykit.Member, int, error) {
	where, args := []string{"m.organization_id = ?"}, []any{nullID(&orgID)}
	if v := filter.ID; v != nil {
		where, args = append(where, "m.id = ?"), append(args, nullID(v))
	}
	if v := filter.UserID; v != nil {
		where, args = append(where, "m.user_id = ?"), append(args, nullID(v))
	}
	if v := filter.Role; v != nil {
		where, args = append(where, "m.role = ?"), append(args, *v)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT m.id, m.organization_id, m.user_id, m.role, m.created_at, m.updated_at,
		       u.name, u.email, u.avatar_url, u.created_at, u.updated_at,
		       COUNT(*) OVER()
		FROM members m
		JOIN users u ON u.id = m.user_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY m.id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var members []*deploykit.Member
	var n int
	for rows.Next() {
		member := deploykit.Member{User: &deploykit.User{}}
		if err := rows.Scan(
			nullID(&member.ID),
			nullID(&member.OrganizationID),
			nullID(&member.UserID),
			&member.Role,
			(*NullTime)(&member.CreatedAt),
			(*NullTime)(&member.UpdatedAt),
			&member.User.Name,
			&member.User.Email,
			&member.User.AvatarURL,
			(*NullTime)(&member.User.CreatedAt),
			(*NullTime)(&member.User.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		member.User.ID = member.UserID
		members = append(members, &member)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return members, n, nil
}

func findMemberByID(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.MemberID) (*deploykit.Member, error) {
	members, _, err := findMembers(ctx, tx, orgID, deploykit.MemberFilter{ID: &id})
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Member not found.")
	}
	return members[0], nil
}

// It is read in the change's own transaction, so a role taken away a
// moment before can't still be used.
func findActor(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, by deploykit.UserID) (*deploykit.Member, error) {
	members, _, err := findMembers(ctx, tx, orgID, deploykit.MemberFilter{UserID: &by, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Organization not found.")
	}
	return members[0], nil
}

func updateMember(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, by deploykit.UserID, id deploykit.MemberID, upd deploykit.MemberUpdate) (*deploykit.Member, error) {
	org, err := lockOrganization(ctx, tx, orgID)
	if err != nil {
		return nil, err
	}
	actor, err := findActor(ctx, tx, orgID, by)
	if err != nil {
		return nil, err
	}
	member, err := findMemberByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	if !deploykit.CanChangeMember(actor, member, upd) {
		return nil, deploykit.Errorf(deploykit.EFORBIDDEN, "You can't change this member.")
	}
	wasOwner := member.Role == deploykit.RoleOwner
	if v := upd.Role; v != nil {
		member.Role = *v
	}
	member.UpdatedAt = tx.now

	if err := member.Validate(); err != nil {
		return member, err
	}
	if wasOwner && member.Role != deploykit.RoleOwner {
		if member.UserID == org.PersonalUserID {
			return member, deploykit.Errorf(deploykit.EFORBIDDEN, "The person a personal organization belongs to stays its owner.")
		}
		if err := checkOtherOwner(ctx, tx, org, member); err != nil {
			return member, err
		}
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE members SET role = ?, updated_at = ?
		WHERE id = ? AND organization_id = ?
	`, member.Role, (*NullTime)(&member.UpdatedAt), nullID(&member.ID), nullID(&orgID)); err != nil {
		return member, fmt.Errorf("update member: %w", err)
	}
	return member, nil
}

func deleteMember(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, by deploykit.UserID, id deploykit.MemberID) error {
	org, err := lockOrganization(ctx, tx, orgID)
	if err != nil {
		return err
	}
	actor, err := findActor(ctx, tx, orgID, by)
	if err != nil {
		return err
	}
	member, err := findMemberByID(ctx, tx, orgID, id)
	if err != nil {
		return err
	}
	if !deploykit.CanRemoveMember(actor, member) {
		return deploykit.Errorf(deploykit.EFORBIDDEN, "You can't remove this member.")
	}
	if member.UserID == org.PersonalUserID {
		return deploykit.Errorf(deploykit.EFORBIDDEN, "The person a personal organization belongs to can't leave it or be removed.")
	}
	if member.Role == deploykit.RoleOwner {
		if err := checkOtherOwner(ctx, tx, org, member); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM members WHERE id = ? AND organization_id = ?`, nullID(&id), nullID(&orgID)); err != nil {
		return fmt.Errorf("delete member: %w", err)
	}
	return nil
}

func checkOtherOwner(ctx context.Context, tx *Tx, locked *deploykit.Organization, member *deploykit.Member) error {
	var other bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM members
			WHERE organization_id = ? AND role = 'owner' AND id != ?
		)
	`, nullID(&locked.ID), nullID(&member.ID)).Scan(&other); err != nil {
		return fmt.Errorf("find other owner: %w", err)
	}
	if !other {
		return errLastOwner
	}
	return nil
}
