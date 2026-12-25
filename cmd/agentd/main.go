//go:build unix

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
	"github.com/deploykitdev/deploykit/linux"
	"github.com/deploykitdev/deploykit/ssh"
	"github.com/deploykitdev/deploykit/systemd"
)

var version = "dev"

const (
	stateDir = "/var/lib/deploykit-agent"

	keptOnUninstallDir = "/var/lib/deploykit-apps"

	reconcilerCloseTimeout = 5 * time.Second
)

func main() {
	err := run(context.Background(), os.Args, os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	if errors.Is(err, ssh.ErrUpgraded) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "deploykit-agent:", err)
		os.Exit(1)
	}
}

func run(
	ctx context.Context,
	args []string,
	getenv func(string) string,
	stdin io.Reader,
	stdout, stderr io.Writer,
) error {
	const usage = "usage: deploykit-agent run | setup <join> | connect --stdio | job-run <dir> | install-updates | version"
	if len(args) < 2 {
		return errors.New(usage)
	}
	paths, state, kept := ssh.DefaultPaths(), stateDir, keptOnUninstallDir
	if root := getenv("DEPLOYKIT_AGENT_ROOT"); root != "" {
		for _, p := range []*string{&paths.Config, &paths.Key, &paths.AuthorizedKeys, &paths.RootAuthorizedKeys, &paths.SSHCarrier, &paths.Bridge, &paths.Bin, &paths.Metrics, &paths.AppSpecs, &state, &kept} {
			*p = filepath.Join(root, *p)
		}
	}
	machine := linux.NewMachine()
	switch args[1] {
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "setup":
		if len(args) != 3 {
			return errors.New("usage: deploykit-agent setup <join>")
		}
		return ssh.NewAgent(paths, version, machine, nil, nil, nil, nil).Setup(ctx, args[2])
	case "connect":
		// sshd runs this for the deploykit user whatever it asked for; it
		// only ever bridges stdio to the agent.
		return ssh.Bridge(paths.Bridge, stdin, stdout)
	case "job-run":
		if len(args) != 3 {
			return errors.New("usage: deploykit-agent job-run <dir>")
		}
		// The unit's TERM reaches the job too; this process outlives it
		// to record the job's exit. Ignoring TERM instead would pass on
		// to the job through exec.
		signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
		return systemd.RunJob(ctx, machine, args[2])
	case ssh.InstallUpdatesCommand:
		return machine.InstallUpdates(ctx, stdout, stderr)
	case "run":
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		logger := slog.New(slog.NewTextHandler(stderr, nil))
		machine.Logger = logger
		jobs := systemd.NewJobRunner(machine, filepath.Join(state, "jobs"), paths.Bin)
		updater := systemd.NewAgentUpdater(machine, paths.Bin, state, version)
		updater.Logger = logger
		metrics := linux.NewMetricRecorder(paths.Metrics)
		metrics.Logger = logger
		if err := metrics.Open(); err != nil {
			return fmt.Errorf("open metrics: %w", err)
		}
		defer metrics.Close()
		engine := docker.NewEngine(cmp.Or(getenv("DOCKER_HOST"), docker.DefaultHost), filepath.Join(kept, "files"))
		if err := engine.Open(); err != nil {
			return err
		}
		defer engine.Close()
		machine.DockerVersion = engine.Version
		apps := deploykit.NewReconciler(engine, linux.NewAppRecordStore(filepath.Join(kept, "records")), linux.NewAppSpecStore(paths.AppSpecs))
		apps.Logger = logger
		if err := apps.Open(); err != nil {
			return err
		}
		agent := ssh.NewAgent(paths, version, machine, jobs, updater, metrics, apps)
		agent.Logger = logger
		defer closeWithin(reconcilerCloseTimeout, apps.Close)
		return agent.Run(ctx)
	}
	return fmt.Errorf("unknown command %q; %s", args[1], usage)
}

func closeWithin(timeout time.Duration, closeIt func() error) {
	closed := make(chan struct{})
	go func() {
		closeIt()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(timeout):
	}
}
