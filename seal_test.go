package deploykit_test

import (
	"bytes"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestSealer(t *testing.T) {
	t.Parallel()

	old, current := deploykit.NewKey(), deploykit.NewKey()
	additional := []byte("conn_01m9v8b92xe71atb8rm422yxhq")

	t.Run("OK", func(t *testing.T) {
		s := mustSealer(t, deploykit.Keyring{Current: current}, "connection credentials")
		keyID, sealed := s.Seal([]byte("secret"), additional)
		if keyID != current.ID() || keyID != s.CurrentKeyID() {
			t.Fatalf("keyID=%s, want the current key's %s", keyID, current.ID())
		}
		if bytes.Contains(sealed, []byte("secret")) {
			t.Fatal("sealed holds the plaintext")
		}
		got, err := s.Open(keyID, sealed, additional)
		if err != nil || string(got) != "secret" {
			t.Fatalf("Open=%q, %v", got, err)
		}
		if _, again := s.Seal([]byte("secret"), additional); bytes.Equal(again, sealed) {
			t.Fatal("two seals of one plaintext are equal: the nonce isn't random")
		}
	})

	t.Run("PreviousKey", func(t *testing.T) {
		keyID, sealed := mustSealer(t, deploykit.Keyring{Current: old}, "connection credentials").Seal([]byte("secret"), additional)
		s := mustSealer(t, deploykit.Keyring{Current: current, Previous: []deploykit.Key{old}}, "connection credentials")
		if got, err := s.Open(keyID, sealed, additional); err != nil || string(got) != "secret" {
			t.Fatalf("Open=%q, %v", got, err)
		}
	})

	t.Run("ErrRefused", func(t *testing.T) {
		s := mustSealer(t, deploykit.Keyring{Current: current}, "connection credentials")
		keyID, sealed := s.Seal([]byte("secret"), additional)
		tampered := bytes.Clone(sealed)
		tampered[len(tampered)-1] ^= 1
		for name, open := range map[string]func() ([]byte, error){
			"OtherRow":   func() ([]byte, error) { return s.Open(keyID, sealed, []byte("conn_01m9v8b92xe71atb8rm422yxhr")) },
			"Tampered":   func() ([]byte, error) { return s.Open(keyID, tampered, additional) },
			"UnknownKey": func() ([]byte, error) { return s.Open(old.ID(), sealed, additional) },
			"OtherPurpose": func() ([]byte, error) {
				return mustSealer(t, deploykit.Keyring{Current: current}, "file URL").Open(keyID, sealed, additional)
			},
		} {
			if got, err := open(); err == nil {
				t.Errorf("%s: Open=%q, want an error", name, got)
			}
		}
	})

	t.Run("ErrNoKey", func(t *testing.T) {
		if _, err := deploykit.NewSealer(deploykit.Keyring{}, "connection credentials"); err == nil {
			t.Fatal("want an error")
		}
	})
}

func mustSealer(tb testing.TB, keys deploykit.Keyring, purpose string) *deploykit.Sealer {
	tb.Helper()
	s, err := deploykit.NewSealer(keys, purpose)
	if err != nil {
		tb.Fatal(err)
	}
	return s
}
