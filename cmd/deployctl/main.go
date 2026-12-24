package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/deploykitdev/deploykit"
)

var version = "dev"

type command struct{ name, arguments, about string }

var catalogCommands = []command{
	{"catalog check", "[app...]", "Check apps against the catalog's format"},
	{"catalog run", "<app>", "Try an app on this computer"},
	{"catalog logs", "<app>", "Follow the logs of an app you are trying"},
	{"catalog stop", "<app>", "Delete an app you tried, and its data"},
}

var serverCommands = []command{
	{"server", "", "List your servers"},
	{"server show", "<name>", "Show a server, its agent and its usage"},
	{"server options", "[region]", "List where and in what sizes you can make one"},
	{"server create", "[name]", "Make a server at a provider"},
	{"server add", "[name]", "Add a Linux server of your own"},
	{"server delete", "<name>", "Delete a server, or remove your own"},
}

var serverAgentCommands = []command{
	{"server agent install", "<name>", "Get a new command to install a server's agent"},
	{"server agent upgrade", "<name>", "Upgrade a server's agent now"},
}

var orgCommands = []command{
	{"org", "", "List your organizations"},
	{"org use", "<name>", "Switch to another organization"},
}

var commandGroups = [][]command{
	{
		{"login", "[url]", "Log in to a deploykit"},
		{"logout", "", "Log out of the current deploykit"},
		{"whoami", "", "Show who you are logged in as, and where"},
	},
	{
		{"context", "", "List your logins"},
		{"context use", "<name>", "Switch to another login"},
	},
	orgCommands,
	slices.Concat(serverCommands, serverAgentCommands),
	catalogCommands,
	{
		{"version", "", "Print the version"},
	},
}

func main() {
	err := run(context.Background(), os.Args, os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	t := newTerminal(os.Stderr, os.Getenv)
	t.fail(err)
	t.end()
	os.Exit(1)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, outw, errw io.Writer) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	stdout, stderr := newTerminal(outw, getenv), newTerminal(errw, getenv)
	err := dispatch(ctx, args, getenv, newInput(stdin, stderr), stdout, stderr)
	if (err == nil || errors.Is(err, flag.ErrHelp)) && (stdout.started || stderr.started) {
		stdout.end()
	}
	return err
}

func dispatch(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	if len(args) < 2 {
		printHelp(stdout, "deployctl", commandGroups...)
		return nil
	}
	switch args[1] {
	case "login":
		return runLogin(ctx, args[2:], getenv, stdin, stdout, stderr)
	case "logout":
		return runLogout(ctx, args[2:], getenv, stdout)
	case "whoami":
		return runWhoami(ctx, args[2:], getenv, stdout)
	case "context":
		return runContext(args[2:], getenv, stdout, stderr)
	case "org":
		return runOrg(ctx, args[2:], getenv, stdout, stderr)
	case "server":
		return runServer(ctx, args[2:], getenv, stdin, stdout, stderr)
	case "catalog":
		return runCatalog(ctx, args[2:], getenv, stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "help", "-h", "--help":
		printHelp(stdout, "deployctl", commandGroups...)
		return nil
	}
	return &adviceError{problem: fmt.Sprintf("there is no command %q", args[1]), command: "deployctl help"}
}

func errNoCommand(group, name, help string) error {
	exists := slices.ContainsFunc(slices.Concat(commandGroups...), func(c command) bool {
		return strings.HasPrefix(c.name+" ", group+" "+name+" ")
	})
	if exists || strings.HasPrefix(name, "-") {
		return &adviceError{problem: "flags go after the command", note: "put them at the end"}
	}
	return &adviceError{problem: fmt.Sprintf("there is no command %q", group+" "+name), command: help}
}

func printHelp(t *terminal, name string, groups ...[]command) {
	t.block(synopsis(strong(name), "<command>"))
	var rows []row
	for i, group := range groups {
		if i > 0 {
			rows = append(rows, row{})
		}
		for _, c := range group {
			rows = append(rows, row{synopsis(c.name, c.arguments), c.about})
		}
	}
	t.block(t.table(rows))
	t.block(muted("Add --help to a command for its flags."))
}

func errorText(err error) string {
	var e *deploykit.Error
	if errors.As(err, &e) {
		return e.Message()
	}
	return err.Error()
}

func printable(s string) string {
	return keepRunes(s, unicode.IsPrint)
}

func printableLines(s string) string {
	return keepRunes(s, func(r rune) bool { return r == '\n' || r == '\t' || unicode.IsPrint(r) })
}

var styleSequence = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func keepRunes(s string, keep func(rune) bool) string {
	return strings.Map(func(r rune) rune {
		if keep(r) {
			return r
		}
		return -1
	}, styleSequence.ReplaceAllString(s, ""))
}
