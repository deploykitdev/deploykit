package wireguard

import (
	"bytes"
	"crypto/ecdh"
	"encoding/hex"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

const SentByLinux = "0100000050eb233587b29d50b6d44b10f00289468f25e547f68fff9cc587b7b612e696a41933071771c61a8651787392e0153b1d9c3412c1f4319fbaa5687c25c2480ec10c66090a8844e96b53f8cf67b5cc45d0a99e19a21cb02495d69a8d1b88befb4b88ab11752416f53b79e0f22e6ae1957334310be1e55e1f8135f7541f3ba9d25000000000000000000000000000000000"

const SentByLinuxToAnother = "010000004b0d2ff3625d901165f80de15b5f8593c8d8b00cec148f1a427a6adea6c942af4a1e8442407a3d4c46a92a24518a88d8d85821fecc2eac6d2282e79d83c0f78386884a85f0d968100aab58cf1545fdea83cb83af58732e54518800001058b1d9b8bd2f541864c48a952f548ac55c4068203663f2d35dc78fc525fede80bef02f00000000000000000000000000000000"

const (
	SenderOfBoth        = deploykit.NetworkKey("pOCSkrZRwni5dyxWn1+puxPZBrRqtoyd+dwrRAn4ogk=")
	SentAround          = 1798309660
	SentToAnotherAround = 1798312071
)

var (
	ItsObserver     = deploykit.NetworkSecret(bytes.Repeat([]byte{2}, 32))
	AnotherObserver = deploykit.NetworkSecret(bytes.Repeat([]byte{3}, 32))
)

func TestReadInitiation(t *testing.T) {
	t.Parallel()
	initiation, err := hex.DecodeString(SentByLinux)
	if err != nil {
		t.Fatal(err)
	}
	its, another := mustPrivate(t, ItsObserver), mustPrivate(t, AnotherObserver)
	key, sentAt, ok := readInitiation(its, initiation)
	if !ok || key != SenderOfBoth || sentAt.Sub(time.Unix(SentAround, 0)).Abs() > 2*time.Second {
		t.Fatalf("key=%s sentAt=%s ok=%v", key, sentAt, ok)
	}
	if _, _, ok := readInitiation(another, initiation); ok {
		t.Error("read one meant for another observer")
	}

	others := map[string][]byte{"nothing": nil, "a word": []byte("hello"), "one byte short": initiation[:initiationLen-1], "one byte more": append(bytes.Clone(initiation), 0), "zeros": make([]byte, initiationLen)}
	for i := range mac2At {
		changed := bytes.Clone(initiation)
		changed[i] ^= 1
		others[hex.EncodeToString([]byte{byte(i)})+" changed"] = changed
	}
	for name, packet := range others {
		if _, _, ok := readInitiation(its, packet); ok {
			t.Errorf("%s: read", name)
		}
	}
}

func TestReadInitiation_FromAStrangerWhoKnowsTheObserver(t *testing.T) {
	t.Parallel()
	initiation, err := hex.DecodeString(SentByLinux)
	if err != nil {
		t.Fatal(err)
	}
	observer := mustPrivate(t, ItsObserver)
	for i := range mac1At {
		changed := bytes.Clone(initiation)
		changed[i] ^= 1
		copy(changed[mac1At:mac2At], mac1(observer.PublicKey().Bytes(), changed))
		if _, _, ok := readInitiation(observer, changed); ok && i >= ephemeralAt {
			t.Errorf("read with byte %d changed", i)
		}
	}
}

func mustPrivate(t *testing.T, secret deploykit.NetworkSecret) *ecdh.PrivateKey {
	t.Helper()
	private, err := ecdh.X25519().NewPrivateKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	return private
}
