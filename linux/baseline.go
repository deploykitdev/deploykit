//go:build unix

package linux

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

const (
	scriptFetchTimeout = 2 * time.Minute

	aptUpdatesPackage = "unattended-upgrades"
	aptUpdatesCommand = "unattended-upgrade"
	aptUpdatesConfig  = "/etc/apt/apt.conf.d/zz-deploykit"
	timeSyncPackage   = "systemd-timesyncd"
	dpkgFrontendLock  = "/var/lib/dpkg/lock-frontend"
	aptListsLock      = "/var/lib/apt/lists/lock"
	dpkgInterrupted   = "/var/lib/dpkg/updates/[0-9]*"

	generatedFromInitScript = "# /run/systemd/generator"
)

var saidDiskIsFull = regexp.MustCompile(`No space left on device|You don't have enough free space`)

var (
	dockerServices = []string{"docker.service", "snap.docker.dockerd.service"}
	timeServices   = []string{"chrony.service", "chronyd.service", "ntpsec.service", "ntp.service", "ntpd.service", "openntpd.service", "systemd-timesyncd.service"}
	aptTimers      = []string{"apt-daily.timer", "apt-daily-upgrade.timer"}
	packageLocks   = []string{dpkgFrontendLock, aptListsLock}
)

var _ deploykit.BaselineChecker = (*Machine)(nil)

func (m *Machine) CheckBaseline(ctx context.Context, item deploykit.BaselineItem, want deploykit.BaselineWant) (deploykit.BaselineState, error) {
	ctx, cancel := context.WithTimeout(ctx, m.ReadTimeout)
	defer cancel()
	finding, err := m.findBaseline(ctx, item, want)
	if err != nil || finding != deploykit.BaselineWrong {
		return finding, err
	}
	for _, lock := range packageLocks {
		if busy, err := isLocked(m.path(lock)); err != nil {
			return "", err
		} else if busy {
			return deploykit.BaselineWaiting, nil
		}
	}
	return deploykit.BaselineWrong, nil
}

func (m *Machine) findBaseline(ctx context.Context, item deploykit.BaselineItem, want deploykit.BaselineWant) (deploykit.BaselineState, error) {
	switch {
	case item == deploykit.BaselineDocker && want == deploykit.BaselineOn:
		switch {
		case m.dockerAnswers(ctx):
			return deploykit.BaselineOK, nil
		case isStarting(ctx, dockerServices):
			return deploykit.BaselineWaiting, nil
		}
		return deploykit.BaselineWrong, nil
	case item == deploykit.BaselineSecurityUpdates && hasCommand("apt-get"):
		on, err := installsSecurityUpdatesDaily(ctx)
		if err != nil {
			return "", err
		}
		if want == deploykit.BaselineOff {
			return rightIf(!on), nil
		}
		interrupted, err := filepath.Glob(m.path(dpkgInterrupted))
		return rightIf(on && len(interrupted) == 0), err
	case item == deploykit.BaselineTimeSync && want == deploykit.BaselineOn:
		switch {
		case isContainer(ctx):
			return deploykit.BaselineNotNeeded, nil
		case isAnyActive(ctx, timeServices):
			return deploykit.BaselineOK, nil
		case installedService(ctx, timeServices) == "" && !hasCommand("apt-get"):
			return deploykit.BaselineUnsupported, nil
		}
		return deploykit.BaselineWrong, nil
	}
	return deploykit.BaselineUnsupported, nil
}

func rightIf(right bool) deploykit.BaselineState {
	if right {
		return deploykit.BaselineOK
	}
	return deploykit.BaselineWrong
}

func (m *Machine) FixBaseline(ctx context.Context, item deploykit.BaselineItem, want deploykit.BaselineWant, output io.Writer) error {
	said := &bytes.Buffer{}
	fix := &baselineFix{m: m, ctx: ctx, output: io.MultiWriter(output, said)}
	problem, err := fix.run(item, want)
	if err == nil {
		return nil
	}
	if saidDiskIsFull.Match(said.Bytes()) || errors.Is(err, syscall.ENOSPC) {
		problem = deploykit.BaselineNoSpace
	}
	return &deploykit.BaselineFixError{Problem: problem, Err: err}
}

type baselineFix struct {
	m      *Machine
	ctx    context.Context
	output io.Writer
}

