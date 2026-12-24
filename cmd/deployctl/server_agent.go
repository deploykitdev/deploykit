package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

func runServerAgent(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	if len(args) == 0 {
		printHelp(stdout, "deployctl server agent", serverAgentCommands)
		return nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		printHelp(stdout, "deployctl server agent", serverAgentCommands)
		return nil
	case "install":
		return runServerAgentInstall(ctx, args[1:], getenv, stdin, stdout, stderr)
	case "upgrade":
		return runServerAgentUpgrade(ctx, args[1:], getenv, stdout, stderr)
	}
	return errNoCommand("server agent", args[0], nil, "deployctl server agent help")
}

func runServerAgentInstall(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	fs := newOrgFlags("server agent install", "<name>", "Get a new command to install a server's agent. Any command from before stops working.")
	yes := fs.Bool("yes", false, "Don't ask before cutting off the agent it has")
	noWait := fs.Bool("no-wait", false, "Don't wait for the agent to connect")
	asJSON := fs.Bool("json", false, jsonUsage+", without waiting for the agent")
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fs.errUsage("name one server")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		s, err := o.findServer(ctx, names[0])
		if err != nil {
			return err
		}
		switch s.Status {
		case deploykit.ServerFailed:
			return &adviceError{problem: "a failed server can't get an agent", command: o.command("server show " + s.Name)}
		case deploykit.ServerDeleting:
			return errors.New("someone is deleting " + s.Name)
		}
		if s.Status == deploykit.ServerReady && !*yes {
			if err := confirmCutOff(ctx, o, s, stdin, stderr); err != nil {
				return err
			}
		}
		if s, err = o.client.ReissueJoin(context.WithoutCancel(ctx), o.ID, s.ID); err != nil {
			return err
		}
		return o.showInstall(ctx, s, *asJSON, *noWait, stdout, stderr)
	})
}

func confirmCutOff(ctx context.Context, o *organization, s *http.ServerResponse, stdin *input, stderr *terminal) error {
	warning := fmt.Sprintf("This cuts off the agent %s has now. The server can't run anything for deploykit until you run the new command on it.", s.Name+o.place())
	if !stdin.interactive {
		return errNeedsYes("this server already has an agent", warning)
	}
	stderr.warn(printable(warning))
	return stdin.confirm(ctx, "Go ahead?", "nothing was changed")
}

func (o *organization) showInstall(ctx context.Context, s *http.ServerResponse, asJSON, noWait bool, stdout, stderr *terminal) error {
	if asJSON {
		return stdout.json(s)
	}
	if s.Install == nil {
		return errors.New("deploykit didn't answer with an install command")
	}
	stdout.block("Run this on " + strong(s.Name) + " to install its agent. It works once, until " + s.JoinExpiresAt.Local().Format("15:04"))
	stdout.block(printable(cmp.Or(s.Install.OneLiner, s.Install.OfflineOneLiner)))
	if noWait {
		return nil
	}
	if err := o.awaitInstalled(ctx, stderr, s); err != nil {
		return err
	}
	stdout.success(strong(s.Name) + " is ready")
	return nil
}

func (o *organization) awaitInstalled(ctx context.Context, t *terminal, s *http.ServerResponse) error {
	_, err := o.watchServer(ctx, t, s, "The command above still works", func(s *http.ServerResponse) (string, bool, error) {
		if done, err := o.settled(s); done || err != nil {
			return "", done, err
		}
		if !s.JoinExpiresAt.IsZero() && time.Now().After(s.JoinExpiresAt) {
			return "", false, &adviceError{problem: "the install command has expired", note: "get a new one", command: o.command("server agent install " + s.Name)}
		}
		return "Waiting for the agent on " + s.Name, false, nil
	})
	return err
}

func runServerAgentUpgrade(ctx context.Context, args []string, getenv func(string) string, stdout, stderr *terminal) error {
	fs := newOrgFlags("server agent upgrade", "<name>", "Upgrade a server's agent to deploykit's version now. deploykit usually does it on its own.")
	noWait := fs.Bool("no-wait", false, noWaitUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fs.errUsage("name one server")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		s, err := o.findServer(ctx, names[0])
		if err != nil {
			return err
		}
		release, err := o.client.FindAgentRelease(ctx)
		if err != nil {
			return err
		}
		version := printable(release.Version)
		if s.Connected && s.AgentVersion == release.Version {
			stdout.success(strong(s.Name) + " already runs agent " + version)
			return nil
		}
		sending := &stages{t: stderr, hint: stopHint}
		sending.show("Sending agent " + version + " to " + s.Name)
		err = o.client.UpgradeAgent(ctx, o.ID, s.ID)
		sending.end()
		if err != nil {
			return err
		}
		if *noWait {
			stdout.success("Upgrading the agent on " + strong(s.Name))
			return nil
		}
		if err := o.awaitUpgraded(ctx, stderr, s, release.Version); err != nil {
			return err
		}
		stdout.success(strong(s.Name) + " runs agent " + version)
		return nil
	})
}

func (o *organization) awaitUpgraded(ctx context.Context, t *terminal, before *http.ServerResponse, version string) error {
	since := time.Now()
	_, err := o.watchServer(ctx, t, before, "The upgrade goes on", func(s *http.ServerResponse) (string, bool, error) {
		switch {
		case s.Connected && s.AgentVersion == version:
			return "", true, nil
		case s.Connected && !s.ConnectedAt.Equal(before.ConnectedAt):
			return "", false, fmt.Errorf("the new agent on %s didn't work, so it went back to %s", s.Name, s.AgentVersion)
		case time.Since(since) > deploykit.AgentUpgradeTimeout:
			return "", false, fmt.Errorf("the agent on %s didn't come back within %.0f minutes", s.Name, deploykit.AgentUpgradeTimeout.Minutes())
		}
		return "Waiting for the agent on " + s.Name, false, nil
	})
	return err
}
