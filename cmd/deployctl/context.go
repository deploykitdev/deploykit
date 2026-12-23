package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

func runContext(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "use" {
		return runContextUse(args[1:], getenv, stdout, stderr)
	}
	fs := flag.NewFlagSet("deployctl context", flag.ContinueOnError)
	fs.SetOutput(stderr)
	names, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 0 {
		return errors.New("usage: deployctl context [use <name>]")
	}

	c, err := readConfig(getenv)
	if err != nil {
		return err
	}
	inUse := chosenContext(getenv, "")
	if inUse == "" {
		inUse = c.Current
	}
	if err := refuseEnvLogin(getenv); err != nil {
		inUse = ""
		fmt.Fprintln(stderr, "No context is in use, since DEPLOYCTL_URL or DEPLOYCTL_TOKEN is set.")
	} else if len(c.Contexts) == 0 {
		fmt.Fprintln(stdout, "You aren't logged in. Run: deployctl login <url>")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, name := range c.names() {
		mark := " "
		if name == inUse {
			mark = "*"
		}
		fmt.Fprintf(w, "%s %s\t%s\n", mark, name, c.Contexts[name].URL)
	}
	return w.Flush()
}

func runContextUse(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("deployctl context use", flag.ContinueOnError)
	fs.SetOutput(stderr)
	names, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("usage: deployctl context use <name>")
	}
	if err := refuseEnvLogin(getenv); err != nil {
		return err
	}

	var chosen target
	if err := updateConfig(getenv, func(c *config) error {
		if chosen, err = savedTarget(c, names[0]); err != nil {
			return err
		}
		c.Current = chosen.context
		return nil
	}); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Now using context %s, at %s.\n", chosen.context, chosen.URL)
	if fromEnv := getenv("DEPLOYCTL_CONTEXT"); fromEnv != "" && fromEnv != chosen.context {
		fmt.Fprintf(stderr, "DEPLOYCTL_CONTEXT is set, so this terminal stays on %s.\n", fromEnv)
	}
	return nil
}

func parseContextFlag(command string, args []string, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	contextFlag := fs.String("context", "", "`name` of the context to use, in place of the current one")
	names, err := parseArgs(fs, args)
	if err != nil {
		return "", err
	}
	if len(names) != 0 {
		return "", fmt.Errorf("usage: %s [--context <name>]", command)
	}
	return *contextFlag, nil
}
