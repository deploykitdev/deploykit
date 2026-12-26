package wireguard

import (
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"hash"
	"time"

	"golang.org/x/crypto/blake2s"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/deploykitdev/deploykit"
)

const (
	initiationLen = 148

	ephemeralAt = 8
	staticAt    = 40
	timestampAt = 88
	mac1At      = 116
	mac2At      = 132

	tai64Epoch = 1<<62 + 10
)

// The first message of a handshake, as in section 5.4.2 of https://www.wireguard.com/papers/wireguard.pdf.
func readInitiation(observer *ecdh.PrivateKey, m []byte) (key deploykit.NetworkKey, sentAt time.Time, ok bool) {
	observerKey := observer.PublicKey().Bytes()
	if len(m) != initiationLen || !mac1Fits(observerKey, m) {
		return "", time.Time{}, false
	}

	chain := sum([]byte("Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s"))
	transcript := sum(chain, []byte("WireGuard v1 zx2c4 Jason@zx2c4.com"))
	transcript = sum(transcript, observerKey)

	ephemeral := m[ephemeralAt:staticAt]
	transcript = sum(transcript, ephemeral)
	chain, _ = derive(chain, ephemeral)

	chain, static, ok := open(observer, ephemeral, chain, transcript, m[staticAt:timestampAt])
	if !ok {
		return "", time.Time{}, false
	}
	transcript = sum(transcript, m[staticAt:timestampAt])

	_, timestamp, ok := open(observer, static, chain, transcript, m[timestampAt:mac1At])
	if !ok {
		return "", time.Time{}, false
	}
	seconds := binary.BigEndian.Uint64(timestamp) - tai64Epoch
	nanoseconds := binary.BigEndian.Uint32(timestamp[8:])
	return deploykit.NetworkKey(base64.StdEncoding.EncodeToString(static)), time.Unix(int64(seconds), int64(nanoseconds)), true
}

func mac1Fits(observerKey, m []byte) bool {
	return subtle.ConstantTimeCompare(mac1(observerKey, m), m[mac1At:mac2At]) == 1
}

func mac1(observerKey, m []byte) []byte {
	mac, err := blake2s.New128(sum([]byte("mac1----"), observerKey))
	if err != nil {
		panic(err)
	}
	mac.Write(m[:mac1At])
	return mac.Sum(nil)
}

func open(observer *ecdh.PrivateKey, sender, chain, transcript, sealed []byte) (nextChain, plain []byte, ok bool) {
	public, err := ecdh.X25519().NewPublicKey(sender)
	if err != nil {
		return nil, nil, false
	}
	shared, err := observer.ECDH(public)
	if err != nil {
		return nil, nil, false
	}
	nextChain, key := derive(chain, shared)
	var aead cipher.AEAD
	if aead, err = chacha20poly1305.New(key); err != nil {
		return nil, nil, false
	}
	plain, err = aead.Open(nil, make([]byte, chacha20poly1305.NonceSize), sealed, transcript)
	return nextChain, plain, err == nil
}

func derive(chain, input []byte) (nextChain, key []byte) {
	out, err := hkdf.Key(newBLAKE2s, input, chain, "", 2*blake2s.Size)
	if err != nil {
		panic(err)
	}
	return out[:blake2s.Size], out[blake2s.Size:]
}

func newBLAKE2s() hash.Hash {
	h, err := blake2s.New256(nil)
	if err != nil {
		panic(err)
	}
	return h
}

func sum(parts ...[]byte) []byte {
	h := newBLAKE2s()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}
