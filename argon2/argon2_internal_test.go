package argon2

import (
	"runtime"
	"testing"
	"time"
)

func TestHasher_HashesOnePerCoreAtOnce(t *testing.T) {
	t.Parallel()

	h := NewHasher()
	h.Memory, h.Time = 64, 1
	hash, err := h.Hash("password")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cap(h.slots), runtime.GOMAXPROCS(0); got != want {
		t.Fatalf("%d hashes may run at once, want one per core, %d", got, want)
	}
	for range cap(h.slots) {
		h.slots <- struct{}{}
	}

	done := make(chan bool, 2)
	go func() { ok, _ := h.Verify(hash, "password"); done <- ok }()
	go func() { _, err := h.Hash("password"); done <- err == nil }()
	select {
	case <-done:
		t.Fatal("a hash ran past the limit")
	case <-time.After(50 * time.Millisecond):
	}
	<-h.slots
	for range 2 {
		if !<-done {
			t.Fatal("a hash that waited its turn failed")
		}
	}
}
