package main

import (
	"cmp"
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

var flagOfField = map[string]string{
	"connectionId": "--connection",
	"region":       "--region",
	"size":         "--size",
	"address":      "--address",
	"sshPort":      "--ssh-port",
	"listenPort":   "--listen-port",
}

func explainRefusedValues(err error) error {
	refusal := (*http.APIError)(nil)
	if !errors.As(err, &refusal) || len(refusal.Fields) == 0 {
		return err
	}
	advice := &adviceError{problem: "deploykit refused these values"}
	for _, f := range refusal.Fields {
		advice.details = append(advice.details, row{cmp.Or(flagOfField[f.Field], printable(f.Field)), printableLines(f.Message)})
	}
	return advice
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
