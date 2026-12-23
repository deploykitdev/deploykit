package scripttest

import (
	"os"
	"syscall"
	"testing"
)

// A child forked while the script is open for writing inherits it, and until
// that child execs, running the script fails with ETXTBSY:
// https://github.com/golang/go/issues/22315
func MustWrite(tb testing.TB, path, script string) {
	tb.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		tb.Fatal(err)
	}
}
