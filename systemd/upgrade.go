//go:build unix

package systemd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.AgentUpdater = (*AgentUpdater)(nil)

// Two timers run it: a transient one, and one after the next boot, since
// a reboot loses the transient one.
type AgentUpdater struct {
	machine deploykit.Machine
	bin     string
	state   string
	version string

	Units string

	BootID string

	Logger *slog.Logger

	mu sync.Mutex
}

func NewAgentUpdater(machine deploykit.Machine, bin, state, version string) *AgentUpdater {
	return &AgentUpdater{
		machine: machine,
		bin:     bin,
		state:   state,
		version: version,
		Units:   "/etc/systemd/system",
		BootID:  "/proc/sys/kernel/random/boot_id",
		Logger:  slog.New(slog.DiscardHandler),
	}
}

type pendingUpgrade struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`

	Boot string `json:"boot"`
}

func (u *AgentUpdater) Upgrade(ctx context.Context, version string, build *deploykit.AgentBuild, confirmWithin time.Duration) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if b, err := os.ReadFile(u.pendingPath()); err == nil {
		var p pendingUpgrade
		if err := json.Unmarshal(b, &p); err == nil && p.To == version {
			return nil
		}
		return deploykit.Errorf(deploykit.ECONFLICT, "Another upgrade of the agent is pending.")
	}
	next := u.bin + ".next"
	if err := u.machine.Put(ctx, &deploykit.Upload{Path: next, Mode: 0o755, Size: build.Size, SHA256: build.SHA256, Body: build.Body}); err != nil {
		return err
	}
	if v, err := reportedVersion(ctx, next); err != nil || v != version {
		os.Remove(next)
		return fmt.Errorf("%w: it reports %q (%v)", errWrongVersion, v, err)
	}
	if err := copyFile(ctx, u.machine, u.bin+".prev", u.bin, 0o755); err != nil {
		return err
	}
	p := pendingUpgrade{ID: newUpgradeID(), From: u.version, To: version, Boot: u.bootID()}
	if err := u.armWatchdog(ctx, p, confirmWithin); err != nil {
		os.Remove(u.pendingPath())
		return err
	}
	if err := os.Rename(next, u.bin); err != nil {
		os.Remove(u.pendingPath())
		return err
	}
	u.Logger.Info("upgrade swapped in", "from", u.version, "to", version, "watchdog", confirmWithin)
	return syncDir(filepath.Dir(u.bin))
}

func reportedVersion(ctx context.Context, build string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		out, err := exec.CommandContext(ctx, build, "version").Output()
		// A process forked while the build was being written holds it open until
		// it execs: https://github.com/golang/go/issues/22315
		if errors.Is(err, syscall.ETXTBSY) && ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		return strings.TrimSpace(string(out)), err
	}
}

var errWrongVersion = deploykit.Errorf(deploykit.EINVALID, "The new build doesn't report the version it was sent as.")

func (u *AgentUpdater) Confirm() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	b, err := os.ReadFile(u.pendingPath())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var p pendingUpgrade
	json.Unmarshal(b, &p)
	if err := os.Remove(u.pendingPath()); err != nil {
		return err
	}
	if err := syncDir(u.state); err != nil {
		return err
	}
	os.Remove(u.bin + ".next")
	if p.To == u.version {
		u.Logger.Info("upgrade confirmed", "from", p.From, "to", p.To)
	} else {
		u.Logger.Info("upgrade abandoned before its swap", "to", p.To, "running", u.version)
	}
	return nil
}

const rollbackScript = `f=%[1]s
c="$f.rollback"
[ -f "$c" ] && mv "$c" "$f"
[ -f "$f" ] || exit 0
if [ -n "$1" ]; then
  grep -q "\"id\":\"$1\"" "$f" || exit 0
else
  grep -q "\"boot\":\"$(cat %[5]s 2>/dev/null)\"" "$f" && exit 0
fi
mv "$f" "$c" || exit 0
if ! { cp %[2]s %[3]s && mv %[3]s %[4]s; }; then
  mv "$c" "$f"
  logger -t deploykit-agent "upgrade not confirmed, and restoring the previous build failed"
  exit 1
fi
rm -f "$c"
logger -t deploykit-agent "upgrade not confirmed; restored the previous build"
systemctl reset-failed deploykit-agent.service
systemctl restart deploykit-agent.service
`

const rollbackService = `[Unit]
Description=deploykit agent: roll back an upgrade that never connected

[Service]
Type=oneshot
ExecStart=/bin/sh %s
`

const rollbackTimer = `[Unit]
Description=deploykit agent: roll back an upgrade that never connected

[Timer]
OnBootSec=%ds
AccuracySec=1s

[Install]
WantedBy=timers.target
`

func (u *AgentUpdater) armWatchdog(ctx context.Context, p pendingUpgrade, after time.Duration) error {
	script := fmt.Sprintf(rollbackScript, shellQuote(u.pendingPath()), shellQuote(u.bin+".prev"), shellQuote(u.bin+".rollback"), shellQuote(u.bin), shellQuote(u.BootID))
	if err := put(ctx, u.machine, u.rollbackPath(), 0o700, []byte(script)); err != nil {
		return err
	}
	if u.Units != "" {
		units := map[string]string{
			"deploykit-agent-rollback.service": fmt.Sprintf(rollbackService, u.rollbackPath()),
			"deploykit-agent-rollback.timer":   fmt.Sprintf(rollbackTimer, int(after.Seconds())),
		}
		for name, content := range units {
			if err := put(ctx, u.machine, filepath.Join(u.Units, name), 0o644, []byte(content)); err != nil {
				return err
			}
		}
		for _, args := range [][]string{{"daemon-reload"}, {"enable", "deploykit-agent-rollback.timer"}} {
			if out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput(); err != nil {
				return fmt.Errorf("systemctl %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
			}
		}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := put(ctx, u.machine, u.pendingPath(), 0o600, b); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, "systemd-run", "--unit=dk-agent-rollback-"+p.ID, "--collect", "--quiet",
		fmt.Sprintf("--on-active=%ds", int(after.Seconds())), "--timer-property=AccuracySec=1s",
		"/bin/sh", "-c", "exec /bin/sh "+shellQuote(u.rollbackPath())+" "+p.ID).CombinedOutput()
	if err != nil {
		return fmt.Errorf("arm the upgrade watchdog: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func copyFile(ctx context.Context, machine deploykit.Machine, to, from string, mode os.FileMode) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return machine.Put(ctx, &deploykit.Upload{Path: to, Mode: mode, Size: size, SHA256: hex.EncodeToString(h.Sum(nil)), Body: f})
}

func newUpgradeID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (u *AgentUpdater) bootID() string {
	b, _ := os.ReadFile(u.BootID)
	return strings.TrimSpace(string(b))
}

func (u *AgentUpdater) pendingPath() string  { return filepath.Join(u.state, "upgrade.json") }
func (u *AgentUpdater) rollbackPath() string { return filepath.Join(u.state, "rollback.sh") }

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
