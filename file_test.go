package deploykit_test

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestValidateFileKey(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		key  string
		want string
	}{
		{"avatar.png", ""},
		{"avatars/user_01m9v8b92xepwrsf3x16q26sv7/q2lwca6s.png", ""},
		{"Avatar.png", "File key invalid."},
		{"org_01jf8x2m7q4w9t3k6v0r5n8b2c/backups/a-b_c.tar.gz", ""},
		{strings.Repeat("a", deploykit.MaxFileKeyLen), ""},
		{"", "File key required."},
		{strings.Repeat("a", deploykit.MaxFileKeyLen+1), "File key too long."},
		{"/avatar.png", "File key invalid."},
		{"avatars/", "File key invalid."},
		{"avatars//a.png", "File key invalid."},
		{"..", "File key invalid."},
		{"avatars/../passwords", "File key invalid."},
		{"./a.png", "File key invalid."},
		{`avatars\a.png`, "File key invalid."},
		{"a b.png", "File key invalid."},
		{"a?b", "File key invalid."},
		{"a%2Fb", "File key invalid."},
		{"café.png", "File key invalid."},
	} {
		err := deploykit.ValidateFileKey(tt.key)
		if tt.want == "" {
			if err != nil {
				t.Errorf("ValidateFileKey(%q)=%v, want nil", tt.key, err)
			}
			continue
		}
		if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != tt.want {
			t.Errorf("ValidateFileKey(%q)=%v, want EINVALID %q", tt.key, err, tt.want)
		}
	}
}

func TestFileInfo_Validate(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		info deploykit.FileInfo
		want string
	}{
		{deploykit.FileInfo{ContentType: "image/png", Size: 10}, ""},
		{deploykit.FileInfo{ContentType: "text/plain; charset=utf-8"}, ""},
		{deploykit.FileInfo{}, ""},
		{deploykit.FileInfo{Size: -1}, "File size invalid."},
		{deploykit.FileInfo{ContentType: "not a type"}, "Content type invalid."},
		{deploykit.FileInfo{ContentType: "png"}, "Content type invalid."},
		{deploykit.FileInfo{ContentType: "image/"}, "Content type invalid."},
		{deploykit.FileInfo{ContentType: "image/png\r\n"}, "Content type invalid."},
		{deploykit.FileInfo{ContentType: " image/png"}, "Content type invalid."},
		{deploykit.FileInfo{ContentType: "image/png\x00"}, "Content type invalid."},
		{deploykit.FileInfo{ContentType: "image/" + strings.Repeat("a", 250)}, "Content type too long."},
	} {
		err := tt.info.Validate()
		if tt.want == "" {
			if err != nil {
				t.Errorf("%+v: Validate()=%v, want nil", tt.info, err)
			}
			continue
		}
		if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != tt.want {
			t.Errorf("%+v: Validate()=%v, want EINVALID %q", tt.info, err, tt.want)
		}
	}
}

