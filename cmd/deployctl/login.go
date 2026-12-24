package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

const defaultContext = "default"

func runLogin(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	fs := newFlags("login", "[url]", "Log in to a deploykit. You approve the login in its dashboard.")
	contextFlag := fs.String("context", "", "Save this login under a `name`, to keep several")
	withToken := fs.Bool("with-token", false, "Read a token made in the dashboard, typed or piped in")
	insecureHTTP := fs.Bool("insecure-http", false, "Allow plain HTTP to a public address, exposing your token")
	urls, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(urls) > 1 {
		return fs.errUsage("give one address")
	}
	if err := refuseEnvLogin(getenv); err != nil {
		return err
	}

	c, err := readConfig(getenv)
	if err != nil {
		return err
	}
	place, err := chooseLoginPlace(c, urls, chosenContext(getenv, *contextFlag))
	if err != nil {
		return err
	}
	previous := place.login
	next := login{URL: place.URL, InsecureHTTP: *insecureHTTP || previous.InsecureHTTP, OrganizationID: previous.OrganizationID}

	if *withToken {
		next.Token, err = readToken(ctx, stdin.Reader, stderr)
	} else {
		next.Token, err = approveInDashboard(ctx, next, stdout)
		next.OwnsToken = true
	}
	if err != nil {
		return err
	}

	user, err := next.client().FindCurrentUser(ctx)
	err = explainUnreachable(err)
	if err == nil {
		err = saveLogin(getenv, place.context, next)
	}
	if err != nil {
		if next.OwnsToken {
			if endErr := endToken(ctx, next); endErr != nil {
				err = errors.Join(err, endErr)
			}
		}
		return err
	}

	done := "Logged in as " + strong(printable(user.Email))
	if place.context != defaultContext || len(c.Contexts) > 1 {
		done += ", now using context " + strong(place.context)
	}
	stdout.success(done)
	if previous.OwnsToken && previous.Token != next.Token {
		if err := endToken(ctx, previous); err != nil {
			stderr.warn(printableLines("The login this replaces is still valid: " + err.Error()))
		}
	}
	return nil
}

func chooseLoginPlace(c *config, urls []string, name string) (target, error) {
	if len(urls) == 0 && len(c.Contexts) == 0 {
		return target{}, &adviceError{problem: "which deploykit?", note: "give its address", command: "deployctl login <url>"}
	}
	if len(urls) == 0 {
		return savedTarget(c, name)
	}
	url, err := normalizeURL(urls[0])
	if err != nil {
		return target{}, err
	}
	if name == "" {
		if name, err = contextFor(c, url); err != nil {
			return target{}, err
		}
	}
	if err := checkContextName(name); err != nil {
		return target{}, err
	}
	if err := checkSameURL(c, name, url); err != nil {
		return target{}, err
	}
	place := target{context: name, login: c.Contexts[name]}
	place.URL = url
	return place, nil
}

func contextFor(c *config, url string) (string, error) {
	if len(c.Contexts) == 0 {
		return defaultContext, nil
	}
	if c.Contexts[c.Current].URL == url {
		return c.Current, nil
	}
	switch names := c.namesAt(url); len(names) {
	case 1:
		return names[0], nil
	case 0:
		return "", &adviceError{problem: "you're already logged in to " + c.Contexts[cmp.Or(c.Current, c.names()[0])].URL, note: "name this one to keep both", command: "deployctl login " + url + " --context <name>"}
	default:
		return "", &adviceError{problem: "several contexts are at " + url, note: "choose one with --context, from " + strings.Join(names, ", ")}
	}
}

func checkSameURL(c *config, name, url string) error {
	if saved, ok := c.Contexts[name]; ok && saved.URL != url {
		return &adviceError{problem: fmt.Sprintf("context %s is at %s", name, saved.URL), note: "choose another name, or log out of it first", command: "deployctl logout --context " + name}
	}
	return nil
}

