package deploykit_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestErrorf(t *testing.T) {
	t.Parallel()

	t.Run("NoParams", func(t *testing.T) {
		e := deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
		if e.Code != deploykit.ENOTFOUND || e.Params != nil {
			t.Fatalf("Errorf=%q %v, want %q nil", e.Code, e.Params, deploykit.ENOTFOUND)
		}
		if got, want := e.Message(), "Server not found."; got != want {
			t.Fatalf("Message()=%q, want %q", got, want)
		}
	})

	t.Run("TwoParams", func(t *testing.T) {
		e := deploykit.Errorf(deploykit.EINVALID, "Use a port from {min} to {max}.", deploykit.Params{"min": 1}, deploykit.Params{"max": 65535})
		if got, want := e.Params, (deploykit.Params{"min": 1, "max": 65535}); !reflect.DeepEqual(got, want) {
			t.Fatalf("Params=%v, want %v", got, want)
		}
		if got, want := e.Message(), "Use a port from 1 to 65535."; got != want {
			t.Fatalf("Message()=%q, want %q", got, want)
		}
	})
}

func TestError_Error(t *testing.T) {
	t.Parallel()

	t.Run("NoFields", func(t *testing.T) {
		err := deploykit.Errorf(deploykit.ENOTFOUND, "Server {name} not found.", deploykit.Params{"name": deploykit.Verbatim("web-1")})
		if got, want := err.Error(), "deploykit error: code=not_found message=Server web-1 not found."; got != want {
			t.Fatalf("Error()=%q, want %q", got, want)
		}
	})

	t.Run("Fields", func(t *testing.T) {
		err := (&deploykit.User{}).Validate()
		if got, want := err.Error(), "deploykit error: code=invalid message=Check the fields below. name: Enter a name. email: Enter an email address."; got != want {
			t.Fatalf("Error()=%q, want %q", got, want)
		}
	})
}

func TestErrorMessage(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{name: "Nil", err: nil, want: ""},
		{name: "Error", err: fmt.Errorf("find: %w", deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")), want: "Server not found."},
		{name: "Internal", err: errors.New("disk on fire"), want: "Internal error."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := deploykit.ErrorMessage(tt.err); got != tt.want {
				t.Fatalf("ErrorMessage()=%q, want %q", got, tt.want)
			}
		})
	}
}

func TestErrorFields(t *testing.T) {
	t.Parallel()

	t.Run("Wrapped", func(t *testing.T) {
		err := fmt.Errorf("create user: %w", (&deploykit.User{Name: "Jo"}).Validate())
		mustFields(t, err, deploykit.EINVALID, fieldWant{Field: "email", Code: deploykit.FieldRequired, Message: "Enter an email address."})
	})

	for _, tt := range []struct {
		name string
		err  error
	}{
		{name: "Nil", err: nil},
		{name: "NoFields", err: deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")},
		{name: "Internal", err: errors.New("disk on fire")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if fields := deploykit.ErrorFields(tt.err); fields != nil {
				t.Fatalf("ErrorFields()=%v, want nil", fields)
			}
		})
	}
}

func TestTaken(t *testing.T) {
	t.Parallel()

	err := deploykit.Taken("email", "This email address already has an account.")
	if got, want := err.Message(), "This email address already has an account."; got != want {
		t.Fatalf("Message()=%q, want %q", got, want)
	}
	mustFields(t, err, deploykit.ECONFLICT, fieldWant{Field: "email", Code: deploykit.FieldTaken, Message: "This email address already has an account."})
}
