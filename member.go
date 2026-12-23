package deploykit

import (
	"context"
	"time"
)

// A user is a member of each organization at most
// once, and every organization keeps at least one owner: the last owner
// can neither leave nor be given another role.
type Member struct {
	ID             MemberID       `json:"id"`
	OrganizationID OrganizationID `json:"organizationId"`
	UserID         UserID         `json:"userId"`
	Role           Role           `json:"role"`

	// Attached by the finds.
	User *User `json:"user,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (Member) IDPrefix() string { return "mem" }

type MemberID = ID[Member]

func (m *Member) Validate() error {
	var v Invalid
	if m.OrganizationID.IsZero() {
		v.Add("organizationId", FieldRequired, "Choose an organization.")
	}
	if m.UserID.IsZero() {
		v.Add("userId", FieldRequired, "Choose a user.")
	}
	if !m.Role.Valid() {
		v.Add("role", FieldInvalid, "Choose owner, admin or member.")
	}
	return v.Err()
}

// Each role can do
// everything the ones after it can.
type Role string

const (
	RoleOwner Role = "owner"

	RoleAdmin Role = "admin"

	RoleMember Role = "member"
)

func (r Role) Valid() bool {
	return r.rank() > 0
}

// AtLeast reports whether r can do everything other can. An invalid role
// is never at least anything.
func (r Role) AtLeast(other Role) bool {
	return r.rank() > 0 && r.rank() >= other.rank()
}

func (r Role) rank() int {
	switch r {
	case RoleOwner:
		return 3
	case RoleAdmin:
		return 2
	case RoleMember:
		return 1
	}
	return 0
}

// CanChangeMember reports whether actor may make upd to target. Admins
// manage members, and only owners make an owner or change one. Both must
// be in the same organization.
func CanChangeMember(actor, target *Member, upd MemberUpdate) bool {
	if actor.OrganizationID != target.OrganizationID || !actor.Role.AtLeast(RoleAdmin) {
		return false
	}
	touchesOwner := target.Role == RoleOwner || (upd.Role != nil && *upd.Role == RoleOwner)
	return !touchesOwner || actor.Role == RoleOwner
}

// CanRemoveMember reports whether actor may remove target from their
// organization. Anyone may leave; admins remove members, and only owners
// remove an owner. Both must be in the same organization.
func CanRemoveMember(actor, target *Member) bool {
	if actor.OrganizationID != target.OrganizationID {
		return false
	}
	if actor.ID == target.ID {
		return true
	}
	if !actor.Role.AtLeast(RoleAdmin) {
		return false
	}
	return target.Role != RoleOwner || actor.Role == RoleOwner
}

type MemberService interface {
	// FindMemberByID retrieves a member of orgID by ID, with their user.
	// Returns ENOTFOUND if orgID has no such member.
	FindMemberByID(ctx context.Context, orgID OrganizationID, id MemberID) (*Member, error)

	// FindMembers retrieves a list of orgID's members by filter, with their
	// users, oldest first. Also returns the total count of matching
	// members, which may differ from the number returned if filter.Limit
	// is set.
	FindMembers(ctx context.Context, orgID OrganizationID, filter MemberFilter) ([]*Member, int, error)

	// UpdateMember updates a member of orgID, as the user by. Returns the
	// member's new state even if an error occurs. Returns ENOTFOUND if by
	// is not a member of orgID or orgID has no member id, EFORBIDDEN if by's
	// role may not make the change or it would take owner away from the
	// user a personal organization belongs to, and ECONFLICT if the
	// change would leave the organization without an owner.
	UpdateMember(ctx context.Context, orgID OrganizationID, by UserID, id MemberID, upd MemberUpdate) (*Member, error)

	// DeleteMember removes a member from orgID, as the user by, whether they
	// leave or are removed. Returns ENOTFOUND if by is not a member of orgID
	// or orgID has no member id, EFORBIDDEN if by's role may not remove
	// them or they are the user a personal organization belongs to, and
	// ECONFLICT if they are the organization's last owner.
	DeleteMember(ctx context.Context, orgID OrganizationID, by UserID, id MemberID) error
}

type MemberFilter struct {
	ID     *MemberID `json:"id"`
	UserID *UserID   `json:"userId"`
	Role   *Role     `json:"role"`

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type MemberUpdate struct {
	Role *Role `json:"role"`
}
