package deploykit

import (
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
)

const keyPrefix = "dkk_"

var keyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// keySize is the bytes of secret in an app key.
const keySize = 32

type Key struct {
	secret []byte
	id     string
}

func NewKey() Key {
	secret := make([]byte, keySize)
	rand.Read(secret) // never fails, as of Go 1.24
	return newKey(secret)
}

var errNotAKey = errors.New("not a deploykit key: want " + keyPrefix + " and 52 characters")

// ParseKey parses a key written by Encode. Its errors never repeat s.
func ParseKey(s string) (Key, error) {
	enc, ok := strings.CutPrefix(s, keyPrefix)
	if !ok {
		return Key{}, errNotAKey
	}
	secret, err := keyEncoding.DecodeString(enc)
	if err != nil || len(secret) != keySize {
		return Key{}, errNotAKey
	}
	return newKey(secret), nil
}

func newKey(secret []byte) Key {
	// No purpose given to Derive reaches this info, so no derived key
	// starts with the ID, which is public.
	id := derive(secret, "deploykit key ID", 8)
	return Key{secret: secret, id: hex.EncodeToString(id)}
}

// Encode returns the key with its secret, as ParseKey reads it.
func (k Key) Encode() string {
	return keyPrefix + keyEncoding.EncodeToString(k.secret)
}

// ID names the key without revealing it: a hash of it, the same for
// every program given the key, for logs and error messages.
func (k Key) ID() string { return k.id }

// String returns the key's ID, never its secret.
func (k Key) String() string { return "key " + k.id }

// GoString returns the key's ID, never its secret, for %#v.
func (k Key) GoString() string { return k.String() }

// LogValue logs the key's ID, never its secret.
func (k Key) LogValue() slog.Value { return slog.StringValue(k.id) }

func (k Key) IsZero() bool { return k.secret == nil }

// Derive returns 32 bytes for purpose, such as "file URL", from the key.
// Each purpose gets its own, so a key used one way says nothing about
// another, and none of them reveals the app key.
func (k Key) Derive(purpose string) []byte {
	return derive(k.secret, "deploykit purpose "+purpose, 32)
}

func derive(secret []byte, info string, n int) []byte {
	out, err := hkdf.Key(sha256.New, secret, nil, info, n)
	if err != nil {
		panic(err) // only for a length SHA-256 can't produce
	}
	return out
}

type Keyring struct {
	Current  Key
	Previous []Key
}

// Derive returns each key's bytes for purpose, Current's first.
func (r Keyring) Derive(purpose string) [][]byte {
	keys := [][]byte{r.Current.Derive(purpose)}
	for _, k := range r.Previous {
		keys = append(keys, k.Derive(purpose))
	}
	return keys
}

// IDs returns the IDs of the keys, Current's first.
func (r Keyring) IDs() []string {
	ids := []string{r.Current.ID()}
	for _, k := range r.Previous {
		ids = append(ids, k.ID())
	}
	return ids
}

type KeyService interface {
	// UseKeys records ids[0], the current key's ID, as a key of the
	// database, if at least one of ids is already one, or none is
	// recorded yet. Otherwise it returns ECONFLICT, with the IDs of the
	// keys the database was used with as the param keys, and records
	// nothing. The check and the record are one transaction.
	UseKeys(ctx context.Context, ids []string) error
}
