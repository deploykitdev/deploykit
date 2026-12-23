package deploykit_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestInvalid_Required(t *testing.T) {
	t.Parallel()

	t.Run("ErrEmpty", func(t *testing.T) {
		var v deploykit.Invalid
		v.Required("name", "", "Enter a name.")
		mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."})
		mustParams(t, v.Err(), nil)
	})

	t.Run("OK", func(t *testing.T) {
		var v deploykit.Invalid
		v.Required("name", " ", "Enter a name.")
		if err := v.Err(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvalid_MinRunes(t *testing.T) {
	t.Parallel()

	t.Run("ErrTooShort", func(t *testing.T) {
		var v deploykit.Invalid
		v.MinRunes("password", "ab", 3)
		mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "password", Code: deploykit.FieldTooShort, Message: "Use at least 3 characters."})
		mustParams(t, v.Err(), deploykit.Params{"min": 3})
	})

	t.Run("OK", func(t *testing.T) {
		var v deploykit.Invalid
		v.MinRunes("password", "abc", 3)
		v.MinRunes("password", "ééé", 3) // characters, not bytes
		v.MinRunes("password", "", 3)    // empty is Required's to refuse
		if err := v.Err(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvalid_MaxRunes(t *testing.T) {
	t.Parallel()

	t.Run("ErrTooLong", func(t *testing.T) {
		var v deploykit.Invalid
		v.MaxRunes("name", "éééé", 3)
		mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "name", Code: deploykit.FieldTooLong, Message: "Use at most 3 characters."})
		mustParams(t, v.Err(), deploykit.Params{"max": 3})
	})

	t.Run("ErrTooLongOne", func(t *testing.T) {
		var v deploykit.Invalid
		v.MaxRunes("name", "ab", 1)
		mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "name", Code: deploykit.FieldTooLong, Message: "Use at most 1 character."})
	})

	t.Run("OK", func(t *testing.T) {
		var v deploykit.Invalid
		v.MaxRunes("name", "ééé", 3) // 6 bytes, 3 characters
		v.MaxRunes("name", "", 0)
		if err := v.Err(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvalid_MaxBytes(t *testing.T) {
	t.Parallel()

	t.Run("ErrTooLong", func(t *testing.T) {
		var v deploykit.Invalid
		v.MaxBytes("email", "ééé", 5, "Use a shorter email address.")
		mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "email", Code: deploykit.FieldTooLong, Message: "Use a shorter email address."})
		mustParams(t, v.Err(), nil)
	})

	t.Run("OK", func(t *testing.T) {
		var v deploykit.Invalid
		v.MaxBytes("email", "ééé", 6, "Use a shorter email address.")
		v.MaxBytes("email", "", 0, "Use a shorter email address.")
		if err := v.Err(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvalid_Email(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, email string }{
		{name: "ErrNoAt", email: "jo"},
		{name: "ErrNoLocalPart", email: "@example.com"},
		{name: "ErrNoDomain", email: "jo@"},
		{name: "ErrSpace", email: "jo @example.com"},
		{name: "ErrNewline", email: "jo@example.com\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var v deploykit.Invalid
			v.Email("email", tt.email, "Enter an email address.")
			mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "email", Code: deploykit.FieldInvalid, Message: "Enter an email address."})
			mustParams(t, v.Err(), nil)
		})
	}

	t.Run("OK", func(t *testing.T) {
		var v deploykit.Invalid
		v.Email("email", "jo@example.com", "Enter an email address.")
		v.Email("email", "a@b@c", "Enter an email address.")
		v.Email("email", "", "Enter an email address.")
		if err := v.Err(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvalid_Add(t *testing.T) {
	t.Parallel()

	var v deploykit.Invalid
	v.Add("port", deploykit.FieldInvalid, "Use a port from {min} to {max}.", deploykit.Params{"min": 1}, deploykit.Params{"max": 65535})
	mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "port", Code: deploykit.FieldInvalid, Message: "Use a port from 1 to 65535."})
	mustParams(t, v.Err(), deploykit.Params{"min": 1, "max": 65535})
}

func TestInvalid_Order(t *testing.T) {
	t.Parallel()

	var v deploykit.Invalid
	v.Required("name", "", "Enter a name.")
	v.Email("email", "jo", "Enter an email address.")
	v.MaxBytes("email", "jo", 1, "Use a shorter email address.")
	v.Add("name", deploykit.FieldInvalid, "Use letters.")
	mustFields(t, v.Err(), deploykit.EINVALID,
		fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."},
		fieldWant{Field: "email", Code: deploykit.FieldInvalid, Message: "Enter an email address."},
		fieldWant{Field: "email", Code: deploykit.FieldTooLong, Message: "Use a shorter email address."},
		fieldWant{Field: "name", Code: deploykit.FieldInvalid, Message: "Use letters."},
	)
}

func TestInvalid_Merge(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		var v deploykit.Invalid
		v.Required("name", "", "Enter a name.")
		v.Merge((&deploykit.User{Name: "Jo"}).Validate())
		v.Merge(nil)
		mustFields(t, v.Err(), deploykit.EINVALID,
			fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."},
			fieldWant{Field: "email", Code: deploykit.FieldRequired, Message: "Enter an email address."},
		)
	})

	t.Run("Wrapped", func(t *testing.T) {
		var v deploykit.Invalid
		v.Merge(fmt.Errorf("validate: %w", (&deploykit.User{Email: "jo@example.com"}).Validate()))
		mustFields(t, v.Err(), deploykit.EINVALID, fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."})
	})

	t.Run("OtherError", func(t *testing.T) {
		notFound := deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
		var v deploykit.Invalid
		v.Required("name", "", "Enter a name.")
		v.Merge(notFound)
		v.Merge(errors.New("disk on fire"))
		v.Merge(deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
		if err := v.Err(); err != notFound {
			t.Fatalf("Err()=%v, want %v", err, notFound)
		}
	})

	t.Run("InvalidWithoutFields", func(t *testing.T) {
		invalid := deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body.")
		var v deploykit.Invalid
		v.Merge(invalid)
		if err := v.Err(); err != invalid {
			t.Fatalf("Err()=%v, want %v", err, invalid)
		}
	})
}

func TestInvalid_Err(t *testing.T) {
	t.Parallel()

	t.Run("Empty", func(t *testing.T) {
		var v deploykit.Invalid
		if err := v.Err(); err != nil {
			t.Fatalf("Err()=%v, want nil", err)
		}
	})

	t.Run("Message", func(t *testing.T) {
		var v deploykit.Invalid
		v.Required("name", "", "Enter a name.")
		if got, want := deploykit.ErrorMessage(v.Err()), "Check the fields below."; got != want {
			t.Fatalf("message=%q, want %q", got, want)
		}
	})

	t.Run("Snapshot", func(t *testing.T) {
		var v deploykit.Invalid
		v.Required("name", "", "Enter a name.")
		err := v.Err()
		v.Required("email", "", "Enter an email address.")
		if n := len(deploykit.ErrorFields(err)); n != 1 {
			t.Fatalf("len(fields)=%d, want 1", n)
		}
	})
}

type fieldWant struct {
	Field, Code, Message string
}

func mustFields(tb testing.TB, err error, code string, want ...fieldWant) {
	tb.Helper()
	if got := deploykit.ErrorCode(err); got != code {
		tb.Fatalf("code=%q, want %q (err=%v)", got, code, err)
	}
	var got []fieldWant
	for _, f := range deploykit.ErrorFields(err) {
		got = append(got, fieldWant{Field: f.Field, Code: f.Code, Message: f.Message()})
	}
	if !reflect.DeepEqual(got, want) {
		tb.Fatalf("fields=%+v, want %+v", got, want)
	}
}

func mustParams(tb testing.TB, err error, want deploykit.Params) {
	tb.Helper()
	fields := deploykit.ErrorFields(err)
	if len(fields) != 1 {
		tb.Fatalf("len(fields)=%d, want 1", len(fields))
	}
	if got := fields[0].Params; !reflect.DeepEqual(got, want) {
		tb.Fatalf("params=%v, want %v", got, want)
	}
}
