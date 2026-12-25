//go:build unix

package systemd_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/mock"
	"github.com/deploykitdev/deploykit/systemd"
)

type upgradeFixture struct {
	u        *systemd.AgentUpdater
	machine  *mock.Machine
	bin      string
	state    string
	units    string
	bootID   string
	v1       []byte
	watchdog string
	ctlLog   string
}

func newUpgradeFixture(t *testing.T) *upgradeFixture {
	dir := t.TempDir()
	fx := &upgradeFixture{
		bin:      filepath.Join(dir, "deploykit-agent"),
		state:    filepath.Join(dir, "state"),
		units:    filepath.Join(dir, "units"),
		bootID:   filepath.Join(dir, "boot_id"),
		v1:       []byte("#!/bin/sh\necho 1.0.0\n"),
		watchdog: filepath.Join(dir, "watchdog.sh"),
		ctlLog:   filepath.Join(dir, "systemctl.log"),
	}
	t.Setenv("WATCHDOG", fx.watchdog)
	t.Setenv("CTL_LOG", fx.ctlLog)
	fakeBin(t, map[string]string{
		"systemd-run": "for a in \"$@\"; do last=$a; done\nprintf '%s' \"$last\" > \"$WATCHDOG\"\n",
		"systemctl":   "echo \"$@\" >> \"$CTL_LOG\"\n",
		"logger":      "",
	})
	os.WriteFile(fx.bin, fx.v1, 0o755)
	os.Mkdir(fx.state, 0o755)
	os.Mkdir(fx.units, 0o755)
	os.WriteFile(fx.bootID, []byte("boot-1\n"), 0o644)
	fx.machine = fileMachine(t)
	fx.u = systemd.NewAgentUpdater(fx.machine, fx.bin, fx.state, "1.0.0")
	fx.u.Units, fx.u.BootID = fx.units, fx.bootID
	return fx
}

func (fx *upgradeFixture) upgrade(version string) ([]byte, error) {
	b := []byte("#!/bin/sh\necho '" + version + "'\n")
	sum := sha256.Sum256(b)
	build := &deploykit.AgentBuild{Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Body: bytes.NewReader(b)}
	return b, fx.u.Upgrade(context.Background(), version, build, 90*time.Second)
}

func (fx *upgradeFixture) fireWatchdog(t *testing.T) {
	t.Helper()
	script, err := os.ReadFile(fx.watchdog)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/sh", "-c", string(script)).CombinedOutput(); err != nil {
		t.Logf("watchdog: %v: %s", err, out)
	}
}

func (fx *upgradeFixture) crashBeforeSwap(t *testing.T, version string) {
	t.Helper()
	if _, err := fx.upgrade(version); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fx.bin, fx.bin+".next"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fx.bin, fx.v1, 0o755); err != nil {
		t.Fatal(err)
	}
}

func (fx *upgradeFixture) binary() []byte {
	b, _ := os.ReadFile(fx.bin)
	return b
}

func (fx *upgradeFixture) pending() bool {
	_, err := os.Stat(filepath.Join(fx.state, "upgrade.json"))
	return err == nil
}

