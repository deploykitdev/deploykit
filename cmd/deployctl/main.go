package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/deploykitdev/deploykit"
)

var version = "dev"

const usage = `usage: deployctl <command>

  catalog check [app...]   check that apps follow the catalog's format
  catalog run <app>        run an app on this computer, to try it
  version                  print deployctl's version`

func main() {
	err := run(context.Background(), os.Args, os.Stdout, os.Stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	fmt.Fprintln(os.Stderr, errorText(err))
	os.Exit(1)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	if len(args) < 2 {
		return errors.New(usage)
	}
	switch args[1] {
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
