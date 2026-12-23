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

const usage = `usage: deployctl <command>

  login [url]              log in to a deploykit
  logout                   log out of it
  whoami                   show who you are logged in as, and where
  context                  list the deploykits you are logged in to
  context use <name>       switch to another one
  catalog check [app...]   check that apps follow the catalog's format
  catalog run <app>        run an app on this computer, to try it
  version                  print deployctl's version`

func main() {
	err := run(context.Background(), os.Args, os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	fmt.Fprintln(os.Stderr, printableLines(errorText(err)))
	os.Exit(1)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	if len(args) < 2 {
		return errors.New(usage)
	}
	switch args[1] {
	case "login":
		return runLogin(ctx, args[2:], getenv, stdin, stdout, stderr)
	case "logout":
		return runLogout(ctx, args[2:], getenv, stdout, stderr)
	case "whoami":
		return runWhoami(ctx, args[2:], getenv, stdout, stderr)
	case "context":
		return runContext(args[2:], getenv, stdout, stderr)
	case "catalog":
		return runCatalog(ctx, args[2:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, usage)
		return nil
	}
	return fmt.Errorf("unknown command %q\n%s", args[1], usage)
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
