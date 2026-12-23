package deploykit

import (
	"context"
	"time"
)

// MaxOrganizationNameLen is the longest name an organization can have, in
// characters.
const MaxOrganizationNameLen = 100

type Organization struct {
	ID   OrganizationID   `json:"id"`
	Name string           `json:"name"`
	Type OrganizationType `json:"type"`

	// PersonalUserID is the user a personal organization belongs to, who
	// stays its owner, and zero for a shared one.
	PersonalUserID UserID `json:"personalUserId,omitzero"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (Organization) IDPrefix() string { return "org" }

type OrganizationID = ID[Organization]

func (o *Organization) Validate() error {
	var v Invalid
	v.Required("name", o.Name, "Enter a name.")
	v.MaxRunes("name", o.Name, MaxOrganizationNameLen)
	if !o.Type.Valid() {
		v.Add("type", FieldInvalid, "Choose personal or shared.")
	}
	return v.Err()
}

type OrganizationType string

const (
	OrganizationPersonal OrganizationType = "personal"

	OrganizationShared OrganizationType = "shared"
)

func (t OrganizationType) Valid() bool {
	switch t {
	case OrganizationPersonal, OrganizationShared:
		return true
	}
	return false
}

func CanChangeOrganization(actor *Member) bool {
	return actor.Role.AtLeast(RoleAdmin)
}

type OrganizationService interface {
	// FindOrganizationByID retrieves an organization by ID.
	// Returns ENOTFOUND if the organization does not exist.
	FindOrganizationByID(ctx context.Context, id OrganizationID) (*Organization, error)

	// FindOrganizations retrieves the organizations a user is a member
	// of that match filter, oldest first. Also returns the total count of
	// matching organizations, which may differ from the number returned
	// if filter.Limit is set. The zero userID matches none.
	FindOrganizations(ctx context.Context, userID UserID, filter OrganizationFilter) ([]*Organization, int, error)

	// CreateOrganization creates a new organization, sets org.ID,
	// timestamps and PersonalUserID, and makes owner its owner, in one
	// transaction. A personal organization belongs to owner. The name is
	// trimmed of surrounding space first. Returns ENOTFOUND if the owner
	// does not exist, and ECONFLICT for a personal organization if the
	// owner has one already.
	CreateOrganization(ctx context.Context, org *Organization, owner UserID) error

	// UpdateOrganization updates an organization. Returns the
	// organization's new state even if an error occurs. Returns
	// ENOTFOUND if the organization does not exist.
	UpdateOrganization(ctx context.Context, id OrganizationID, upd OrganizationUpdate) (*Organization, error)

	// DeleteOrganization permanently deletes an organization and its
	// members and connections. Returns ENOTFOUND if the organization does
	// not exist, EFORBIDDEN if it is personal, and ECONFLICT while it has
	// servers, which a provider may still bill for.
	DeleteOrganization(ctx context.Context, id OrganizationID) error
}

type OrganizationFilter struct {
	ID   *OrganizationID   `json:"id"`
	Type *OrganizationType `json:"type"`

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type OrganizationUpdate struct {
	Name *string `json:"name"`
}
