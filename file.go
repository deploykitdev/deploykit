package deploykit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MaxFileKeyLen is the longest key a file can have, in bytes. Every
// backend takes it: S3 allows 1024.
const MaxFileKeyLen = 512

// Whether its files are public or
// private belongs to the store, chosen when it is built, not to each file:
// a program builds one store of each.
//
// A key starts with the ID of the organization that owns the file, when
// one does, so its storage can be counted per organization.
type FileStorage interface {
	// Put stores the info.Size bytes of r under key, replacing any file
	// already there. An empty info.ContentType is stored as
	// application/octet-stream. Returns EINVALID if the key or info is
	// invalid, if the file is larger than the store accepts, or if r holds
	// more or fewer than info.Size bytes; nothing is stored then.
	Put(ctx context.Context, key string, r io.Reader, info FileInfo) error

	// Open returns the file under key and its info. The caller closes it.
	// Returns ENOTFOUND if there is none, and EINVALID for an invalid key.
	Open(ctx context.Context, key string) (io.ReadCloser, FileInfo, error)

	// Delete removes the file under key. A missing file is not an error.
	// Returns EINVALID for an invalid key.
	Delete(ctx context.Context, key string) error

	// URL returns where a browser can fetch the file under key. It doesn't
	// check that the file exists. A public store's URLs never expire and
	// ignore ttl. A private store's are signed and work for ttl, which
	// must be positive and at most MaxFileURLTTL. Returns EINVALID for an
	// invalid key or ttl.
	URL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

type FileInfo struct {
	ContentType string // a MIME type, such as image/png
	Size        int64  // in bytes
}

// An empty ContentType is valid: stores default it.
func (info *FileInfo) Validate() error {
	if info.Size < 0 {
		return Errorf(EINVALID, "File size invalid.")
	}
	if info.ContentType != "" {
		if len(info.ContentType) > 255 {
			return Errorf(EINVALID, "Content type too long.")
		}
		// ParseMediaType takes a bare token, and trims surrounding space
		// and line breaks, which must not reach a response header.
		mediaType, _, err := mime.ParseMediaType(info.ContentType)
		typ, subtype, ok := strings.Cut(mediaType, "/")
		if err != nil || !ok || typ == "" || subtype == "" || strings.TrimSpace(info.ContentType) != info.ContentType || strings.ContainsFunc(info.ContentType, isControl) {
			return Errorf(EINVALID, "Content type invalid.")
		}
	}
	return nil
}

// ValidateFileKey returns an error if key can't name a file. A key is one
// or more segments joined by "/", of lowercase ASCII letters, digits, ".",
// "_" and "-", none of them "." or "..". So a key is safe as a path on any
// disk, case-insensitive ones included, and in a URL without escaping,
// and can't climb out of a directory. Lowercase random parts, such as
// rand.Text's, before using them in one.
func ValidateFileKey(key string) error {
	if key == "" {
		return Errorf(EINVALID, "File key required.")
	}
	if len(key) > MaxFileKeyLen {
		return Errorf(EINVALID, "File key too long.")
	}
	for segment := range strings.SplitSeq(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return Errorf(EINVALID, "File key invalid.")
		}
		for _, c := range []byte(segment) {
			if !isFileKeyByte(c) {
				return Errorf(EINVALID, "File key invalid.")
			}
		}
	}
	return nil
}

func isFileKeyByte(c byte) bool {
	return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '.' || c == '_' || c == '-'
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f
}

// MinFileURLKeyLen is the fewest bytes a FileURLSigner's key can have.
const MinFileURLKeyLen = 32

// MaxFileURLTTL is the longest a signed file URL works. S3 allows the same.
const MaxFileURLTTL = 7 * 24 * time.Hour

// FileURLSigner signs URLs to private files that deploykit serves itself,
// and checks them when they come back. It is for stores without signing
// of their own, such as files kept on disk or in the database: the store
// signs in URL, and the transport that serves the file verifies. S3 and
// the like presign URLs themselves.
//
// A signed URL is the path with ?expires=<unix seconds>&signature=<HMAC>.
type FileURLSigner struct {
	keys [][]byte // keys[0] signs; every key verifies

	// Now returns the current time. Defaults to time.Now.
	Now func() time.Time
}

// NewFileURLSigner returns a signer that signs with keys[0] and verifies
// with any of keys, so URLs signed before a key changed keep working
// while the old key is listed. Each key must be at least MinFileURLKeyLen
// random bytes, and the store and the transport must share them; from a
// Keyring, they are its Derive("file URL").
func NewFileURLSigner(keys ...[]byte) (*FileURLSigner, error) {
	if len(keys) == 0 {
		return nil, errors.New("file URL key required")
	}
	s := &FileURLSigner{Now: time.Now}
	for _, key := range keys {
		if len(key) < MinFileURLKeyLen {
			return nil, errors.New("file URL key too short")
		}
		s.keys = append(s.keys, bytes.Clone(key))
	}
	return s, nil
}

// Sign returns path, which must have no query, signed to work for ttl.
// Returns EINVALID unless ttl is positive and at most MaxFileURLTTL.
func (s *FileURLSigner) Sign(path string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		return "", Errorf(EINVALID, "Link lifetime must be positive.")
	}
	if ttl > MaxFileURLTTL {
		return "", Errorf(EINVALID, "Link lifetime must be at most a week.")
	}
	expires := strconv.FormatInt(s.Now().Add(ttl).Unix(), 10)
	return path + "?expires=" + expires + "&signature=" + signFileURL(s.keys[0], path, expires), nil
}

// Verify checks that query signs path with one of the signer's keys and
// hasn't expired, and returns when it does. Returns EFORBIDDEN if it
// doesn't, or has. A URL that would work for longer than MaxFileURLTTL is
// invalid, so no key outlives its replacement by more than that, whatever
// signed with it.
func (s *FileURLSigner) Verify(path string, query url.Values) (expires time.Time, err error) {
	at, signature := query.Get("expires"), []byte(query.Get("signature"))
	if !slices.ContainsFunc(s.keys, func(key []byte) bool {
		return hmac.Equal(signature, []byte(signFileURL(key, path, at)))
	}) {
		return time.Time{}, Errorf(EFORBIDDEN, "Link invalid.")
	}
	unix, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return time.Time{}, Errorf(EFORBIDDEN, "Link invalid.")
	}
	now, expires := s.Now(), time.Unix(unix, 0)
	if expires.After(now.Add(MaxFileURLTTL)) {
		return time.Time{}, Errorf(EFORBIDDEN, "Link invalid.")
	}
	if !now.Before(expires) {
		return time.Time{}, Errorf(EFORBIDDEN, "Link expired.")
	}
	return expires, nil
}

// signFileURL returns the HMAC of a path and its expiry under key, in a
// form no other use of the key could produce.
func signFileURL(key []byte, path, expires string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("deploykit file URL\x00" + path + "\x00" + expires))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
