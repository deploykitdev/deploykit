package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/term"
)

const (
	maxTextWidth = 80
	liveMargin   = "  "
	columnGap    = "  "
)

var (
	strong  = lipgloss.NewStyle().Bold(true).Render
	muted   = lipgloss.NewStyle().Faint(true).Render
	good    = lipgloss.NewStyle().Foreground(lipgloss.Green).Render
	bad     = lipgloss.NewStyle().Foreground(lipgloss.Red).Render
	caution = lipgloss.NewStyle().Foreground(lipgloss.Yellow).Render
)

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

func (t *terminal) prompt(s string) { fmt.Fprint(t, "\n"+t.margin+s+" ") }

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
	errors.As(err, &advice)
	headline, rest, _ := strings.Cut(sentence(printableLines(errorText(err))), "\n")
	lines := []string{t.marked(bad("✗"), strong(headline))}
	if rest != "" {
		lines = append(lines, "  "+t.wrap(rest, 2))
	}
	if len(advice.details) > 0 {
		lines = append(lines, "", indent(t.table(advice.details)))
		if advice.note != "" || advice.command != "" || advice.aside != "" {
			lines = append(lines, "")
		}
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

var placeholder = regexp.MustCompile(`<[^>]+>`)

func runLine(command string) string {
	return muted("Run") + columnGap + placeholder.ReplaceAllStringFunc(command, func(s string) string { return muted(s) })
}

func sentence(s string) string {
	if first, _, _ := strings.Cut(s, " "); !strings.Contains(first, "://") {
		r, size := utf8.DecodeRuneInString(s)
		s = string(unicode.ToUpper(r)) + s[size:]
	}
	if strings.Count(s, ". ") == 0 && !strings.Contains(s, "\n") {
		s = strings.TrimSuffix(s, ".")
	}
	return s
}

func (t *terminal) json(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(t, printableLines(string(b)))
	return err
}

func columns(rows [][]string) string {
	var widths []int
	for _, cells := range rows {
		for i, cell := range cells {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], lipgloss.Width(cell))
		}
	}
	lines := make([]string, len(rows))
	for i, cells := range rows {
		var b strings.Builder
		for j, cell := range cells {
			b.WriteString(cell + strings.Repeat(" ", widths[j]-lipgloss.Width(cell)) + columnGap)
		}
		lines[i] = strings.TrimRight(b.String(), " ")
	}
	return strings.Join(lines, "\n")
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
