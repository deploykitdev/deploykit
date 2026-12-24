package main

import "fmt"

const contextUsage = "Use the login with this `name`, not the current one"

func runContext(args []string, getenv func(string) string, stdout, stderr *terminal) error {
	if len(args) > 0 && args[0] == "use" {
		return runContextUse(args[1:], getenv, stdout, stderr)
	}
	fs := newFlags("context", "", "List your logins. ● marks the one commands use.")
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	c, err := readConfig(getenv)
	if err != nil {
		return err
	}
	if len(names) != 0 {
		next := "deployctl help"
		if _, ok := c.Contexts[names[0]]; ok {
			next = "deployctl context use " + names[0]
		}
		return &adviceError{problem: fmt.Sprintf("there is no command %q", "context "+names[0]), command: next}
	}
	inUse := chosenContext(getenv, "")
	if inUse == "" {
		inUse = c.Current
	}
	if err := refuseEnvLogin(getenv); err != nil {
		inUse = ""
		stderr.warn("No context is in use, since DEPLOYCTL_URL or DEPLOYCTL_TOKEN is set")
	} else if len(c.Contexts) == 0 {
		stdout.block("You aren't logged in", runLine("deployctl login <url>"))
		return nil
	}
	var rows []row
	for _, name := range c.names() {
		if url := c.Contexts[name].URL; name == inUse {
			rows = append(rows, row{strong("● " + name), url})
		} else {
			rows = append(rows, row{"  " + name, muted(url)})
		}
	}
	if len(rows) > 0 {
		stdout.block(stdout.table(rows))
	}
	return nil
}

func runContextUse(args []string, getenv func(string) string, stdout, stderr *terminal) error {
	fs := newFlags("context use", "<name>", "Switch to another login.")
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fs.errUsage("name one context")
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
	stdout.success("Now using context " + strong(chosen.context) + " at " + chosen.URL)
	if fromEnv := getenv("DEPLOYCTL_CONTEXT"); fromEnv != "" && fromEnv != chosen.context {
		stderr.warn("DEPLOYCTL_CONTEXT is set, so this terminal stays on " + printable(fromEnv))
	}
	return nil
}

func parseContextFlag(command, about string, args []string, stdout *terminal) (string, error) {
	fs := newFlags(command, "", about)
	contextFlag := fs.String("context", "", contextUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return "", err
	}
	if len(names) != 0 {
		return "", fs.errUsage(fmt.Sprintf("%q takes no arguments", command))
	}
	return *contextFlag, nil
}