func (f *baselineFix) run(item deploykit.BaselineItem, want deploykit.BaselineWant) (deploykit.BaselineProblem, error) {
	if want == deploykit.BaselineOn {
		f.finishInstalls()
	}
	switch {
	case item == deploykit.BaselineDocker && want == deploykit.BaselineOn:
		return f.docker()
	case item == deploykit.BaselineSecurityUpdates && (want == deploykit.BaselineOn || want == deploykit.BaselineOff):
		return f.securityUpdates(want == deploykit.BaselineOn)
	case item == deploykit.BaselineTimeSync && want == deploykit.BaselineOn:
		return f.timeSync()
	}
	return deploykit.BaselineConfigFailed, fmt.Errorf("can't make %q %q", item, want)
}

func (f *baselineFix) docker() (deploykit.BaselineProblem, error) {
	f.unmask(append(dockerServices, "docker.socket")...)
	if installedService(f.ctx, dockerServices) == "" {
		if err := f.installDocker(); err != nil {
			return deploykit.BaselineInstallFailed, err
		}
	}
	service := installedService(f.ctx, dockerServices)
	if service == "" {
		return deploykit.BaselineInstallFailed, errors.New("Docker's installer left no service to start")
	}
	if err := f.start(service); err != nil {
		return deploykit.BaselineStartFailed, err
	}
	if !f.within(f.m.ServiceStarts, func() bool { return f.m.dockerAnswers(f.ctx) }) {
		return deploykit.BaselineStartFailed, fmt.Errorf("%s started, but Docker doesn't answer", service)
	}
	return "", nil
}

func (m *Machine) dockerAnswers(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := m.DockerVersion(ctx)
	return err == nil
}

