package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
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
	return &adviceError{problem: fmt.Sprintf("there is no command %q", "server agent "+args[0]), command: "deployctl server agent help"}
}

type portFlag struct{ port **int }

var _ flag.Value = portFlag{}

func (f portFlag) String() string { return "" }

func (f portFlag) Set(s string) error {
	port, err := strconv.Atoi(s)
	if err != nil {
		return errors.New("use a number")
	}
	*f.port = &port
	return nil
}

func runServerAdd(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	var wanted http.NewServerRequest
	fs := newOrgFlags("server add", "[name]", "Add a Linux server of your own. It shows a command to run on the server, which installs deploykit's agent.")
	fs.StringVar(&wanted.Address, "address", "", "The server's `IP`, so deploykit can connect to it too")
	fs.Var(portFlag{&wanted.SSHPort}, "ssh-port", "Connect over SSH on this `port`, not 22, or 0 for never")
	fs.Var(portFlag{&wanted.ListenPort}, "listen-port", "Have the agent listen on this `port`, such as 8722")
	noWait := fs.Bool("no-wait", false, "Don't wait for the agent to connect")
	asJSON := fs.Bool("json", false, jsonUsage+", without waiting for the agent")
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) > 1 {
		return fs.errUsage("name one server")
	}
	if len(names) == 0 && !stdin.interactive {
		return fs.errUsage("name the server")
	}
	if wanted.Address == "" && len(names) == 1 && (wanted.SSHPort != nil || wanted.ListenPort != nil) {
		return &adviceError{problem: "deploykit can only connect to a port at an address", note: "give the server's too, with --address"}
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		taken, err := o.serverNames(ctx)
		if err != nil {
			return err
		}
		if len(names) == 1 {
			wanted.Name = names[0]
			if problem := nameProblem(wanted.Name, taken); problem != "" {
				return errName(wanted.Name, problem)
			}
		} else {
			if wanted.Name, err = askName(ctx, stdin, taken, ""); err != nil {
				return err
			}
			if wanted.Address == "" {
				if wanted.Address, err = askAddress(ctx, stdin); err != nil {
					return err
				}
			}
		}
		s, err := o.client.CreateServer(context.WithoutCancel(ctx), o.ID, wanted)
		if err != nil {
			return err
		}
		return o.showInstall(ctx, s, *asJSON, *noWait, stdout, stderr)
	})
}

func askAddress(ctx context.Context, stdin *input) (string, error) {
	for {
		address, err := stdin.ask(ctx, "Public IP address "+muted("[none]")+":")
		if err != nil || address == "" {
			return "", err
		}
		if _, err := netip.ParseAddr(address); err == nil {
			return address, nil
		}
		stdin.t.warn("Enter an IPv4 or IPv6 address, or nothing")
	}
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
		return &adviceError{problem: "this server already has an agent", note: warning + " Add --yes to go ahead."}
	}
	stderr.warn(printable(warning))
	ok, err := stdin.confirm(ctx, "Go ahead?")
	if err != nil {
		return err
	}
	if !ok {
		return plainError("nothing was changed")
	}
	return nil
}

func (o *organization) showInstall(ctx context.Context, s *http.ServerResponse, asJSON, noWait bool, stdout, stderr *terminal) error {
	if asJSON {
		return stdout.json(s)
	}
	if s.Install == nil {
		return errors.New("deploykit didn't answer with an install command")
	}
	until := ""
	if !s.JoinExpiresAt.IsZero() {
		until = ". It works once, until " + s.JoinExpiresAt.Local().Format("15:04")
	}
	stdout.block("Run this on " + strong(s.Name) + " to install its agent" + until)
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
	_, err := o.watchServer(ctx, t, s, func(s *http.ServerResponse) (string, bool, error) {
		switch {
		case s.Status == deploykit.ServerReady:
			return "", true, nil
		case s.Status == deploykit.ServerFailed:
			return "", false, o.errServerFailed(s)
		case s.Status == deploykit.ServerDeleting:
			return "", false, errors.New("someone is deleting " + s.Name)
		case !s.JoinExpiresAt.IsZero() && time.Now().After(s.JoinExpiresAt):
			return "", false, &adviceError{problem: "the install command has expired", note: "get a new one", command: o.command("server agent install " + s.Name)}
		}
		return "Waiting for the agent on " + s.Name, false, nil
	})
	return explainStopped(err, "the command above still works")
}

func (o *organization) awaitCreated(ctx context.Context, t *terminal, s *http.ServerResponse) (*http.ServerResponse, error) {
	var runningSince time.Time
	s, err := o.watchServer(ctx, t, s, func(s *http.ServerResponse) (string, bool, error) {
		switch s.Status {
		case deploykit.ServerReady:
			return "", true, nil
		case deploykit.ServerFailed:
			return "", false, o.errServerFailed(s)
		case deploykit.ServerDeleting:
			return "", false, errors.New("someone is deleting " + s.Name)
		case deploykit.ServerStarting:
			return withAttempts("Starting "+s.Name, s), false, nil
		case deploykit.ServerRunning:
			if runningSince.IsZero() {
				runningSince = time.Now()
			}
			if time.Since(runningSince) > agentInstallTime {
				return "", false, &adviceError{
					problem: fmt.Sprintf("the agent on %s didn't connect within %.0f minutes", s.Name, agentInstallTime.Minutes()),
					note:    "install it by hand",
					command: o.command("server agent install " + s.Name),
				}
			}
			return "Installing the agent on " + s.Name, false, nil
		}
		return withAttempts("Creating "+s.Name, s), false, nil
	})
	return s, explainStopped(err, "deploykit is still setting up "+s.Name)
}

func explainStopped(err error, meanwhile string) error {
	if errors.Is(err, errStoppedWaiting) {
		return plainError("stopped waiting. " + strings.ToUpper(meanwhile[:1]) + meanwhile[1:])
	}
	return err
}

func (o *organization) errServerFailed(s *http.ServerResponse) error {
	problem := "couldn't create " + s.Name
	if s.Problem != nil {
		problem += "\n" + s.Problem.Message
	}
	return &adviceError{problem: problem, note: "delete it before you try again", command: o.command("server delete " + s.Name)}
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

const agentUpgradeTime = 5 * time.Minute

func (o *organization) awaitUpgraded(ctx context.Context, t *terminal, before *http.ServerResponse, version string) error {
	since := time.Now()
	_, err := o.watchServer(ctx, t, before, func(s *http.ServerResponse) (string, bool, error) {
		switch {
		case s.Connected && s.AgentVersion == version:
			return "", true, nil
		case s.Connected && !s.ConnectedAt.Equal(before.ConnectedAt):
			return "", false, fmt.Errorf("the new agent on %s didn't work, so it went back to %s", s.Name, s.AgentVersion)
		case time.Since(since) > agentUpgradeTime:
			return "", false, fmt.Errorf("the agent on %s didn't come back within %.0f minutes", s.Name, agentUpgradeTime.Minutes())
		}
		return "Waiting for the agent on " + s.Name, false, nil
	})
	return explainStopped(err, "the upgrade goes on")
}
