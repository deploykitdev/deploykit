package deploykit_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestParseKey(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		key := deploykit.NewKey()
		s := key.Encode()
		if !strings.HasPrefix(s, "dkk_") || len(s) != 4+52 {
			t.Fatalf("Encode=%d chars, want dkk_ and 52", len(s))
		}
		got, err := deploykit.ParseKey(s)
		if err != nil {
			t.Fatal(err)
		}
		if got.Encode() != s || got.ID() != key.ID() {
			t.Fatal("parsed key differs")
		}
	})

	// An error never repeats what it was given, which may be a key.
	t.Run("ErrInvalid", func(t *testing.T) {
		valid := deploykit.NewKey().Encode()
		for _, s := range []string{
			"",
			"secretsecret",
			strings.TrimPrefix(valid, "dkk_"),
			valid[:len(valid)-1],
			valid + "A",
			"dkk_" + strings.ToLower(valid[4:]),
			"dks_" + valid[4:],
		} {
			_, err := deploykit.ParseKey(s)
			if err == nil {
				t.Fatalf("ParseKey accepted %q", s)
			}
			if s != "" && strings.Contains(err.Error(), s) {
				t.Fatalf("error %q repeats its input", err)
			}
		}
	})
}

func TestKey_ID(t *testing.T) {
	t.Parallel()

	a, b := deploykit.NewKey(), deploykit.NewKey()
	if len(a.ID()) != 16 || strings.Trim(a.ID(), "0123456789abcdef") != "" {
		t.Fatalf("ID=%q, want 16 hex digits", a.ID())
	}
	if a.ID() == b.ID() {
		t.Fatal("two keys share an ID")
	}
}

func TestKey_NeverPrinted(t *testing.T) {
	t.Parallel()

	key := deploykit.NewKey()
	secret := strings.TrimPrefix(key.Encode(), "dkk_")

	var log bytes.Buffer
	slog.New(slog.NewTextHandler(&log, nil)).Info("key", "key", key, "ring", deploykit.Keyring{Current: key})
	for _, out := range []string{fmt.Sprint(key), fmt.Sprintf("%v %+v %s %#v", key, key, key, key), log.String()} {
		if strings.Contains(out, secret) {
			t.Fatalf("%q holds the secret", out)
		}
	}
	if !strings.Contains(log.String(), "key="+key.ID()) {
		t.Fatalf("log %q doesn't name the key's ID", log.String())
	}
}

func TestKey_Derive(t *testing.T) {
	t.Parallel()

	a, b := deploykit.NewKey(), deploykit.NewKey()
	if got := a.Derive("file URL"); len(got) != 32 {
		t.Fatalf("len=%d, want 32", len(got))
	}
	if !bytes.Equal(a.Derive("file URL"), a.Derive("file URL")) {
		t.Fatal("Derive isn't stable")
	}
	if bytes.Equal(a.Derive("file URL"), a.Derive("secrets")) {
		t.Fatal("two purposes share a key")
	}
	if bytes.Equal(a.Derive("file URL"), b.Derive("file URL")) {
		t.Fatal("two keys derive the same key")
	}
	// The ID is public, so no derived key may start with it, whatever
	// the purpose is called.
	id := a.ID()
	for _, purpose := range []string{"", "key ID", "ID", "file URL"} {
		if strings.HasPrefix(fmt.Sprintf("%x", a.Derive(purpose)), id) {
			t.Fatalf("Derive(%q) starts with the key's ID", purpose)
		}
	}
}

func TestKeyring(t *testing.T) {
	t.Parallel()

	cur, prev := deploykit.NewKey(), deploykit.NewKey()
	ring := deploykit.Keyring{Current: cur, Previous: []deploykit.Key{prev}}

	derived := ring.Derive("file URL")
	if len(derived) != 2 || !bytes.Equal(derived[0], cur.Derive("file URL")) || !bytes.Equal(derived[1], prev.Derive("file URL")) {
		t.Fatal("Derive doesn't list the current key first")
	}
	if ids := ring.IDs(); len(ids) != 2 || ids[0] != cur.ID() || ids[1] != prev.ID() {
		t.Fatalf("IDs=%v, want current then previous", ids)
	}
}
