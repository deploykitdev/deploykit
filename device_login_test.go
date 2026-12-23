package deploykit_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestDeviceLogin_Validate(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"deployctl on jos-macbook": "",
		"deployctl on Zoë’s Mac":   "",
		"":                         deploykit.FieldRequired,
		strings.Repeat("é", 100):   "",
		strings.Repeat("é", 101):   deploykit.FieldTooLong,
		"laptop\x1b[2J":            deploykit.FieldInvalid,
		"laptop\nApprove me":       deploykit.FieldInvalid,
		"laptop \u202egnp":         deploykit.FieldInvalid,
	} {
		var got string
		if fields := deploykit.ErrorFields((&deploykit.DeviceLogin{Name: name}).Validate()); len(fields) > 0 {
			got = fields[0].Code
		}
		if got != want {
			t.Errorf("%q: code=%q, want %q", name, got, want)
		}
	}
}

func TestNewDeviceCode(t *testing.T) {
	t.Parallel()

	shape := regexp.MustCompile(`^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$`)
	seen := map[string]bool{}
	for range 1000 {
		code := deploykit.NewDeviceCode()
		if !shape.MatchString(code) {
			t.Fatalf("code=%q", code)
		}
		seen[code] = true
	}
	if len(seen) < 999 {
		t.Fatalf("%d different codes of 1000", len(seen))
	}
}

func TestHashDeviceCode(t *testing.T) {
	t.Parallel()

	want, ok := deploykit.HashDeviceCode("WDJB-MJHT")
	if !ok {
		t.Fatal("a code was refused")
	}
	for _, typed := range []string{"wdjbmjht", " WDJB MJHT\n", "wdjb-mjht"} {
		if got, ok := deploykit.HashDeviceCode(typed); !ok || got != want {
			t.Errorf("%q isn't read as WDJB-MJHT", typed)
		}
	}
	for _, typed := range []string{"", "WDJB", "WDJB-MJHTX", strings.Repeat("B", 5000)} {
		if _, ok := deploykit.HashDeviceCode(typed); ok {
			t.Errorf("%.20q was read as a code", typed)
		}
	}
}
