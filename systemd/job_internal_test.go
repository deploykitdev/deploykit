//go:build unix

package systemd

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type slowLog struct {
	written bytes.Buffer
	delay   time.Duration
}

func (l *slowLog) Write(p []byte) (int, error) {
	time.Sleep(l.delay)
	l.delay = 0
	return l.written.Write(p)
}

func TestRunLogged_KeepsWhatTheLogWasTooSlowFor(t *testing.T) {
	t.Parallel()
	log := &slowLog{delay: backgroundOutputWait + 500*time.Millisecond}
	script := `echo first; sleep 0.2; echo last`
	if err := runLogged(exec.Command("sh", "-c", script), log); err != nil {
		t.Fatal(err)
	}
	if got, want := log.written.String(), "first\nlast\n"; got != want {
		t.Fatalf("log %q, want %q", got, want)
	}
}

func TestCappedLog_KeepsTheStartAndEnd(t *testing.T) {
	t.Parallel()
	const head, tail = 5, 7
	output := []byte("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	for size := range len(output) + 1 {
		for _, piece := range []int{1, 3, tail, len(output)} {
			dir := t.TempDir()
			log, err := newCappedLog(dir, head, tail)
			if err != nil {
				t.Fatal(err)
			}
			for p := range slices.Chunk(output[:size], piece) {
				if n, err := log.Write(p); n != len(p) || err != nil {
					t.Fatalf("%d bytes in pieces of %d: wrote %d of %d, %v", size, piece, n, len(p), err)
				}
			}
			omitted, err := log.finish()
			log.Close()
			if err != nil {
				t.Fatal(err)
			}

			want, wantOmitted := output[:size], max(size-head-tail, 0)
			if wantOmitted > 0 {
				want = slices.Concat(output[:head], output[size-tail:size])
			}
			if got, err := os.ReadFile(filepath.Join(dir, "log")); err != nil || !bytes.Equal(got, want) || omitted != int64(wantOmitted) {
				t.Errorf("%d bytes in pieces of %d: kept %q and left out %d (%v), want %q and %d", size, piece, got, omitted, err, want, wantOmitted)
			}
			if _, err := os.Stat(filepath.Join(dir, "log.end")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%d bytes in pieces of %d: the end is still kept apart: %v", size, piece, err)
			}
		}
	}
}
