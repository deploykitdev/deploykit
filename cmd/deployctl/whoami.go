package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

func runWhoami(ctx context.Context, args []string, getenv func(string) string, stdout *terminal) error {
	contextFlag, err := parseContextFlag("whoami", "Show who you are logged in as, and where.", args, stdout)
	if err != nil {
		return err
	}
	t, err := findTarget(getenv, contextFlag)
	if err != nil {
		return err
	}
	user, err := t.client().FindCurrentUser(ctx)
	if err != nil {
		return explainFailure(t, contextFlag, err)
	}
	where := " at " + t.URL
	if t.context != "" && t.context != defaultContext {
		where += ", context " + t.context
	}
	stdout.block(strong(printable(user.Email)) + where)
	return nil
}

func explainFailure(t target, contextFlag string, err error) error {
	if http.APIErrorCode(err) == deploykit.EUNAUTHORIZED {
		return errLoginEnded(t, contextFlag)
	}
	if refused := (http.PublicHTTPError{}); t.context == "" && errors.As(err, &refused) {
		return &adviceError{problem: refused.Error(), note: "use an https:// address"}
	}
	return explainUnreachable(err)
}

func errLoginEnded(t target, contextFlag string) error {
	if t.context == "" {
		return errors.New("DEPLOYCTL_TOKEN isn't valid, or it has expired")
	}
	logIn := "deployctl login"
	if contextFlag != "" {
		logIn += " --context " + contextFlag
	}
	return &adviceError{problem: fmt.Sprintf("your login at %s has ended or expired", t.URL), command: logIn}
}
