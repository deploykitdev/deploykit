package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func newLiveTerminal(w *bytes.Buffer, width int, profile colorprofile.Profile) *terminal {
	return &terminal{Writer: &colorprofile.Writer{Forward: w, Profile: profile}, live: true, width: width, margin: liveMargin}
}

func TestTerminal_Fail(t *testing.T) {
	t.Parallel()
	err := &adviceError{
		problem: "you're already logged in to \x1b[31mhttp://home.lan",
		note:    "name this one to keep both",
		command: "deployctl login http://work.lan --context <name>",
	}

	t.Run("Terminal", func(t *testing.T) {
		t.Parallel()
		var b bytes.Buffer
		newLiveTerminal(&b, 80, colorprofile.ANSI).fail(err)
		want := "\n  \x1b[31m✗\x1b[m \x1b[1mYou're already logged in to http://home.lan\x1b[m\n" +
			"    Name this one to keep both\n" +
			"    \x1b[2mRun\x1b[m  deployctl login http://work.lan --context \x1b[2m<name>\x1b[m\n"
		if got := b.String(); got != want {
			t.Errorf("got\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("NoColorKeepsWeight", func(t *testing.T) {
		t.Parallel()
		var b bytes.Buffer
		newLiveTerminal(&b, 80, colorprofile.ASCII).fail(errors.New("it broke"))
		if got := b.String(); strings.Contains(got, "\x1b[31m") || !strings.Contains(got, "\x1b[1mIt broke") {
			t.Errorf("got %q", got)
		}
	})

	t.Run("Piped", func(t *testing.T) {
		t.Parallel()
		want := "✗ You're already logged in to http://home.lan\n  Name this one to keep both\n  Run  deployctl login http://work.lan --context <name>\n"
		if got := shown(err); got != want {
			t.Errorf("got\n%q\nwant\n%q", got, want)
		}
	})
}

func TestTerminal_StoppedHasNoCross(t *testing.T) {
	t.Parallel()
	if got := shown(plainError("login stopped")); got != "Login stopped\n" {
		t.Errorf("got %q", got)
	}
	if got := shown(errStopped); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestSentence(t *testing.T) {
	t.Parallel()
	for said, want := range map[string]string{
		"it broke.":                          "It broke",
		"it broke. Try again.":               "It broke. Try again.",
		"http://home.lan answered 502":       "http://home.lan answered 502",
		"can't reach http://home.lan (gone)": "Can't reach http://home.lan (gone)",
	} {
		if got := sentence(said); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestTerminal_WrapKeepsAddressesWhole(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	got := newLiveTerminal(&b, 24, colorprofile.ASCII).wrap("Open https://deploykit.example-company.com/device now", 2)
	if want := "Open\n  https://deploykit.example-company.com/device\n  now"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTerminal_WaitFitsOneLine(t *testing.T) {
	t.Parallel()
	for width, want := range map[int]string{
		80: "⠋ Waiting for web, 0:04. Ctrl-C to stop.\x1b[m",
		40: "⠋ Waiting for web, 0:04\x1b[m",
		20: "⠋ Waiting for …\x1b[m",
	} {
		var b bytes.Buffer
		newLiveTerminal(&b, width, colorprofile.ASCII).wait(func() string { return "Waiting for web, 0:04" }, stopHint)()
		if got := b.String(); !strings.Contains(got, want) || !strings.HasSuffix(got, showCursor) {
			t.Errorf("%d columns: got %q, want %q", width, got, want)
		}
	}
}

func TestFlagErrors(t *testing.T) {
	t.Parallel()
	c := newComputer(t)
	c.mustFail(t, "There is no flag --contxt\n  Run  deployctl whoami --help", "whoami", "--contxt", "x")
	c.mustFail(t, "--context needs a value", "whoami", "--context")
	c.mustFail(t, `Invalid value "soon" for --timeout`, "catalog", "run", "notes", "--timeout", "soon")
	c.mustFail(t, `Invalid boolean value "maybe" for --test`, "catalog", "run", "notes", "--test=maybe")
	c.mustFail(t, `There is no command "depoy"`, "depoy")
	c.mustFail(t, "There is no command \"context list\"\n  Run  deployctl help\n", "context", "list")
}

func TestHelpShowsDefaults(t *testing.T) {
	t.Parallel()
	out, err := runCommand(t, "catalog", "run", "--help")
	if !errors.Is(err, flag.ErrHelp) || !strings.Contains(out, "(default 5m0s)") || strings.Contains(out, "(default false)") {
		t.Errorf("err=%v\n%s", err, out)
	}
}
