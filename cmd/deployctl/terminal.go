package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/term"
)

const (
	maxTextWidth  = 80
	liveMargin    = "  "
	columnGap     = "  "
	clearLine     = "\r\x1b[K"
	lineUp        = "\x1b[A"
	hideCursor    = "\x1b[?25l"
	showCursor    = "\x1b[?25h"
	spinnerPeriod = 100 * time.Millisecond
)

var (
	strong  = styled(lipgloss.NewStyle().Bold(true))
	muted   = styled(lipgloss.NewStyle().Faint(true))
	good    = styled(lipgloss.NewStyle().Foreground(lipgloss.Green))
	bad     = styled(lipgloss.NewStyle().Foreground(lipgloss.Red))
	caution = styled(lipgloss.NewStyle().Foreground(lipgloss.Yellow))

	spinnerFrames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
)

func styled(s lipgloss.Style) func(string) string {
	return func(text string) string { return s.Render(text) }
}

type terminal struct {
	io.Writer
	raw     io.Writer
	live    bool
	width   int
	margin  string
	started bool
}

func newTerminal(w io.Writer, getenv func(string) string) *terminal {
	t := &terminal{raw: w}
	profile := colorprofile.NoTTY
	if f, ok := w.(*os.File); ok && term.IsTerminal(int(f.Fd())) && getenv("TERM") != "dumb" {
		t.live = true
		t.margin = liveMargin
		t.width = maxTextWidth
		if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
			t.width = min(width, maxTextWidth)
		}
		profile = colorprofile.ANSI
		if getenv("NO_COLOR") != "" {
			profile = colorprofile.ASCII
		}
	}
	t.Writer = &colorprofile.Writer{Forward: w, Profile: profile}
	return t
}

func (t *terminal) block(lines ...string) {
	if t.live || t.started {
		fmt.Fprintln(t)
	}
	t.started = true
	t.lines(lines...)
}

func (t *terminal) lines(lines ...string) {
	for _, line := range strings.Split(strings.Join(lines, "\n"), "\n") {
		fmt.Fprintln(t, strings.TrimRight(t.margin+line, " "))
	}
}

func (t *terminal) end() {
	if t.live {
		fmt.Fprintln(t)
	}
}

func (t *terminal) text(s string) string { return t.wrap(s, 0) }

func (t *terminal) wrap(s string, indent int) string {
	if t.width == 0 {
		return s
	}
	room := t.width - len(t.margin) - indent
	var b strings.Builder
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteString("\n" + strings.Repeat(" ", indent))
		}
		used := 0
		for j, word := range strings.Split(line, " ") {
			width := lipgloss.Width(word)
			switch {
			case j == 0:
			case used+1+width > room:
				b.WriteString("\n" + strings.Repeat(" ", indent))
				used = 0
			default:
				b.WriteByte(' ')
				used++
			}
			b.WriteString(word)
			used += width
		}
	}
	return b.String()
}

func (t *terminal) marked(mark, s string) string { return mark + " " + t.wrap(s, 2) }

func (t *terminal) success(s string) { t.block(t.marked(good("✓"), s)) }

func (t *terminal) warn(s string) { t.block(t.marked(caution("!"), s)) }

func (t *terminal) fail(err error) {
	problem, command := errorText(err), ""
	var advice *adviceError
	if errors.As(err, &advice) {
		problem, command = strings.TrimSuffix(problem, advice.suffix()), advice.command
	}
	lines := []string{t.marked(bad("✗"), sentence(printableLines(problem)))}
	if command != "" {
		lines = append(lines, "  "+runLine(printable(command)))
	}
	t.block(lines...)
}

func runLine(command string) string { return muted("Run") + columnGap + command }

func sentence(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[size:]
	if strings.Count(s, ". ") == 0 && !strings.Contains(s, "\n") {
		s = strings.TrimSuffix(s, ".")
	}
	return s
}

type row struct{ label, value string }

func (t *terminal) table(rows []row) string {
	widest := 0
	for _, r := range rows {
		widest = max(widest, lipgloss.Width(r.label))
	}
	var lines []string
	for _, r := range rows {
		gap := strings.Repeat(" ", widest-lipgloss.Width(r.label)) + columnGap
		lines = append(lines, r.label+gap+t.wrap(r.value, widest+len(columnGap)))
	}
	return strings.Join(lines, "\n")
}

func (t *terminal) wait(status func() string) (stop func()) {
	if !t.live {
		t.block(status())
		return func() {}
	}
	fmt.Fprint(t, "\n"+hideCursor)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(spinnerPeriod)
		defer tick.Stop()
		for i := 0; ; i++ {
			line := string(spinnerFrames[i%len(spinnerFrames)]) + " " + status()
			fmt.Fprint(t, clearLine+t.margin+muted(line))
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
		fmt.Fprint(t, clearLine+lineUp+showCursor)
	}
}

type adviceError struct {
	problem string
	command string
}

func (e *adviceError) Error() string { return e.problem + e.suffix() }

func (e *adviceError) suffix() string { return ". Run: " + e.command }
