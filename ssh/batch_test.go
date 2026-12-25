package ssh

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type recordedWrites struct {
	writes []string
	err    error
}

func (r *recordedWrites) Write(p []byte) (int, error) {
	r.writes = append(r.writes, string(p))
	return len(p), r.err
}

func TestBatchWriter(t *testing.T) {
	t.Run("SendsALoneLineSoon", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			got := &recordedWrites{}
			b := newBatchWriter(got)
			b.Write([]byte("a\n"))
			b.Write([]byte("b\n"))
			time.Sleep(batchDelay + time.Millisecond)
			synctest.Wait()
			if len(got.writes) != 1 || got.writes[0] != "a\nb\n" {
				t.Errorf("wrote %q, want both lines at once", got.writes)
			}
		})
	})
	t.Run("KeepsOrderAndBoundsAPiece", func(t *testing.T) {
		got := &recordedWrites{}
		b := newBatchWriter(got)
		var want strings.Builder
		for i := range 2000 {
			line := strings.Repeat(string(rune('a'+i%26)), i%100) + "\n"
			want.WriteString(line)
			b.Write([]byte(line))
		}
		b.Flush()
		if strings.Join(got.writes, "") != want.String() {
			t.Error("the pieces don't add up to what was written")
		}
		for _, w := range got.writes {
			if len(w) > packetSize {
				t.Errorf("a piece of %d bytes, want at most %d", len(w), packetSize)
			}
		}
	})
	t.Run("CutsALongLine", func(t *testing.T) {
		got := &recordedWrites{}
		b := newBatchWriter(got)
		long := strings.Repeat("x", 3*packetSize+1)
		if n, err := b.Write([]byte(long)); n != len(long) || err != nil {
			t.Fatalf("n=%d err=%v", n, err)
		}
		if b.Flush(); strings.Join(got.writes, "") != long || len(got.writes) != 4 {
			t.Errorf("a long line went in %d pieces, want 4 that add up to it", len(got.writes))
		}
	})
	t.Run("ErrIsKept", func(t *testing.T) {
		broken := errors.New("gone")
		b := newBatchWriter(&recordedWrites{err: broken})
		b.Write([]byte("a\n"))
		if err := b.Flush(); !errors.Is(err, broken) {
			t.Errorf("flush: %v", err)
		}
		if _, err := b.Write([]byte("b\n")); !errors.Is(err, broken) {
			t.Errorf("a write after the reader left: %v", err)
		}
	})
}
