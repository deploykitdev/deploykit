package deploykit

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
)

// Sealer encrypts small secrets, such as a connection's credentials, with
// AES-256-GCM under a key derived from each app key for one purpose.
type Sealer struct {
	current string
	aeads   map[string]cipher.AEAD
}

// NewSealer returns a Sealer that seals under keys.Current and opens what
// any of keys sealed.
func NewSealer(keys Keyring, purpose string) (*Sealer, error) {
	if keys.Current.IsZero() {
		return nil, errors.New("sealer: no current key")
	}
	s := &Sealer{current: keys.Current.ID(), aeads: map[string]cipher.AEAD{}}
	for _, k := range append([]Key{keys.Current}, keys.Previous...) {
		block, err := aes.NewCipher(k.Derive(purpose))
		if err != nil {
			return nil, fmt.Errorf("sealer: %w", err)
		}
		aead, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return nil, fmt.Errorf("sealer: %w", err)
		}
		s.aeads[k.ID()] = aead
	}
	return s, nil
}

// Seal encrypts plaintext under the current key and returns that key's
// ID, which Open needs. Pass what the secret belongs to, such as its
// row's ID, as additional: Open then refuses it anywhere else, so a
// sealed value copied into another row in the database can't be read
// there.
func (s *Sealer) Seal(plaintext, additional []byte) (keyID string, sealed []byte) {
	return s.current, s.aeads[s.current].Seal(nil, nil, plaintext, additional)
}

// Open decrypts what Seal returned. It fails if keyID isn't one of the
// Sealer's keys, or sealed was changed or sealed with other additional
// data.
func (s *Sealer) Open(keyID string, sealed, additional []byte) ([]byte, error) {
	aead, ok := s.aeads[keyID]
	if !ok {
		return nil, fmt.Errorf("sealed under key %s, which isn't given", keyID)
	}
	plaintext, err := aead.Open(nil, nil, sealed, additional)
	if err != nil {
		return nil, fmt.Errorf("open sealed value under key %s: %w", keyID, err)
	}
	return plaintext, nil
}

func (s *Sealer) CurrentKeyID() string { return s.current }