func TestAgentUpdater_Upgrade(t *testing.T) {
	t.Run("RolledBackUnlessConfirmed", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		v2, err := fx.upgrade("2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(fx.binary(), v2) {
			t.Fatal("the new build isn't in place")
		}
		fx.fireWatchdog(t)
		if !bytes.Equal(fx.binary(), fx.v1) {
			t.Errorf("after the watchdog fired the binary is %q, want the old build back", fx.binary())
		}
		if ctl, _ := os.ReadFile(fx.ctlLog); !strings.Contains(string(ctl), "restart deploykit-agent.service") {
			t.Errorf("the agent wasn't restarted; systemctl got:\n%s", ctl)
		}
	})

	t.Run("ConfirmedStays", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		v2, err := fx.upgrade("2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		confirmed := systemd.NewAgentUpdater(fileMachine(t), fx.bin, fx.state, "2.0.0")
		if err := confirmed.Confirm(); err != nil {
			t.Fatal(err)
		}
		fx.fireWatchdog(t)
		if !bytes.Equal(fx.binary(), v2) {
			t.Errorf("after a confirmation the watchdog put back %q", fx.binary())
		}
	})

	t.Run("RepeatedKeepsTheRollbackTarget", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		for i := range 2 {
			if _, err := fx.upgrade("2.0.0"); err != nil {
				t.Fatalf("upgrade %d: %v", i+1, err)
			}
		}
		if prev, _ := os.ReadFile(fx.bin + ".prev"); !bytes.Equal(prev, fx.v1) {
			t.Errorf(".prev holds %q, want the old build", prev)
		}
		fx.fireWatchdog(t)
		if !bytes.Equal(fx.binary(), fx.v1) {
			t.Errorf("after the watchdog fired the binary is %q, want the old build back", fx.binary())
		}
	})

	t.Run("ErrAnotherVersionPending", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		if _, err := fx.upgrade("2.0.0"); err != nil {
			t.Fatal(err)
		}
		_, err := fx.upgrade("3.0.0")
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
		if prev, _ := os.ReadFile(fx.bin + ".prev"); !bytes.Equal(prev, fx.v1) {
			t.Errorf(".prev holds %q, want the old build", prev)
		}
	})

	t.Run("ErrWrongVersion", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		b := []byte("#!/bin/sh\necho 9.9.9\n")
		sum := sha256.Sum256(b)
		build := &deploykit.AgentBuild{Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Body: bytes.NewReader(b)}
		err := fx.u.Upgrade(context.Background(), "2.0.0", build, time.Minute)
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
		if !bytes.Equal(fx.binary(), fx.v1) || fx.pending() {
			t.Error("a build reporting another version was swapped in")
		}
	})

	t.Run("WhileAForkedProcessHoldsTheNewBuildOpen", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		put := fx.machine.PutFn
		fx.machine.PutFn = func(ctx context.Context, u *deploykit.Upload) error {
			if err := put(ctx, u); err != nil || u.Path != fx.bin+".next" {
				return err
			}
			held, err := os.OpenFile(u.Path, os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			time.AfterFunc(100*time.Millisecond, func() { held.Close() })
			return nil
		}
		v2, err := fx.upgrade("2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(fx.binary(), v2) {
			t.Error("the new build isn't in place")
		}
	})

	t.Run("WatchdogRunsNoVersionAsShell", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		marker := filepath.Join(t.TempDir(), "ran")
		if _, err := fx.upgrade("2.0.0$(touch " + marker + ")"); err != nil {
			t.Fatal(err)
		}
		fx.fireWatchdog(t)
		if _, err := os.Stat(marker); err == nil {
			t.Error("the watchdog ran a version as shell")
		}
		if !bytes.Equal(fx.binary(), fx.v1) {
			t.Errorf("binary %q, want the old build back", fx.binary())
		}
	})

	t.Run("CopiesTheOldBuildInPieces", func(t *testing.T) {
		const size = 64 << 20
		fx := newUpgradeFixture(t)
		if err := os.Truncate(fx.bin, size); err != nil {
			t.Fatal(err)
		}
		put, copied := fx.machine.PutFn, int64(0)
		fx.machine.PutFn = func(ctx context.Context, u *deploykit.Upload) error {
			if u.Path != fx.bin+".prev" {
				return put(ctx, u)
			}
			h := sha256.New()
			n, err := io.Copy(h, u.Body)
			if hex.EncodeToString(h.Sum(nil)) != u.SHA256 || n != u.Size {
				t.Errorf("sent %d bytes that don't match their size %d or SHA-256", n, u.Size)
			}
			copied = n
			return err
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := fx.upgrade("2.0.0"); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; copied != size || got > size/8 {
			t.Errorf("copying %d bytes allocated %d", copied, got)
		}
	})

	t.Run("ErrPrevKeepsTheOldBuild", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		put := fx.machine.PutFn
		fx.machine.PutFn = func(ctx context.Context, u *deploykit.Upload) error {
			if u.Path == fx.bin+".prev" {
				return errors.New("no space left on device")
			}
			return put(ctx, u)
		}
		if _, err := fx.upgrade("2.0.0"); err == nil {
			t.Fatal("the upgrade went on without .prev")
		}
		if !bytes.Equal(fx.binary(), fx.v1) {
			t.Errorf("without .prev the binary is %q, want the old build", fx.binary())
		}
	})

	t.Run("ErrWatchdogKeepsTheOldBuild", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		fakeBin(t, map[string]string{"systemd-run": "exit 1\n"})
		if _, err := fx.upgrade("2.0.0"); err == nil {
			t.Fatal("the upgrade went on without its watchdog")
		}
		if !bytes.Equal(fx.binary(), fx.v1) || fx.pending() {
			t.Errorf("without a watchdog the binary is %q, pending %v; want the old build, nothing pending", fx.binary(), fx.pending())
		}
	})

	t.Run("FailedSwapCanBeRetried", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		t.Setenv("NEXT", fx.bin+".next")
		t.Setenv("ONCE", filepath.Join(t.TempDir(), "once"))
		fakeBin(t, map[string]string{"systemd-run": `[ -e "$ONCE" ] && exit 0
touch "$ONCE"
rm -f "$NEXT"
`})
		if _, err := fx.upgrade("2.0.0"); err == nil {
			t.Fatal("the swap failed, yet the upgrade succeeded")
		}
		v2, err := fx.upgrade("2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(fx.binary(), v2) {
			t.Errorf("after a failed swap a retry left the binary %q, want the new build", fx.binary())
		}
	})

	t.Run("ConfirmedAfterTheWatchdogCheckedStays", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		v2, err := fx.upgrade("2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		grep, err := exec.LookPath("grep")
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		checked, release := filepath.Join(dir, "checked"), filepath.Join(dir, "release")
		t.Setenv("REAL_GREP", grep)
		t.Setenv("CHECKED", checked)
		t.Setenv("RELEASE", release)
		fakeBin(t, map[string]string{"grep": `"$REAL_GREP" "$@" || exit
touch "$CHECKED"
while [ ! -e "$RELEASE" ]; do sleep 0.01; done
`})
		script, err := os.ReadFile(fx.watchdog)
		if err != nil {
			t.Fatal(err)
		}
		watchdog := exec.Command("/bin/sh", "-c", string(script))
		if err := watchdog.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			os.WriteFile(release, nil, 0o600)
			watchdog.Wait()
		})
		waitForFile(t, checked)

		if err := systemd.NewAgentUpdater(fileMachine(t), fx.bin, fx.state, "2.0.0").Confirm(); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(release, nil, 0o600)
		watchdog.Wait()
		if !bytes.Equal(fx.binary(), v2) {
			t.Errorf("the watchdog rolled back an upgrade confirmed after its check: binary %q", fx.binary())
		}
	})

	t.Run("FailedRollbackKeepsItsRecord", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		v2, err := fx.upgrade("2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		os.Remove(fx.bin + ".prev")
		fx.fireWatchdog(t)
		if bytes.Equal(fx.binary(), v2) && !fx.pending() {
			t.Error("the rollback failed, yet upgrade.json is gone and the unconfirmed build stays")
		}
	})
}

