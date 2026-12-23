package deploykit_test

import (
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestUser_Validate(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		u := &deploykit.User{Name: "Jo", Email: "jo@example.com"}
		if err := u.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	nameRequired := fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."}
	emailRequired := fieldWant{Field: "email", Code: deploykit.FieldRequired, Message: "Enter an email address."}
	emailInvalid := fieldWant{Field: "email", Code: deploykit.FieldInvalid, Message: "Enter an email address, like you@company.com."}
	for _, tt := range []struct {
		name string
		user deploykit.User
		want []fieldWant
	}{
		{"ErrNameRequired", deploykit.User{Email: "jo@example.com"}, []fieldWant{nameRequired}},
		{"ErrNameTooLong", deploykit.User{Name: strings.Repeat("é", deploykit.MaxUserNameLen+1), Email: "jo@example.com"}, []fieldWant{{Field: "name", Code: deploykit.FieldTooLong, Message: "Use at most 100 characters."}}},
		{"ErrEmailRequired", deploykit.User{Name: "Jo"}, []fieldWant{emailRequired}},
		{"ErrEmailTooLong", deploykit.User{Name: "Jo", Email: strings.Repeat("a", deploykit.MaxUserEmailLen-len("@example.com")+1) + "@example.com"}, []fieldWant{{Field: "email", Code: deploykit.FieldTooLong, Message: "Use a shorter email address."}}},
		{"ErrEmailNoAt", deploykit.User{Name: "Jo", Email: "jo.example.com"}, []fieldWant{emailInvalid}},
		{"ErrAll", deploykit.User{}, []fieldWant{nameRequired, emailRequired}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mustFields(t, tt.user.Validate(), deploykit.EINVALID, tt.want...)
		})
	}
}