func (f *baselineFix) installDocker() error {
	dir, err := os.MkdirTemp("", "deploykit-docker-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	script, aptConfig := filepath.Join(dir, "install.sh"), filepath.Join(dir, "apt.conf")
	if err := f.fetch(f.m.DockerInstallURL, script); err != nil {
		return err
	}
	if err := os.WriteFile(aptConfig, []byte(aptConfigFile()), 0o600); err != nil {
		return err
	}
	return f.command([]string{"APT_CONFIG=" + aptConfig}, "sh", script)
}

func (f *baselineFix) fetch(url, path string) error {
	ctx, cancel := context.WithTimeout(f.ctx, scriptFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func (f *baselineFix) securityUpdates(on bool) (deploykit.BaselineProblem, error) {
	if on && !hasCommand(aptUpdatesCommand) {
		if err := f.install(aptUpdatesPackage); err != nil {
			return deploykit.BaselineInstallFailed, err
		}
	}
	if err := f.m.write(f.ctx, aptUpdatesConfig, securityUpdatesConfig(on)); err != nil {
		return deploykit.BaselineConfigFailed, err
	}
	if on {
		f.unmask(aptTimers...)
		for _, timer := range aptTimers {
			if err := f.start(timer); err != nil {
				return deploykit.BaselineStartFailed, err
			}
		}
	}
	if is, err := installsSecurityUpdatesDaily(f.ctx); err != nil {
		return deploykit.BaselineConfigFailed, err
	} else if is != on {
		return deploykit.BaselineConfigFailed, fmt.Errorf("another file in apt's configuration overrules %s", aptUpdatesConfig)
	}
	return "", nil
}

func securityUpdatesConfig(on bool) string {
	if !on {
		return "APT::Periodic::Unattended-Upgrade \"0\";\n"
	}
	return `APT::Periodic::Enable "1";
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
Unattended-Upgrade::Origins-Pattern:: "origin=${distro_id},codename=${distro_codename}-security";
Unattended-Upgrade::Origins-Pattern:: "origin=${distro_id},archive=${distro_codename}-security";
`
}

func (f *baselineFix) timeSync() (deploykit.BaselineProblem, error) {
	f.unmask(timeServices...)
	if installedService(f.ctx, timeServices) == "" {
		if err := f.install(timeSyncPackage); err != nil {
			return deploykit.BaselineInstallFailed, err
		}
	}
	service := installedService(f.ctx, timeServices)
	if service == "" {
		return deploykit.BaselineInstallFailed, errors.New("no time service was installed")
	}
	if err := f.start(service); err != nil {
		return deploykit.BaselineStartFailed, err
	}
	if !isAnyActive(f.ctx, []string{service}) {
		return deploykit.BaselineStartFailed, fmt.Errorf("%s doesn't stay up", service)
	}
	return "", nil
}

func (f *baselineFix) install(name string) error {
	notListed := f.apt("update")
	if err := f.apt("install", name); err != nil {
		return errors.Join(notListed, err)
	}
	return nil
}

func (f *baselineFix) finishInstalls() {
	if hasCommand("dpkg") {
		f.command(nil, "dpkg", append(keepChangedConfig, "--configure", "-a")...)
	}
}

func (f *baselineFix) apt(args ...string) error {
	return f.command(nil, "apt-get", append(aptOptions(), args...)...)
}

func (f *baselineFix) command(env []string, name string, args ...string) error {
	cmd := exec.CommandContext(f.ctx, name, args...)
	cmd.Env = append(append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"), env...)
	cmd.Stdout, cmd.Stderr = f.output, f.output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (f *baselineFix) unmask(units ...string) {
	for _, unit := range units {
		if out, _ := output(f.ctx, "systemctl", "is-enabled", unit); strings.TrimSpace(string(out)) == "masked" {
			f.command(nil, "systemctl", "unmask", unit)
		}
	}
}

func (f *baselineFix) start(unit string) error {
	output(f.ctx, "systemctl", "reset-failed", unit)
	ctx, cancel := context.WithTimeout(f.ctx, f.m.ServiceStarts)
	defer cancel()
	inTime := *f
	inTime.ctx = ctx
	return inTime.command(nil, "systemctl", "enable", "--now", unit)
}

func (f *baselineFix) within(limit time.Duration, isDone func() bool) bool {
	for deadline := time.Now().Add(limit); ; {
		if isDone() {
			return true
		}
		if time.Now().After(deadline) || f.ctx.Err() != nil {
			return false
		}
		select {
		case <-f.ctx.Done():
		case <-time.After(limit / 60):
		}
	}
}

func installsSecurityUpdatesDaily(ctx context.Context) (bool, error) {
	config, err := output(ctx, "apt-config", "dump")
	if err != nil {
		return false, err
	}
	if !hasCommand(aptUpdatesCommand) || !installsSecurityUpdates(string(config)) || !aptPeriodicLists.Match(config) {
		return false, nil
	}
	for _, timer := range aptTimers {
		if _, err := output(ctx, "systemctl", "is-enabled", timer); err != nil {
			return false, nil
		}
		if !isAnyActive(ctx, []string{timer}) {
			return false, nil
		}
	}
	return true, nil
}

func hasCommand(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func isContainer(ctx context.Context) bool {
	_, err := output(ctx, "systemd-detect-virt", "--container", "--quiet")
	return err == nil
}

func isAnyActive(ctx context.Context, units []string) bool {
	_, err := output(ctx, "systemctl", append([]string{"is-active"}, units...)...)
	return err == nil
}

func isStarting(ctx context.Context, units []string) bool {
	states, _ := output(ctx, "systemctl", append([]string{"is-active"}, units...)...)
	return strings.Contains(string(states), "activating")
}

func installedService(ctx context.Context, units []string) string {
	for _, unit := range units {
		if file, err := output(ctx, "systemctl", "cat", unit); err == nil && !bytes.HasPrefix(file, []byte(generatedFromInitScript)) {
			return unit
		}
	}
	return ""
}

func (m *Machine) write(ctx context.Context, name, content string) error {
	sum := sha256.Sum256([]byte(content))
	return m.Put(ctx, &deploykit.Upload{Path: m.path(name), Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]), Body: strings.NewReader(content)})
}

type BaselineStore struct {
	path string
}

var _ deploykit.BaselineStore = (*BaselineStore)(nil)

func NewBaselineStore(path string) *BaselineStore { return &BaselineStore{path: path} }

func (s *BaselineStore) LoadBaseline() (*deploykit.BaselineRecord, error) {
	var record deploykit.BaselineRecord
	err := loadJSON(s.path, &record)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (s *BaselineStore) SaveBaseline(record *deploykit.BaselineRecord) error {
	return saveJSON(s.path, record)
}
