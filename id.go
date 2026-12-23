package deploykit

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"time"
)

type IDKind interface {
	IDPrefix() string
}

// The zero ID means none, and is written as "". Make IDs with NewID.
type ID[K IDKind] [16]byte

// ParseID parses the TypeID form of an ID of kind K. Anything else is an
// EINVALID error: another kind's prefix, the wrong length, characters
// outside the lowercase alphabet, the empty string, or the all-zero ID.
func ParseID[K IDKind](s string) (ID[K], error) {
	var k K
	want := k.IDPrefix()
	prefix, u, err := parseTypeID(s)
	if err != nil || prefix != want || u == [16]byte{} {
		return ID[K]{}, Errorf(EINVALID, "Invalid ID: want {prefix}_ followed by 26 characters.", Params{"prefix": Verbatim(want)})
	}
	return ID[K](u), nil
}

func (id ID[K]) IsZero() bool {
	return id == ID[K]{}
}

// String returns the TypeID form, or "" for the zero ID.
func (id ID[K]) String() string {
	if id.IsZero() {
		return ""
	}
	var k K
	return formatTypeID(k.IDPrefix(), id)
}

// MarshalText returns the TypeID form, or nothing for the zero ID.
func (id ID[K]) MarshalText() ([]byte, error) {
	return []byte(id.String()), nil
}

// UnmarshalText parses the TypeID form like ParseID, except that empty
// text is the zero ID, so an optional ID in JSON can be "".
func (id *ID[K]) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*id = ID[K]{}
		return nil
	}
	v, err := ParseID[K](string(text))
	if err != nil {
		return err
	}
	*id = v
	return nil
}

// Its IDs sort in the order it
// made them, even within one millisecond or when the clock steps back:
// after the 48-bit millisecond timestamp, a 12-bit counter (RFC 9562,
// method 1) counts up from a random start, and the last 62 bits are
// random. Safe for concurrent use; the zero value is ready.
type IDGenerator struct {
	mu  sync.Mutex
	ms  int64  // timestamp of the last ID
	seq uint16 // counter of the last ID, 12 bits
}

// NewID makes an ID of kind K with the timestamp now, or just after the
// last ID g made if that is later.
func NewID[K IDKind](g *IDGenerator, now time.Time) ID[K] {
	return ID[K](g.next(now))
}

func (g *IDGenerator) next(now time.Time) [16]byte {
	var u [16]byte
	rand.Read(u[:])
	start := binary.BigEndian.Uint16(u[6:8]) & 0x7ff // leaves half the counter for this millisecond

	g.mu.Lock()
	if ms := now.UnixMilli(); ms > g.ms {
		g.ms, g.seq = ms, start
	} else if g.seq++; g.seq > 0xfff {
		g.ms, g.seq = g.ms+1, start
	}
	ms, seq := g.ms, g.seq
	g.mu.Unlock()

	var t [8]byte
	binary.BigEndian.PutUint64(t[:], uint64(ms))
	copy(u[:6], t[2:])
	u[6] = 0x70 | byte(seq>>8) // version 7
	u[7] = byte(seq)
	u[8] = 0x80 | u[8]&0x3f // variant 10
	return u
}

// idAlphabet is TypeID's base32 alphabet: Crockford's, lowercase. It is
// in ASCII order, so encoded IDs sort like the bytes they encode.
const idAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// formatTypeID writes u as a TypeID with the given prefix: the prefix, an
// underscore unless the prefix is empty, and 26 base32 characters, the
// first holding the top 3 bits.
func formatTypeID(prefix string, u [16]byte) string {
	hi, lo := binary.BigEndian.Uint64(u[:8]), binary.BigEndian.Uint64(u[8:])
	var b strings.Builder
	b.Grow(len(prefix) + 27)
	b.WriteString(prefix)
	if prefix != "" {
		b.WriteByte('_')
	}
	var suffix [26]byte
	for i := len(suffix) - 1; i >= 0; i-- {
		suffix[i] = idAlphabet[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	b.Write(suffix[:])
	return b.String()
}

// parseTypeID splits a TypeID into its prefix and UUID, holding it to the
// TypeID spec: the prefix is at most 63 lowercase letters and underscores,
// not at either end, and the suffix is 26 characters of idAlphabet whose
// value fits in 128 bits.
func parseTypeID(s string) (prefix string, u [16]byte, err error) {
	suffix := s
	if i := strings.LastIndexByte(s, '_'); i >= 0 {
		prefix, suffix = s[:i], s[i+1:]
		if prefix == "" {
			return "", u, errors.New("separator without prefix")
		}
	}
	if len(prefix) > 63 || strings.HasPrefix(prefix, "_") || strings.HasSuffix(prefix, "_") {
		return "", u, errors.New("invalid prefix")
	}
	for _, c := range []byte(prefix) {
		if (c < 'a' || c > 'z') && c != '_' {
			return "", u, errors.New("invalid prefix")
		}
	}
	if len(suffix) != 26 {
		return "", u, errors.New("suffix not 26 characters")
	}
	var hi, lo uint64
	for i, c := range []byte(suffix) {
		v := strings.IndexByte(idAlphabet, c)
		if v < 0 {
			return "", u, errors.New("invalid suffix character")
		}
		if i == 0 && v > 7 {
			return "", u, errors.New("suffix over 128 bits")
		}
		hi = hi<<5 | lo>>59
		lo = lo<<5 | uint64(v)
	}
	binary.BigEndian.PutUint64(u[:8], hi)
	binary.BigEndian.PutUint64(u[8:], lo)
	return prefix, u, nil
}
