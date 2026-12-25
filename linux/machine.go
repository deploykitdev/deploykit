//go:build unix

package linux

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.Machine = (*Machine)(nil)

type Machine struct {
	KillDelay time.Duration

	WaitDelay time.Duration

	ReadTimeout time.Duration

	DockerVersion    func(context.Context) (string, error)
	DockerInstallURL string
	ServiceStarts    time.Duration

	Root   string
	Logger *slog.Logger
}

func NewMachine() *Machine {
	return &Machine{
		KillDelay:   2 * time.Second,
		WaitDelay:   5 * time.Second,
		ReadTimeout: 30 * time.Second,
		Root:        "/",

		DockerInstallURL: "https://get.docker.com",
		ServiceStarts:    time.Minute,

		Logger: slog.New(slog.DiscardHandler),
	}
}

func (m *Machine) Info(ctx context.Context) (*deploykit.AgentInfo, error) {
	host, err := os.Hostname()
	if err != nil {
		return nil, fmt.Errorf("hostname: %w", err)
	}
	info := &deploykit.AgentInfo{Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH}
	if b, err := os.ReadFile(m.path("/etc/os-release")); err == nil {
		for line := range strings.SplitSeq(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
				info.OS = strings.Trim(v, `"`)
			}
		}
	}
	if b, err := os.ReadFile(m.path("/proc/sys/kernel/osrelease")); err == nil {
		info.Kernel = strings.TrimSpace(string(b))
	}
	if m.DockerVersion != nil {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if v, err := m.DockerVersion(ctx); err == nil {
			info.Docker = v
		}
	}
	return info, nil
}

func (m *Machine) Exec(ctx context.Context, argv []string, stdout, stderr io.Writer) (int, error) {
	if len(argv) == 0 {
		return 0, deploykit.Errorf(deploykit.EINVALID, "Give a command to run.")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = m.WaitDelay
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("%w: %w", errNotStarted, err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(m.KillDelay):
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	// ErrWaitDelay means a child kept the output open after the process
	// exited, whose exit is what counts.
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) {
		return 0, fmt.Errorf("wait: %w", err)
	}
	return cmd.ProcessState.ExitCode(), nil
}

var errNotStarted = deploykit.Errorf(deploykit.EINVALID, "The command couldn't be started.")

func (m *Machine) Put(ctx context.Context, upload *deploykit.Upload) error {
	if !filepath.IsAbs(upload.Path) {
		return deploykit.Errorf(deploykit.EINVALID, "Give an absolute path.")
	}
	mode := upload.Mode
	if mode == 0 {
		mode = 0o644
	}
	f, err := os.CreateTemp(filepath.Dir(upload.Path), ".dk-put-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(upload.Body, upload.Size+1))
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", upload.Path, err)
	}
	if n != upload.Size || hex.EncodeToString(h.Sum(nil)) != upload.SHA256 {
		return errMismatch
	}
	if err := os.Rename(f.Name(), upload.Path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(upload.Path))
}

var errMismatch = deploykit.Errorf(deploykit.EINVALID, "The file doesn't match its size and SHA-256.")

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
