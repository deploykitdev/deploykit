package deploykit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The context is part of the key and is
// never shown.
type Text string

// Format returns t in English with params filled in. A Text that doesn't
// parse comes back as written; TestMessages keeps one from being
// committed.
func (t Text) Format(params Params) string {
	p, err := ParseText(string(t))
	if err != nil {
		return string(t)
	}
	return p.Format(params, englishPlural)
}

// Params are the values a Text names: whole numbers, as int or int64, and
// strings marked Verbatim.
type Params map[string]any

// A plain string is not filled in, so nothing
// reaches a message unmarked.
type Verbatim string

// PluralRule returns the CLDR plural category of a whole number in one
// language: zero, one, two, few, many or other.
type PluralRule func(n int64) string

func englishPlural(n int64) string {
	if n == 1 || n == -1 {
		return "one"
	}
	return "other"
}

type TextPattern struct {
	// Context is the word before "|" that tells apart two messages with
	// the same English, or "".
	Context string

	parts []textPart
}

type textPart struct {
	text  string       // literal text, when name is empty and pound is false
	name  string       // a placeholder's name
	pound bool         // # in a plural case: the number the case was chosen for
	cases []pluralCase // a plural placeholder's cases
}

type pluralCase struct {
	key   string // zero, one, two, few, many, other, or =N for exactly N
	parts []textPart
}

// ParseText parses a message pattern:
//
//	message = [ context "|" ] *( text / "{" name "}" / plural )
//	plural  = "{" name "," "plural" "," 1*( key "{" *( text / "{" name "}" / "#" ) "}" ) "}"
//	key     = "zero" / "one" / "two" / "few" / "many" / "other" / "=" 1*DIGIT
//	context = name, in lower case
//
// A plural needs an other case and can't hold another plural. Everything
// else MessageFormat has is refused here, and not ignored: select,
// number and date formats, offsets, quoting with apostrophes, and tags.
// So a pattern that parses means the same to a full MessageFormat
// library, apart from digit grouping: numbers are written as plain
// digits.
func ParseText(s string) (*TextPattern, error) {
	p := &TextPattern{}
	body := s
	if i := strings.IndexByte(s, '|'); i > 0 && isTextName(s[:i]) && strings.ToLower(s[:i]) == s[:i] {
		p.Context, body = s[:i], s[i+1:]
	}
	parts, _, err := parseTextParts(body, false)
	if err != nil {
		return nil, fmt.Errorf("message %q: %w", s, err)
	}
	p.parts = parts
	return p, nil
}

// parseTextParts reads parts to the end of s or, in a plural case, to
// the case's closing brace, and returns what follows it.
func parseTextParts(s string, inCase bool) ([]textPart, string, error) {
	var parts []textPart
	for s != "" {
		i := strings.IndexAny(s, "{}#'<|")
		if i < 0 {
			i = len(s)
		}
		if i > 0 {
			parts = append(parts, textPart{text: s[:i]})
			s = s[i:]
			continue
		}
		switch s[0] {
		case '}':
			if !inCase {
				return nil, "", errors.New("} without {")
			}
			return parts, s[1:], nil
		case '#':
			parts = append(parts, textPart{text: "#", pound: inCase})
			s = s[1:]
		case '\'':
			// MessageFormat quotes with an apostrophe before one of
			// these. Refusing that leaves no quoting rules to own, and
			// "can't" needs none.
			if len(s) > 1 && strings.IndexByte("'{}#|", s[1]) >= 0 {
				return nil, "", fmt.Errorf("quoting isn't supported: %q", s[:2])
			}
			parts = append(parts, textPart{text: "'"})
			s = s[1:]
		case '<', '|':
			return nil, "", fmt.Errorf("%q isn't supported in a message", s[:1])
		case '{':
			part, rest, err := parsePlaceholder(s, inCase)
			if err != nil {
				return nil, "", err
			}
			parts = append(parts, part)
			s = rest
		}
	}
	if inCase {
		return nil, "", errors.New("{ without }")
	}
	return parts, "", nil
}

