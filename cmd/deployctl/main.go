package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode"

	"github.com/deploykitdev/deploykit"
)

var version = "dev"

var commands = []row{
	{"login [url]", "Log in to a deploykit"},
	{"logout", "Log out of it"},
	{"whoami", "Show who you are logged in as, and where"},
	{"context", "List the deploykits you are logged in to"},
	{"context use <name>", "Switch to another one"},
	{"catalog check [app...]", "Check that apps follow the catalog's format"},
	{"catalog run <app>", "Run an app on this computer, to try it"},
	{"version", "Print deployctl's version"},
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
	err := dispatch(ctx, args, getenv, stdin, stdout, stderr)
	if (err == nil || errors.Is(err, flag.ErrHelp)) && (stdout.started || stderr.started) {
		stdout.end()
	}
	return err
}

func dispatch(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr *terminal) error {
	if len(args) < 2 {
		printHelp(stdout)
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
	case "catalog":
		return runCatalog(ctx, args[2:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "help", "-h", "--help":
		printHelp(stdout)
		return nil
	}
	return &adviceError{fmt.Sprintf("there is no command %q", args[1]), "deployctl help"}
}

func printHelp(t *terminal) {
	t.block(strong("deployctl") + muted(" <command>"))
	t.block(t.table(commands))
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

func keepRunes(s string, keep func(rune) bool) string {
	return strings.Map(func(r rune) rune {
		if keep(r) {
			return r
		}
		return -1
	}, s)
}
