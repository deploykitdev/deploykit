//go:build unix

package linux_test

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/deploykitdev/deploykit"
)

const holdLockEnv = "DEPLOYKIT_TEST_HOLD_LOCK"

func TestMain(m *testing.M) {
	if path := os.Getenv(holdLockEnv); path != "" {
		holdLock(path)
	}
	os.Exit(m.Run())
}

func holdLock(path string) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err == nil {
		err = syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &syscall.Flock_t{Type: syscall.F_WRLCK})
	}
	if err != nil {
		os.Exit(1)
	}
	os.Stdout.WriteString("held\n")
	bufio.NewReader(os.Stdin).ReadByte()
	f.Close()
	os.Exit(0)
}

func TestMachine_Reboot_ErrInstallingPackages(t *testing.T) {
	s := newUpkeepServer(t, map[string]string{"systemd-run": "exit 0"})
	s.write("var/lib/dpkg/lock-frontend", "")
	if err := s.m.Reboot(context.Background()); err != nil {
		t.Fatalf("err=%v, want the reboot while nobody holds the lock", err)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dpkg := exec.Command(exe)
	dpkg.Env = append(os.Environ(), holdLockEnv+"="+filepath.Join(s.root, "var/lib/dpkg/lock-frontend"))
	release, err := dpkg.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	said, err := dpkg.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := dpkg.Start(); err != nil {
		t.Fatal(err)
	}
	defer dpkg.Wait()
	defer release.Close()
	if line, err := bufio.NewReader(said).ReadString('\n'); line != "held\n" {
		t.Fatalf("the other process said %q, %v", line, err)
	}
	if err := s.m.Reboot(context.Background()); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Fatalf("err=%v, want ECONFLICT while dpkg runs", err)
	}
}
