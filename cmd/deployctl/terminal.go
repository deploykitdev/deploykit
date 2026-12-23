package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

const (
	maxTextWidth    = 80
	liveMargin      = "  "
	columnGap       = "  "
	clearLine       = "\r\x1b[K"
	lineUp          = "\x1b[A"
	hideCursor      = "\x1b[?25l"
	showCursor      = "\x1b[?25h"
	echoedInterrupt = "^C"
	spinnerPeriod   = 100 * time.Millisecond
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
	return func(text string) string {
		if text == "" {
			return ""
		}
		return s.Render(text)
	}
}

type terminal struct {
	io.Writer
	live    bool
	width   int
	margin  string
	started bool
}

func newTerminal(w io.Writer, getenv func(string) string) *terminal {
	t := &terminal{}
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
			case t.width > 0 && used+1+width > room:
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
	if plain, ok := err.(plainError); ok {
		if plain != errStopped {
			t.block(t.text(sentence(printableLines(string(plain)))))
		}
		return
	}
	advice := &adviceError{}
	problem := errorText(err)
	if errors.As(err, &advice) {
		problem = strings.TrimSuffix(problem, advice.advice())
	}
	headline, rest, _ := strings.Cut(sentence(printableLines(problem)), "\n")
	lines := []string{t.marked(bad("✗"), strong(headline))}
	if rest != "" {
		lines = append(lines, "  "+t.wrap(rest, 2))
	}
	if len(advice.details) > 0 {
		lines = append(lines, "", indent(t.table(advice.details)), "")
	}
	if advice.note != "" {
		lines = append(lines, "  "+t.wrap(sentence(printableLines(advice.note)), 2))
	}
	if advice.command != "" {
		lines = append(lines, "  "+runLine(printable(advice.command)))
	}
	if advice.aside != "" {
		lines = append(lines, "  "+muted(advice.aside))
	}
	t.block(lines...)
}

func indent(s string) string { return "  " + strings.ReplaceAll(s, "\n", "\n  ") }

const stopHint = ". Ctrl-C to stop."

var placeholder = regexp.MustCompile(`<[^>]+>`)

func runLine(command string) string {
	return muted("Run") + columnGap + placeholder.ReplaceAllStringFunc(command, muted)
}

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

func (t *terminal) wait(status func() string, hint string) (stop func()) {
	if !t.live {
		t.block(status() + hint)
		return func() {}
	}
	room := t.width - len(t.margin) - len(echoedInterrupt) - 1
	fmt.Fprint(t, "\n"+hideCursor)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(spinnerPeriod)
		defer tick.Stop()
		for i := 0; ; i++ {
			line := string(spinnerFrames[i%len(spinnerFrames)]) + " " + status()
			if lipgloss.Width(line+hint) <= room {
				line += hint
			}
			fmt.Fprint(t, clearLine+t.margin+muted(ansi.Truncate(line, room, "…")))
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

func (t *terminal) clearInterrupt() {
	if t.live {
		fmt.Fprint(t, clearLine)
	}
}

type stages struct {
	t    *terminal
	hint string
	stop func()

	mu    sync.Mutex
	name  string
	since time.Time
}

func (s *stages) show(name string) {
	if !s.t.live {
		s.t.lines(name)
		return
	}
	s.mu.Lock()
	s.name, s.since = name, time.Now()
	s.mu.Unlock()
	if s.stop == nil {
		s.stop = s.t.wait(s.status, s.hint)
	}
}

func (s *stages) status() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name + ", " + clock(time.Since(s.since))
}

func (s *stages) end() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

func clock(d time.Duration) string {
	seconds := int(max(d, 0).Round(time.Second).Seconds())
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

type plainError string

const errStopped plainError = ""

func (e plainError) Error() string { return string(e) }

type adviceError struct {
	problem string
	details []row
	note    string
	command string
	aside   string
}

func (e *adviceError) Error() string { return e.problem + e.advice() }

func (e *adviceError) advice() string {
	var s string
	if e.note != "" {
		s = ". " + sentence(e.note)
	}
	if e.command != "" {
		s += ". Run: " + e.command
	}
	return s
}