func TestAgentUpdater_Confirm(t *testing.T) {
	t.Run("EndsAnUpgradeAbandonedBeforeItsSwap", func(t *testing.T) {
		fx := newUpgradeFixture(t)
		fx.crashBeforeSwap(t, "2.0.0")
		if err := fx.u.Confirm(); err != nil {
			t.Fatal(err)
		}
		if fx.pending() {
			t.Error("the old build left the abandoned upgrade pending")
		}
		if _, err := os.Stat(fx.bin + ".next"); err == nil {
			t.Error("the abandoned build is still there")
		}
		if _, err := fx.upgrade("3.0.0"); err != nil {
			t.Errorf("an upgrade after the abandoned one: %v", err)
		}
	})
}

func TestAgentUpdater_BootTimer(t *testing.T) {
	fx := newUpgradeFixture(t)
	v2, err := fx.upgrade("2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	timer, _ := os.ReadFile(filepath.Join(fx.units, "deploykit-agent-rollback.timer"))
	if !strings.Contains(string(timer), "OnBootSec=90s") || !strings.Contains(string(timer), "WantedBy=timers.target") {
		t.Fatalf("boot timer:\n%s", timer)
	}
	if ctl, _ := os.ReadFile(fx.ctlLog); !strings.Contains(string(ctl), "enable deploykit-agent-rollback.timer") {
		t.Fatalf("the boot timer isn't enabled; systemctl got:\n%s", ctl)
	}
	service, _ := os.ReadFile(filepath.Join(fx.units, "deploykit-agent-rollback.service"))
	m := regexp.MustCompile(`(?m)^ExecStart=(.*)$`).FindSubmatch(service)
	if m == nil {
		t.Fatalf("boot service:\n%s", service)
	}
	bootRun := func() {
		t.Helper()
		f := strings.Fields(string(m[1]))
		if out, err := exec.Command(f[0], f[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("boot rollback: %v: %s", err, out)
		}
	}

	bootRun()
	if !bytes.Equal(fx.binary(), v2) {
		t.Fatalf("the boot unit rolled back an upgrade armed during this boot: binary is %q", fx.binary())
	}

	os.WriteFile(fx.bootID, []byte("boot-2\n"), 0o644)
	bootRun()
	if !bytes.Equal(fx.binary(), fx.v1) {
		t.Fatalf("after a reboot the pending upgrade's binary is %q, want the old build back", fx.binary())
	}

	if _, err := fx.upgrade("2.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := systemd.NewAgentUpdater(fileMachine(t), fx.bin, fx.state, "2.0.0").Confirm(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(fx.bootID, []byte("boot-3\n"), 0o644)
	bootRun()
	if !bytes.Equal(fx.binary(), v2) {
		t.Fatalf("after a confirmed upgrade and a reboot the binary is %q, want the new build", fx.binary())
	}
}
