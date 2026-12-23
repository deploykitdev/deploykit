package deploykit_test

import (
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestMember_Validate(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		g := &deploykit.IDGenerator{}
		m := &deploykit.Member{
			OrganizationID: deploykit.NewID[deploykit.Organization](g, time.Now()),
			UserID:         deploykit.NewID[deploykit.User](g, time.Now()),
			Role:           deploykit.RoleMember,
		}
		if err := m.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrAll", func(t *testing.T) {
		mustFields(t, (&deploykit.Member{Role: "guest"}).Validate(), deploykit.EINVALID,
			fieldWant{Field: "organizationId", Code: deploykit.FieldRequired, Message: "Choose an organization."},
			fieldWant{Field: "userId", Code: deploykit.FieldRequired, Message: "Choose a user."},
			fieldWant{Field: "role", Code: deploykit.FieldInvalid, Message: "Choose owner, admin or member."},
		)
	})
}

func TestRole_AtLeast(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		role, min deploykit.Role
		want      bool
	}{
		{deploykit.RoleOwner, deploykit.RoleOwner, true},
		{deploykit.RoleOwner, deploykit.RoleAdmin, true},
		{deploykit.RoleOwner, deploykit.RoleMember, true},
		{deploykit.RoleAdmin, deploykit.RoleOwner, false},
		{deploykit.RoleAdmin, deploykit.RoleAdmin, true},
		{deploykit.RoleAdmin, deploykit.RoleMember, true},
		{deploykit.RoleMember, deploykit.RoleOwner, false},
		{deploykit.RoleMember, deploykit.RoleAdmin, false},
		{deploykit.RoleMember, deploykit.RoleMember, true},
		{"guest", deploykit.RoleMember, false},
		{"guest", "guest", false},
		{"", "", false},
	} {
		t.Run(string(tt.role)+">="+string(tt.min), func(t *testing.T) {
			if got := tt.role.AtLeast(tt.min); got != tt.want {
				t.Fatalf("%q.AtLeast(%q)=%t, want %t", tt.role, tt.min, got, tt.want)
			}
		})
	}
}

func TestCanChangeMember(t *testing.T) {
	t.Parallel()

	g := &deploykit.IDGenerator{}
	org := deploykit.NewID[deploykit.Organization](g, time.Now())
	member := func(role deploykit.Role) *deploykit.Member {
		return &deploykit.Member{ID: deploykit.NewID[deploykit.Member](g, time.Now()), OrganizationID: org, Role: role}
	}
	to := func(role deploykit.Role) deploykit.MemberUpdate { return deploykit.MemberUpdate{Role: &role} }
	owner, admin, plain := member(deploykit.RoleOwner), member(deploykit.RoleAdmin), member(deploykit.RoleMember)
	elsewhere := member(deploykit.RoleMember)
	elsewhere.OrganizationID = deploykit.NewID[deploykit.Organization](g, time.Now())
	ownerElsewhere := member(deploykit.RoleOwner)
	ownerElsewhere.OrganizationID = elsewhere.OrganizationID

	for _, tt := range []struct {
		name          string
		actor, target *deploykit.Member
		upd           deploykit.MemberUpdate
		want          bool
	}{
		{"OtherOrganization", owner, elsewhere, to(deploykit.RoleAdmin), false},
		{"OwnerOfOtherOrganization", ownerElsewhere, plain, to(deploykit.RoleAdmin), false},
		{"MemberChangesMember", plain, member(deploykit.RoleMember), to(deploykit.RoleAdmin), false},
		{"MemberChangesSelf", plain, plain, to(deploykit.RoleAdmin), false},
		{"MemberChangesAdmin", plain, admin, to(deploykit.RoleMember), false},
		{"AdminPromotesMember", admin, plain, to(deploykit.RoleAdmin), true},
		{"AdminDemotesAdmin", admin, member(deploykit.RoleAdmin), to(deploykit.RoleMember), true},
		{"AdminNoChange", admin, plain, deploykit.MemberUpdate{}, true},
		{"AdminMakesOwner", admin, plain, to(deploykit.RoleOwner), false},
		{"AdminChangesOwner", admin, owner, to(deploykit.RoleMember), false},
		{"AdminChangesOwnerNoChange", admin, owner, deploykit.MemberUpdate{}, false},
		{"OwnerPromotesMember", owner, plain, to(deploykit.RoleAdmin), true},
		{"OwnerMakesOwner", owner, admin, to(deploykit.RoleOwner), true},
		{"OwnerDemotesOwner", owner, member(deploykit.RoleOwner), to(deploykit.RoleAdmin), true},
		{"OwnerDemotesSelf", owner, owner, to(deploykit.RoleMember), true}, // the last-owner rule is storage's
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := deploykit.CanChangeMember(tt.actor, tt.target, tt.upd); got != tt.want {
				t.Fatalf("CanChangeMember=%t, want %t", got, tt.want)
			}
		})
	}
}

func TestCanRemoveMember(t *testing.T) {
	t.Parallel()

	g := &deploykit.IDGenerator{}
	org := deploykit.NewID[deploykit.Organization](g, time.Now())
	member := func(role deploykit.Role) *deploykit.Member {
		return &deploykit.Member{ID: deploykit.NewID[deploykit.Member](g, time.Now()), OrganizationID: org, Role: role}
	}
	owner, admin, plain := member(deploykit.RoleOwner), member(deploykit.RoleAdmin), member(deploykit.RoleMember)
	elsewhere := member(deploykit.RoleMember)
	elsewhere.OrganizationID = deploykit.NewID[deploykit.Organization](g, time.Now())

	for _, tt := range []struct {
		name          string
		actor, target *deploykit.Member
		want          bool
	}{
		{"OtherOrganization", owner, elsewhere, false},
		{"MemberLeaves", plain, plain, true},
		{"AdminLeaves", admin, admin, true},
		{"OwnerLeaves", owner, owner, true}, // the last-owner rule is storage's
		{"MemberRemovesMember", plain, member(deploykit.RoleMember), false},
		{"MemberRemovesAdmin", plain, admin, false},
		{"AdminRemovesMember", admin, plain, true},
		{"AdminRemovesAdmin", admin, member(deploykit.RoleAdmin), true},
		{"AdminRemovesOwner", admin, owner, false},
		{"OwnerRemovesMember", owner, plain, true},
		{"OwnerRemovesAdmin", owner, admin, true},
		{"OwnerRemovesOwner", owner, member(deploykit.RoleOwner), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := deploykit.CanRemoveMember(tt.actor, tt.target); got != tt.want {
				t.Fatalf("CanRemoveMember=%t, want %t", got, tt.want)
			}
		})
	}
}
