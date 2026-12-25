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

	mustHoldLock(t, filepath.Join(s.root, "var/lib/dpkg/lock-frontend"))
	if err := s.m.Reboot(context.Background()); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Fatalf("err=%v, want ECONFLICT while dpkg runs", err)
	}
}

func TestMachine_CheckBaseline_WaitsForOtherPackageWork(t *testing.T) {
	for _, lock := range []string{"var/lib/dpkg/lock-frontend", "var/lib/apt/lists/lock"} {
		t.Run(lock, func(t *testing.T) {
			s := newBaselineServer(t)
			s.write(lock, "")
			if found, err := s.m.CheckBaseline(t.Context(), docker, on); err != nil || found != deploykit.BaselineWrong {
				t.Fatalf("found %q err=%v while nobody holds the lock", found, err)
			}
			mustHoldLock(t, filepath.Join(s.m.Root, lock))
			if found, err := s.m.CheckBaseline(t.Context(), docker, on); err != nil || found != deploykit.BaselineWaiting {
				t.Errorf("found %q err=%v, want %q", found, err, deploykit.BaselineWaiting)
			}
		})
	}
}

func mustHoldLock(t *testing.T, path string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	holder := exec.Command(exe)
	holder.Env = append(os.Environ(), holdLockEnv+"="+path)
	release, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	said, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		release.Close()
		holder.Wait()
	})
	if line, err := bufio.NewReader(said).ReadString('\n'); line != "held\n" {
		t.Fatalf("the other process said %q, %v", line, err)
	}
}
