//go:build unix

package systemd

import (
	"bytes"
	"os/exec"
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
