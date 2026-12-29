package argon2_test

import (
	"regexp"
	"testing"

	"github.com/deploykitdev/deploykit/argon2"
)

func newHasher() *argon2.Hasher {
	return &argon2.Hasher{Memory: 64, Time: 1, Threads: 1}
}

func TestHasher(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		h := newHasher()
		hash, err := h.Hash("correct horse battery staple")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := h.Verify(hash, "correct horse battery staple"); err != nil || !ok {
			t.Fatalf("Verify(right password)=%v, %v; want true", ok, err)
		}
		if ok, err := h.Verify(hash, "correct horse battery stapler"); err != nil || ok {
			t.Fatalf("Verify(wrong password)=%v, %v; want false", ok, err)
		}
	})

	t.Run("Format", func(t *testing.T) {
		hash, err := newHasher().Hash("correct horse battery staple")
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^\$argon2id\$v=19\$m=64,t=1,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`).MatchString(hash) {
			t.Fatalf("hash=%q, want the PHC argon2id format", hash)
		}
	})

	t.Run("SaltedEachTime", func(t *testing.T) {
		h := newHasher()
		a, _ := h.Hash("same password")
		b, _ := h.Hash("same password")
		if a == b {
			t.Fatal("two hashes of one password are equal, want different salts")
		}
	})

	t.Run("CostFromHash", func(t *testing.T) {
		hash, err := newHasher().Hash("correct horse battery staple")
		if err != nil {
			t.Fatal(err)
		}
		dearer := &argon2.Hasher{Memory: 128, Time: 2, Threads: 2}
		if ok, err := dearer.Verify(hash, "correct horse battery staple"); err != nil || !ok {
			t.Fatalf("Verify with another cost=%v, %v; want true", ok, err)
		}
	})

	// Hashes from argon2-cffi, which wraps the reference C implementation
	// (argon2.low_level.hash_secret with type ID), one at the default cost.
	t.Run("ReferenceVectors", func(t *testing.T) {
		for _, v := range []struct{ hash, password string }{
			{"$argon2id$v=19$m=65536,t=2,p=4$c29tZXNhbHQ$F1jG2CV3/Nr+yRuIsPKw0J9r4s7cJHBU", "password"},
			{"$argon2id$v=19$m=19456,t=2,p=1$MDEyMzQ1Njc4OWFiY2RlZg$gy5SuVm5Z7Vw7keB9se9p87QGcomaseB/S2U1OhTsM0", "correct horse battery staple"},
		} {
			if ok, err := newHasher().Verify(v.hash, v.password); err != nil || !ok {
				t.Fatalf("Verify(%q)=%v, %v; want true", v.hash, ok, err)
			}
		}
	})

	for _, tt := range []struct{ name, hash string }{
		{"ErrNotArgon2", "$2a$10$abcdefghijklmnopqrstuuabcdefghijklmnopqrstuvwxyz01234"},
		{"ErrArgon2i", "$argon2i$v=19$m=64,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrVersion", "$argon2id$v=16$m=64,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrZeroMemory", "$argon2id$v=19$m=0,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrMemoryJustOverCap", "$argon2id$v=19$m=1048577,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrZeroTime", "$argon2id$v=19$m=64,t=0,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrZeroThreads", "$argon2id$v=19$m=64,t=1,p=0$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrNoKey", "$argon2id$v=19$m=64,t=1,p=1$c29tZXNhbHQ$"},
		{"ErrSalt", "$argon2id$v=19$m=64,t=1,p=1$not*base64$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8"},
		{"ErrEmpty", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := newHasher().Verify(tt.hash, "password"); err == nil {
				t.Fatalf("Verify(%q) succeeded, want error", tt.hash)
			}
		})
	}
}
