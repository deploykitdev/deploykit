package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

func runWhoami(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	contextFlag, err := parseContextFlag("deployctl whoami", args, stderr)
	if err != nil {
		return err
	}
	t, err := findTarget(getenv, contextFlag)
	if err != nil {
		return err
	}
	user, err := t.client().FindCurrentUser(ctx)
	if http.APIErrorCode(err) == deploykit.EUNAUTHORIZED {
		return errLoginEnded(t, contextFlag)
	}
	if err != nil && t.context != "" {
		return explainPublicHTTP(err)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s at %s", printable(user.Email), t.URL)
	if t.context != "" && t.context != defaultContext {
		fmt.Fprintf(stdout, ", context %s", t.context)
	}
	fmt.Fprintln(stdout)
	return nil
}

func errLoginEnded(t target, contextFlag string) error {
	if t.context == "" {
		return errors.New("DEPLOYCTL_TOKEN isn't valid, or it has expired")
	}
	logIn := "deployctl login"
	if contextFlag != "" {
		logIn += " --context " + contextFlag
	}
	return fmt.Errorf("your login at %s has ended or expired. Run: %s", t.URL, logIn)
}
