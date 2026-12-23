package multipass

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"regexp"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.ServerCloud = (*Cloud)(nil)

// Cloud is the Multipass daemon on the machine deploykit runs on.
type Cloud struct {
	path string
}

var (
	errNotInstalled = deploykit.Errorf(deploykit.EINVALID, "Multipass isn't installed on the machine deploykit runs on.")
	errNotRunning   = deploykit.Errorf(deploykit.EINVALID, "Multipass isn't running on the machine deploykit runs on.")
)

// Verify asks for the versions rather than listing instances because the
// client always answers it, leaving out the daemon's when it can't reach
// it, so no error text needs reading.
func (c *Cloud) Verify(ctx context.Context) error {
	out, err := c.run(ctx, "version", "--format", "json")
	if err != nil {
		return err
	}
	var v struct {
		Daemon string `json:"multipassd"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return fmt.Errorf("multipass version: %w", err)
	}
	if v.Daemon == "" {
		return errNotRunning
	}
	return nil
}

// cliError is multipass exiting with an error, and what it printed about
// it.
type cliError struct {
	command string
	err     error
	stderr  string
}

func (e *cliError) Error() string {
	return fmt.Sprintf("multipass %s: %v: %s", e.command, e.err, e.stderr)
}

func (e *cliError) Unwrap() error { return e.err }

func failed(err error, text string) bool {
	var e *cliError
	return errors.As(err, &e) && strings.Contains(e.stderr, text)
}

// run runs multipass with args and returns what it printed. Returns
// errNotInstalled if there is no executable at the path, the context's
// error if it ended first, and a *cliError if multipass failed.
func (c *Cloud) run(ctx context.Context, args ...string) ([]byte, error) {
	return c.runInput(ctx, nil, args...)
}

func (c *Cloud) runInput(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr
	err := cmd.Run()
	switch {
	case err == nil:
		return stdout.Bytes(), nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("multipass %s: %w", args[0], ctx.Err())
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return nil, errNotInstalled
	}
	return nil, &cliError{command: args[0], err: err, stderr: clean(stderr.String())}
}

// ansi matches the terminal control sequences multipass prints after an
// error, even to a pipe.
var ansi = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

func clean(s string) string {
	return strings.TrimSpace(ansi.ReplaceAllString(s, ""))
}
