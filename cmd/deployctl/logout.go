package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

func runLogout(ctx context.Context, args []string, getenv func(string) string, stdout *terminal) error {
	contextFlag, err := parseContextFlag("logout", "Log out, and forget the login on this computer.", args, stdout)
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

	place := saved.URL
	if len(c.Contexts) > 1 {
		place = strong(saved.context) + " at " + saved.URL
	}
	done := []string{stdout.marked(good("✓"), "Logged out of "+place)}
	if len(c.Contexts) > 1 && saved.context == c.Current {
		next := "<name>"
		if others := slices.DeleteFunc(c.names(), func(name string) bool { return name == saved.context }); len(others) == 1 {
			next = others[0]
		}
		done = append(done, "  Switch to another login", "  "+runLine("deployctl context use "+next))
	}
	stdout.block(done...)
	if !saved.OwnsToken {
		stdout.block(stdout.text("The token still works, since you made it yourself. If nothing else uses it, delete it in the dashboard, under API tokens."))
	}
	return ended
}

func endToken(ctx context.Context, l login) error {
	err := l.client().DeleteCurrentAccessToken(context.WithoutCancel(ctx))
	if err == nil || http.APIErrorCode(err) == deploykit.EUNAUTHORIZED {
		return nil
	}
	return fmt.Errorf("couldn't end its token, so delete it in the dashboard, under API tokens: %w", err)
}
