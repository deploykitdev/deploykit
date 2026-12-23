package deploykit

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The vectors in testdata/typeid are the TypeID spec's, copied unchanged
// from https://github.com/jetify-com/typeid/tree/main/spec.

func TestTypeID_Valid(t *testing.T) {
	t.Parallel()

	var vectors []struct {
		Name   string `json:"name"`
		TypeID string `json:"typeid"`
		Prefix string `json:"prefix"`
		UUID   string `json:"uuid"`
	}
	mustReadJSON(t, "testdata/typeid/valid.json", &vectors)

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			b, err := hex.DecodeString(strings.ReplaceAll(v.UUID, "-", ""))
			if err != nil {
				t.Fatal(err)
			}
			u := [16]byte(b)

			if got := formatTypeID(v.Prefix, u); got != v.TypeID {
				t.Errorf("format=%q, want %q", got, v.TypeID)
			}
			prefix, got, err := parseTypeID(v.TypeID)
			if err != nil {
				t.Fatal(err)
			}
			if prefix != v.Prefix || got != u {
				t.Errorf("parse=%q %x, want %q %x", prefix, got, v.Prefix, u)
			}
		})
	}
}

func TestTypeID_Invalid(t *testing.T) {
	t.Parallel()

	var vectors []struct {
		Name   string `json:"name"`
		TypeID string `json:"typeid"`
	}
	mustReadJSON(t, "testdata/typeid/invalid.json", &vectors)

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			if prefix, u, err := parseTypeID(v.TypeID); err == nil {
				t.Fatalf("parse(%q)=%q %x, want error", v.TypeID, prefix, u)
			}
		})
	}
}

func mustReadJSON(tb testing.TB, name string, v any) {
	tb.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		tb.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		tb.Fatal(err)
	}
}
