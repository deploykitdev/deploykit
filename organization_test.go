package deploykit_test

import (
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestOrganization_Validate(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		o := &deploykit.Organization{Name: "Acme", Type: deploykit.OrganizationShared}
		if err := o.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrNameTooLong", func(t *testing.T) {
		o := &deploykit.Organization{Name: strings.Repeat("é", deploykit.MaxOrganizationNameLen+1), Type: deploykit.OrganizationShared}
		mustFields(t, o.Validate(), deploykit.EINVALID, fieldWant{Field: "name", Code: deploykit.FieldTooLong, Message: "Use at most 100 characters."})
	})

	t.Run("ErrAll", func(t *testing.T) {
		o := &deploykit.Organization{Type: "team"}
		mustFields(t, o.Validate(), deploykit.EINVALID,
			fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."},
			fieldWant{Field: "type", Code: deploykit.FieldInvalid, Message: "Choose personal or shared."},
		)
	})
}

func TestCanChangeOrganization(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		role deploykit.Role
		want bool
	}{
		{"Owner", deploykit.RoleOwner, true},
		{"Admin", deploykit.RoleAdmin, true},
		{"Member", deploykit.RoleMember, false},
		{"NoRole", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := deploykit.CanChangeOrganization(&deploykit.Member{Role: tt.role}); got != tt.want {
				t.Fatalf("CanChangeOrganization(%q)=%t, want %t", tt.role, got, tt.want)
			}
		})
	}
}