// parsePlaceholder reads the {name} or {name, plural, …} that s starts
// with, and returns what follows it.
func parsePlaceholder(s string, inCase bool) (textPart, string, error) {
	end := strings.IndexAny(s, ",}")
	if end < 0 {
		return textPart{}, "", errors.New("{ without }")
	}
	name := strings.TrimSpace(s[1:end])
	if !isTextName(name) {
		return textPart{}, "", fmt.Errorf("placeholder name %q", name)
	}
	if s[end] == '}' {
		return textPart{name: name}, s[end+1:], nil
	}
	if inCase {
		return textPart{}, "", fmt.Errorf("{%s, …} inside a plural", name)
	}

	rest, isPlural := strings.CutPrefix(strings.TrimSpace(s[end+1:]), "plural")
	rest, hasCases := strings.CutPrefix(strings.TrimSpace(rest), ",")
	if !isPlural || !hasCases {
		return textPart{}, "", fmt.Errorf("{%s, …}: only plural is supported", name)
	}
	part := textPart{name: name}
	for {
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return textPart{}, "", fmt.Errorf("{%s, plural, …} without }", name)
		}
		if rest[0] == '}' {
			rest = rest[1:]
			break
		}
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			return textPart{}, "", fmt.Errorf("{%s, plural, …}: a case needs {", name)
		}
		key := strings.TrimSpace(rest[:open])
		if !isPluralKey(key) {
			return textPart{}, "", fmt.Errorf("{%s, plural, …}: unknown case %q", name, key)
		}
		if part.find(key) != nil {
			return textPart{}, "", fmt.Errorf("{%s, plural, …}: case %q twice", name, key)
		}
		body, after, err := parseTextParts(rest[open+1:], true)
		if err != nil {
			return textPart{}, "", fmt.Errorf("{%s, plural, …}: case %q: %w", name, key, err)
		}
		part.cases = append(part.cases, pluralCase{key: key, parts: body})
		rest = after
	}
	if part.find("other") == nil {
		return textPart{}, "", fmt.Errorf("{%s, plural, …} needs an other case", name)
	}
	return part, rest, nil
}

func (p textPart) find(key string) *pluralCase {
	for i := range p.cases {
		if p.cases[i].key == key {
			return &p.cases[i]
		}
	}
	return nil
}

func isPluralKey(key string) bool {
	switch key {
	case "zero", "one", "two", "few", "many", "other":
		return true
	}
	// A leading zero is refused: =01 would never match, since the case
	// for 1 is looked up as =1.
	digits, exact := strings.CutPrefix(key, "=")
	_, err := strconv.ParseUint(digits, 10, 63)
	return exact && err == nil && (digits == "0" || digits[0] != '0')
}

// isTextName reports whether s can name a placeholder or a context:
// ASCII letters, digits and "_", not starting with a digit.
func isTextName(s string) bool {
	for i, r := range s {
		if r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return s != ""
}

// Placeholders returns the name of each value the pattern takes, and
// whether it is a plural's, which must be a whole number.
func (p *TextPattern) Placeholders() map[string]bool {
	names := map[string]bool{}
	var walk func([]textPart)
	walk = func(parts []textPart) {
		for _, part := range parts {
			if part.name != "" {
				names[part.name] = names[part.name] || part.cases != nil
			}
			for _, c := range part.cases {
				walk(c.parts)
			}
		}
	}
	walk(p.parts)
	return names
}

// Format returns the pattern with params filled in, choosing plural
// cases by plural. A value is never read as a pattern, so braces in a
// name stay braces. A placeholder with no value it can use stays as
// written, {name}, where a test or a reader will see it.
func (p *TextPattern) Format(params Params, plural PluralRule) string {
	var b strings.Builder
	writeTextParts(&b, p.parts, params, plural, "")
	return b.String()
}

func writeTextParts(b *strings.Builder, parts []textPart, params Params, plural PluralRule, pound string) {
	for _, part := range parts {
		switch {
		case part.pound:
			b.WriteString(pound)
		case part.name == "":
			b.WriteString(part.text)
		case part.cases != nil:
			n, ok := wholeNumber(params[part.name])
			if !ok {
				b.WriteString("{" + part.name + "}")
				continue
			}
			digits := strconv.FormatInt(n, 10)
			c := part.find("=" + digits)
			if c == nil {
				c = part.find(plural(n))
			}
			if c == nil {
				c = part.find("other")
			}
			writeTextParts(b, c.parts, params, plural, digits)
		default:
			if n, ok := wholeNumber(params[part.name]); ok {
				b.WriteString(strconv.FormatInt(n, 10))
			} else if s, ok := params[part.name].(Verbatim); ok {
				b.WriteString(string(s))
			} else {
				b.WriteString("{" + part.name + "}")
			}
		}
	}
}

func wholeNumber(v any) (int64, bool) {
	switch v := v.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	}
	return 0, false
}
