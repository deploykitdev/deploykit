//go:build unix

package linux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

const aptSuccessStamp = "/var/lib/apt/periodic/update-success-stamp"

var aptUpgrade = []string{"upgrade", "--with-new-pkgs"}

func (m *Machine) InstallUpdates(ctx context.Context, stdout, stderr io.Writer) error {
	options := aptOptions()
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "apt-get", append(options, args...)...)
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "DEBIAN_FRONTEND=noninteractive")
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("apt-get %s: %w", args[0], err)
		}
		return nil
	}
	notListed := run("update")
	if err := run(aptUpgrade...); err != nil {
		return errors.Join(notListed, err)
	}
	return nil
}

var keepChangedConfig = []string{"--force-confdef", "--force-confold"}

var aptSettings = [][2]string{
	{"DPkg::Lock::Timeout", "600"},
	{"Dpkg::Use-Pty", "0"},
	{"Dpkg::Options::", keepChangedConfig[0]},
	{"Dpkg::Options::", keepChangedConfig[1]},
	{"APT::Update::Post-Invoke-Success::", "touch " + aptSuccessStamp},
}

func aptOptions() []string {
	options := []string{"-y"}
	for _, s := range aptSettings {
		options = append(options, "-o", s[0]+"="+s[1])
	}
	return options
}

func aptConfigFile() string {
	var file strings.Builder
	for _, s := range aptSettings {
		fmt.Fprintf(&file, "%s \"%s\";\n", s[0], s[1])
	}
	return file.String()
}

func (m *Machine) updates(ctx context.Context) (*deploykit.PendingUpdates, error) {
	simulated, err := output(ctx, "apt-get", append([]string{"-s", "-o", "Debug::NoLocking=1"}, aptUpgrade...)...)
	if err != nil {
		return nil, err
	}
	updates := &deploykit.PendingUpdates{Packages: parseAptInstalls(string(simulated))}
	if len(updates.Packages) > 0 {
		names := make([]string, len(updates.Packages))
		for i, p := range updates.Packages {
			names[i] = p.Name
		}
		policy, err := output(ctx, "apt-cache", append([]string{"policy"}, names...)...)
		if err != nil {
			return nil, err
		}
		secure := parseSecurityUpdates(string(policy))
		for _, p := range updates.Packages {
			p.Security = secure[p.Name]
		}
	}
	updates.CheckedAt, err = m.packagesListedAt()
	return updates, err
}

var aptInstall = regexp.MustCompile(`(?m)^Inst (\S+) (?:\[(\S+)\] )?\((\S+) `)

func parseAptInstalls(simulated string) []*deploykit.PackageUpgrade {
	packages := []*deploykit.PackageUpgrade{}
	for _, f := range aptInstall.FindAllStringSubmatch(simulated, -1) {
		packages = append(packages, &deploykit.PackageUpgrade{Name: f[1], Installed: f[2], Available: f[3]})
	}
	return packages
}

// apt lists a package's versions newest first and marks the installed one
// with ***, so a security update that a newer ordinary one hides is still
// above it: https://salsa.debian.org/apt-team/apt/-/blob/main/apt-private/private-show.cc
func parseSecurityUpdates(policy string) map[string]bool {
	secure := map[string]bool{}
	var name string
	var aboveInstalled bool
	for line := range strings.Lines(policy) {
		f := strings.Fields(line)
		switch {
		case len(f) == 0:
		case line[0] != ' ':
			name, aboveInstalled = strings.TrimSuffix(f[0], ":"), true
		case f[0] == "***":
			aboveInstalled = false
		case aboveInstalled && len(f) > 2 && strings.Contains(f[1], ":") && strings.Contains(f[2], "-security"):
			secure[name] = true
		}
	}
	return secure
}

var (
	aptPeriodicUpgrade = regexp.MustCompile(`(?m)^APT::Periodic::Unattended-Upgrade "(?:[1-9]\d*[smhd]?|always)";$`)
	aptPeriodicLists   = regexp.MustCompile(`(?m)^APT::Periodic::Update-Package-Lists "(?:[1-9]\d*[smhd]?|always)";$`)
	aptPeriodicOff     = regexp.MustCompile(`(?m)^APT::Periodic::Enable "0";$`)
	aptSecurityOrigin  = regexp.MustCompile(`(?m)^Unattended-Upgrade::(?:Allowed-Origins|Origins-Pattern):: ".*-security.*";$`)
)

func installsSecurityUpdates(config string) bool {
	return !aptPeriodicOff.MatchString(config) && aptPeriodicUpgrade.MatchString(config) && aptSecurityOrigin.MatchString(config)
}

func (m *Machine) packagesListedAt() (time.Time, error) {
	const lists = "/var/lib/apt/lists"
	var latest time.Time
	if listed, _ := filepath.Glob(m.path(lists + "/*Release")); len(listed) == 0 {
		return latest, nil
	}
	for _, name := range []string{aptSuccessStamp, lists} {
		info, err := os.Stat(m.path(name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return time.Time{}, err
		}
		if info.ModTime().After(latest) {
			latest = info.ModTime().UTC()
		}
	}
	return latest, nil
}

func isLocked(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	lock := syscall.Flock_t{Type: syscall.F_WRLCK}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &lock); err != nil {
		return false, fmt.Errorf("lock state of %s: %w", path, err)
	}
	return lock.Type != syscall.F_UNLCK, nil
}
