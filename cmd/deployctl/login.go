package main

import (
	"bufio"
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

func runLogin(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr *terminal) error {
	fs := newFlags("deployctl login [url]", "Log in to a deploykit. You approve the login in its dashboard.")
	contextFlag := fs.String("context", "", "`name` to save this login under, to keep several (the first is called default)")
	withToken := fs.Bool("with-token", false, "read a token made in the dashboard, typed or from standard input, instead of approving this login there")
	insecureHTTP := fs.Bool("insecure-http", false, "allow plain HTTP to a public address, where anyone on the way can read your token")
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
	next := login{URL: place.URL, InsecureHTTP: *insecureHTTP || previous.InsecureHTTP}

	if *withToken {
		next.Token, err = readToken(ctx, stdin, stderr)
	} else {
		next.Token, err = approveInDashboard(ctx, next, stdout)
		next.OwnsToken = true
	}
	if err != nil {
		return explainPublicHTTP(err)
	}

	user, err := next.client().FindCurrentUser(ctx)
	if err == nil {
		err = saveLogin(getenv, place.context, next)
	}
	if err != nil {
		if next.OwnsToken {
			err = errors.Join(err, endToken(ctx, next))
		}
		return explainPublicHTTP(err)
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
		return target{}, &adviceError{"which deploykit? Give its address", "deployctl login https://deploykit.example.com"}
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
		return "", &adviceError{"you are logged in to another deploykit already. Name this one to keep both", "deployctl login " + url + " --context <name>"}
	default:
		return "", fmt.Errorf("several contexts are at %s: choose one with --context, from %s", url, strings.Join(names, ", "))
	}
}

func checkSameURL(c *config, name, url string) error {
	if saved, ok := c.Contexts[name]; ok && saved.URL != url {
		return &adviceError{fmt.Sprintf("context %s is at %s. Choose another name, or log out of it first", name, saved.URL), "deployctl logout --context " + name}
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
		return "", errors.New("this deploykit is too old to approve a login in its dashboard: update it, or use --with-token")
	}
	if err != nil {
		return "", err
	}
	stdout.block("Open this page to approve the login:", l.URL+"/device?code="+url.QueryEscape(started.Code))
	stdout.block("Check that it shows  " + strong(printable(started.Code)))
	deadline := time.Now().Add(started.Lifetime)
	stopWaiting := stdout.wait(func() string {
		return "Waiting for your approval, " + timeLeft(time.Until(deadline)) + " left. Ctrl-C to stop."
	})
	defer stopWaiting()

	giveUp := time.After(started.Lifetime)
	wait := started.PollInterval
	for {
		select {
		case <-ctx.Done():
			return "", errors.New("stopped before the login was approved")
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

func timeLeft(d time.Duration) string {
	seconds := int(max(d, 0).Round(time.Second).Seconds())
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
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
		fmt.Fprint(stderr, "\n"+stderr.margin+"Token  ")
		line, err = readHidden(ctx, int(f.Fd()))
		fmt.Fprintln(stderr)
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
		return "", errors.New("that isn't a deploykit token: make one in the dashboard, under your account's API tokens")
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
		return "", errors.Join(errors.New("stopped"), term.Restore(fd, before))
	}
}

func explainPublicHTTP(err error) error {
	if errors.As(err, &http.PublicHTTPError{}) {
		return fmt.Errorf("%w. Use an https:// address, or log in with --insecure-http to allow it", err)
	}
	return err
}
