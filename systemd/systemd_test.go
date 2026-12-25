//go:build unix

package systemd_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/scripttest"
	"github.com/deploykitdev/deploykit/mock"
)

func fileMachine(t *testing.T) *mock.Machine {
	return &mock.Machine{PutFn: func(ctx context.Context, u *deploykit.Upload) error {
		b, err := io.ReadAll(u.Body)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		if int64(len(b)) != u.Size || hex.EncodeToString(sum[:]) != u.SHA256 {
			return deploykit.Errorf(deploykit.EINVALID, "The file doesn't match its size and SHA-256.")
		}
		mode := u.Mode
		if mode == 0 {
			mode = 0o644
		}
		tmp := u.Path + ".tmp"
		if err := os.WriteFile(tmp, b, mode); err != nil {
			return err
		}
		return os.Rename(tmp, u.Path)
	}}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	t.Fatalf("%s was never made", path)
}

func fakeBin(t *testing.T, scripts map[string]string) {
	dir := t.TempDir()
	for name, script := range scripts {
		scripttest.MustWrite(t, filepath.Join(dir, name), "#!/bin/sh\n"+script)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