func TestFileURLSigner(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	newSigner := func(t *testing.T, keys ...[]byte) *deploykit.FileURLSigner {
		t.Helper()
		s, err := deploykit.NewFileURLSigner(keys...)
		if err != nil {
			t.Fatal(err)
		}
		s.Now = func() time.Time { return now }
		return s
	}
	sign := func(t *testing.T, s *deploykit.FileURLSigner, path string, ttl time.Duration) (string, url.Values) {
		t.Helper()
		signed, err := s.Sign(path, ttl)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(signed)
		if err != nil {
			t.Fatal(err)
		}
		return u.Path, u.Query()
	}
	verify := func(s *deploykit.FileURLSigner, path string, query url.Values) error {
		_, err := s.Verify(path, query)
		return err
	}
	key := bytes.Repeat([]byte{1}, deploykit.MinFileURLKeyLen)
	const path = "/storage/private/a.png"

	t.Run("OK", func(t *testing.T) {
		s := newSigner(t, key)
		signed, err := s.Sign(path, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(signed, path+"?expires=") {
			t.Fatalf("Sign=%q, want %q with a query", signed, path)
		}
		p, q := sign(t, s, path, time.Hour)
		expires, err := s.Verify(p, q)
		if err != nil {
			t.Fatal(err)
		}
		if want := now.Add(time.Hour); !expires.Equal(want) {
			t.Fatalf("expires=%v, want %v", expires, want)
		}
		now := now.Add(time.Hour - time.Second)
		s.Now = func() time.Time { return now }
		if err := verify(s, p, q); err != nil {
			t.Fatalf("a second before expiry: %v", err)
		}
	})

	t.Run("ErrExpired", func(t *testing.T) {
		s := newSigner(t, key)
		p, q := sign(t, s, path, time.Hour)
		later := now.Add(time.Hour)
		s.Now = func() time.Time { return later }
		if err := verify(s, p, q); deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "Link expired." {
			t.Fatalf("Verify=%v, want EFORBIDDEN Link expired.", err)
		}
	})

	t.Run("ErrTampered", func(t *testing.T) {
		s := newSigner(t, key)
		p, q := sign(t, s, path, time.Hour)

		for name, try := range map[string]func() error{
			"OtherPath": func() error { return verify(s, "/storage/private/b.png", q) },
			"LaterExpiry": func() error {
				q := url.Values{"expires": {"9999999999"}, "signature": q["signature"]}
				return verify(s, p, q)
			},
			"NoSignature": func() error { return verify(s, p, url.Values{"expires": q["expires"]}) },
			"NoQuery":     func() error { return verify(s, p, nil) },
			"OtherKey":    func() error { return verify(newSigner(t, bytes.Repeat([]byte{2}, 32)), p, q) },
		} {
			if err := try(); deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "Link invalid." {
				t.Errorf("%s: Verify=%v, want EFORBIDDEN Link invalid.", name, err)
			}
		}
	})

	t.Run("PreviousKey", func(t *testing.T) {
		oldKey, newKey := key, bytes.Repeat([]byte{2}, deploykit.MinFileURLKeyLen)
		oldP, oldQ := sign(t, newSigner(t, oldKey), path, time.Hour)

		s := newSigner(t, newKey, oldKey)
		if err := verify(s, oldP, oldQ); err != nil {
			t.Fatalf("old link: %v", err)
		}
		p, q := sign(t, s, path, time.Hour)
		if err := verify(newSigner(t, newKey), p, q); err != nil {
			t.Fatalf("new link isn't signed with the new key: %v", err)
		}
		if err := verify(newSigner(t, newKey), oldP, oldQ); deploykit.ErrorCode(err) != deploykit.EFORBIDDEN {
			t.Fatalf("old link without the old key: Verify=%v, want EFORBIDDEN", err)
		}
	})

	t.Run("ErrTTL", func(t *testing.T) {
		s := newSigner(t, key)
		for _, ttl := range []time.Duration{0, -time.Second, deploykit.MaxFileURLTTL + time.Second} {
			if _, err := s.Sign(path, ttl); deploykit.ErrorCode(err) != deploykit.EINVALID {
				t.Fatalf("Sign(%v)=%v, want EINVALID", ttl, err)
			}
		}
	})

	t.Run("ErrTooLong", func(t *testing.T) {
		s := newSigner(t, key)
		if p, q := sign(t, s, path, deploykit.MaxFileURLTTL); verify(s, p, q) != nil {
			t.Fatal("a link for MaxFileURLTTL doesn't verify")
		}
		ahead := newSigner(t, key)
		ahead.Now = func() time.Time { return now.Add(time.Hour) }
		p, q := sign(t, ahead, path, deploykit.MaxFileURLTTL)
		if err := verify(s, p, q); deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "Link invalid." {
			t.Fatalf("Verify=%v, want EFORBIDDEN Link invalid.", err)
		}
	})

	t.Run("ErrKeys", func(t *testing.T) {
		if _, err := deploykit.NewFileURLSigner(); err == nil {
			t.Fatal("NewFileURLSigner accepted no key")
		}
		if _, err := deploykit.NewFileURLSigner(key, make([]byte, deploykit.MinFileURLKeyLen-1)); err == nil {
			t.Fatal("NewFileURLSigner accepted a short key")
		}
	})
}
