package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

func runLogout(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	contextFlag, err := parseContextFlag("deployctl logout", args, stderr)
	if err != nil {
		return err
	}
	if err := refuseEnvLogin(getenv); err != nil {
		return err
	}
	c, err := readConfig(getenv)
	if err != nil {
		return err
	}
	saved, err := savedTarget(c, chosenContext(getenv, contextFlag))
	if err != nil {
		return err
	}

	var ended error
	if saved.OwnsToken {
		ended = endToken(ctx, saved.login)
	}
	if err := updateConfig(getenv, func(c *config) error {
		delete(c.Contexts, saved.context)
		if c.Current == saved.context {
			c.Current = ""
		}
		return nil
	}); err != nil {
		return errors.Join(err, ended)
	}

	fmt.Fprintf(stdout, "Logged out of %s.\n", saved.URL)
	if !saved.OwnsToken {
		fmt.Fprintln(stdout, "The token still works, since you made it yourself. If nothing else uses it, delete it in the dashboard, under your account's API tokens.")
	}
	if len(c.Contexts) > 1 {
		fmt.Fprintln(stdout, "See your other contexts with: deployctl context")
	}
	return ended
}

func endToken(ctx context.Context, l login) error {
	err := l.client().DeleteCurrentAccessToken(context.WithoutCancel(ctx))
	if err == nil || http.APIErrorCode(err) == deploykit.EUNAUTHORIZED {
		return nil
	}
	return fmt.Errorf("couldn't end its token, so delete it in the dashboard, under your account's API tokens: %w", err)
}
