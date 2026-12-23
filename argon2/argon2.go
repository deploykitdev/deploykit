// Package argon2 hashes passwords with Argon2id, in the PHC string format
// other implementations read: $argon2id$v=19$m=19456,t=2,p=1$<salt>$<key>.
package argon2

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.PasswordHasher = (*Hasher)(nil)

const (
	saltLen = 16
	keyLen  = 32
)

// Hasher hashes passwords with Argon2id. Each hash records the cost it
// was made with, so changing the fields affects only new hashes.
type Hasher struct {
	// Memory is the memory cost in KiB. Defaults to 19456 (19 MiB).
	Memory uint32

	// Time is the number of passes over the memory. Defaults to 2.
	Time uint32

	// Threads is the parallelism. Defaults to 1.
	Threads uint8

	slots chan struct{}
}

// NewHasher returns a Hasher with the cost OWASP's Password Storage Cheat
// Sheet gives as a minimum: 19 MiB, 2 passes, 1 thread.
func NewHasher() *Hasher {
	return &Hasher{Memory: 19456, Time: 2, Threads: 1, slots: make(chan struct{}, runtime.GOMAXPROCS(0))}
}

func (h *Hasher) Hash(password string) (string, error) {
	salt := make([]byte, saltLen)
	rand.Read(salt)
	key := h.deriveKey(password, params{memory: h.Memory, time: h.Time, threads: h.Threads, salt: salt}, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, h.Memory, h.Time, h.Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

func (h *Hasher) Verify(hash, password string) (bool, error) {
	p, err := parse(hash)
	if err != nil {
		return false, err
	}
	key := h.deriveKey(password, p, uint32(len(p.key)))
	return subtle.ConstantTimeCompare(key, p.key) == 1, nil
}

func (h *Hasher) deriveKey(password string, p params, keyLen uint32) []byte {
	if h.slots != nil {
		h.slots <- struct{}{}
		defer func() { <-h.slots }()
	}
	return argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.threads, keyLen)
}

type params struct {
	memory, time uint32
	threads      uint8
	salt, key    []byte
}

// maxMemory bounds the memory cost a stored hash can ask for, 1 GiB, so a
// corrupt hash can't exhaust the machine.
const maxMemory = 1 << 20

func parse(hash string) (params, error) {
	var p params
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return p, errors.New("not an argon2id hash")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return p, fmt.Errorf("unsupported argon2 version %q", parts[2])
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.time, &p.threads); err != nil {
		return p, fmt.Errorf("parse argon2 parameters %q: %w", parts[3], err)
	}
	if p.memory == 0 || p.memory > maxMemory || p.time == 0 || p.threads == 0 {
		return p, fmt.Errorf("argon2 parameters %q out of range", parts[3])
	}
	var err error
	if p.salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil {
		return p, fmt.Errorf("decode argon2 salt: %w", err)
	}
	if p.key, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil || len(p.key) == 0 {
		return p, errors.New("decode argon2 key")
	}
	return p, nil
}