func saveLogin(getenv func(string) string, name string, l login) error {
	return updateConfig(getenv, func(c *config) error {
		if err := checkSameURL(c, name, l.URL); err != nil {
			return err
		}
		c.Contexts[name] = l
		c.Current = name
		return nil
	})
}

func approveInDashboard(ctx context.Context, l login, stdout *terminal) (string, error) {
	client := l.client()
	started, err := client.StartDeviceLogin(ctx, deviceName())
	if http.APIErrorCode(err) == deploykit.ENOTFOUND {
		return "", &adviceError{problem: "this deploykit is too old to approve a login in its dashboard", note: "update it, or use --with-token"}
	}
	if err != nil {
		return "", explainUnreachable(err)
	}
	stdout.block("Open this page to approve the login", strong(l.URL+"/device?code="+url.QueryEscape(started.Code)))
	stdout.block("Check that it shows  " + strong(printable(started.Code)))
	deadline := time.Now().Add(started.Lifetime)
	stopWaiting := stdout.wait(func() string {
		return "Waiting for your approval, " + clock(time.Until(deadline)) + " left"
	}, stopHint)
	defer stopWaiting()

	giveUp := time.After(started.Lifetime)
	wait := started.PollInterval
	for {
		select {
		case <-ctx.Done():
			return "", plainError("login stopped")
		case <-giveUp:
			return "", errors.Join(errors.New("the login wasn't approved in time"), err)
		case <-time.After(wait):
		}
		var result deploykit.DeviceLoginResult
		result, err = client.CollectDeviceLogin(ctx, started.Secret)
		if err == nil && !result.Pending() {
			return result.Secret, nil
		}
		wait = started.PollInterval
		if refusal := (*http.APIError)(nil); errors.As(err, &refusal) {
			switch refusal.Code {
			case deploykit.EINTERNAL:
			case deploykit.ETOOMANYREQUESTS:
				wait = max(started.PollInterval, refusal.RetryAfter)
			default:
				return "", err
			}
		}
	}
}

func deviceName() string {
	host, err := os.Hostname()
	host = strings.TrimSpace(printable(host))
	if err != nil || host == "" {
		return "deployctl"
	}
	name := []rune("deployctl on " + host)
	return string(name[:min(len(name), deploykit.MaxAccessTokenNameLen)])
}

func readToken(ctx context.Context, stdin io.Reader, stderr *terminal) (string, error) {
	var line string
	var err error
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		stderr.prompt("Paste your token, it stays hidden:")
		line, err = readHidden(ctx, int(f.Fd()))
		stderr.lines("")
	} else {
		line, err = bufio.NewReader(io.LimitReader(stdin, 4<<10)).ReadString('\n')
		if errors.Is(err, io.EOF) {
			err = nil
		}
	}
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(line)
	if !deploykit.IsAccessTokenSecret(token) {
		return "", &adviceError{problem: "that isn't a deploykit token", note: "make one in the dashboard, under API tokens"}
	}
	return token, nil
}

func readHidden(ctx context.Context, fd int) (string, error) {
	before, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	type typed struct {
		line []byte
		err  error
	}
	done := make(chan typed, 1)
	go func() {
		line, err := term.ReadPassword(fd)
		done <- typed{line, err}
	}()
	select {
	case t := <-done:
		return string(t.line), t.err
	case <-ctx.Done():
		if err := term.Restore(fd, before); err != nil {
			return "", err
		}
		return "", plainError("login stopped")
	}
}

func explainUnreachable(err error) error {
	var unreachable *http.UnreachableError
	if !errors.As(err, &unreachable) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return plainError("stopped")
	}
	if refused := (http.PublicHTTPError{}); errors.As(err, &refused) {
		return &adviceError{problem: refused.Error(), note: "use an https:// address, or log in with --insecure-http to allow it"}
	}
	return &adviceError{problem: unreachable.Error(), note: "check the address, and that deploykit is running"}
}
