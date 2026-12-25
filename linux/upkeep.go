//go:build unix

package linux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

const (
	upkeepTimeout = 30 * time.Second
	rebootDelay   = "2s"
)

func (m *Machine) Upkeep(ctx context.Context) *deploykit.Upkeep {
	ctx, cancel := context.WithTimeout(ctx, upkeepTimeout)
	defer cancel()

	u := &deploykit.Upkeep{}
	var err error
	if u.RebootNeeded, u.RebootPackages, err = m.rebootNeeded(); err != nil {
		m.Logger.Warn("read whether a reboot is needed", "err", err)
	}
	if u.Updates, err = m.updates(ctx); err != nil {
		m.Logger.Warn("read pending updates", "err", err)
	}
	if u.SSHLogins, err = m.sshLogins(ctx); err != nil {
		m.Logger.Warn("read SSH logins", "err", err)
	}
	if u.Ports, err = m.openPorts(); err != nil {
		m.Logger.Warn("read open ports", "err", err)
	}
	return u
}

func (m *Machine) rebootNeeded() (bool, []string, error) {
	needed := m.path("/run/reboot-required")
	if _, err := os.Stat(needed); errors.Is(err, fs.ErrNotExist) {
		return false, []string{}, nil
	} else if err != nil {
		return false, []string{}, err
	}
	b, err := os.ReadFile(needed + ".pkgs")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true, []string{}, err
	}
	packages := strings.Fields(string(b))
	slices.Sort(packages)
	return true, append([]string{}, slices.Compact(packages)...), nil
}

var errInstallingPackages = deploykit.Errorf(deploykit.ECONFLICT, "The server is installing packages.")

func (m *Machine) Reboot(ctx context.Context) error {
	if busy, err := isLocked(m.path("/var/lib/dpkg/lock-frontend")); err != nil {
		return err
	} else if busy {
		return errInstallingPackages
	}
	_, err := output(ctx, "systemd-run", "--quiet", "--collect", "--on-active="+rebootDelay, "--timer-property=AccuracySec=100ms", "--", "systemctl", "reboot")
	return err
}

func (m *Machine) path(name string) string { return filepath.Join(m.Root, name) }

func output(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
