package deploykit

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	tooLong  Text = "Use at most {max, plural, one {# character} other {# characters}}."
	tooShort Text = "Use at least {min, plural, one {# character} other {# characters}}."
)

const checkFields Text = "Check the fields below."

// The zero value is ready to use:
//
//	var v Invalid
//	v.Required("name", u.Name, "Enter a name.")
//	v.MaxRunes("name", u.Name, MaxUserNameLen)
//	if port < 1 || port > 65535 {
//		v.Add("port", FieldInvalid, "Use a port from {min} to {max}.", Params{"min": 1, "max": 65535})
//	}
//	return v.Err()
//
// The rule methods are for strings, and each sets its own code and
// Params. Anything else is a plain if and Add. Every rule but Required
// passes an empty string, so an optional field needs no if around its
// rules, and a required one that is empty gets only Required's message.
//
// Rules run in the
// order written, and that is the order a field's messages are shown in.
//
// Pass an Invalid by pointer: go vet reports a copy, which would lose
// what the copy collects.
type Invalid struct {
	_      noCopy
	fields []FieldError
	err    error // the first error Merge kept whole
}

// Add records that field broke a rule: code is the Field code for the
// kind of rule, and text says how to fix the value.
func (v *Invalid) Add(field, code string, text Text, params ...Params) {
	v.fields = append(v.fields, FieldError{Field: field, Code: code, Text: text, Params: mergeParams(params)})
}

// Required adds text, as FieldRequired, if s is empty. Trim s first if
// spaces alone shouldn't count.
func (v *Invalid) Required(field, s string, text Text) {
	if s == "" {
		v.Add(field, FieldRequired, text)
	}
}

// MinRunes adds FieldTooShort, with the param min, if s has fewer than n
// characters.
func (v *Invalid) MinRunes(field, s string, n int) {
	if s != "" && utf8.RuneCountInString(s) < n {
		v.Add(field, FieldTooShort, tooShort, Params{"min": n})
	}
}

// MaxRunes adds FieldTooLong, with the param max, if s has more than n
// characters.
func (v *Invalid) MaxRunes(field, s string, n int) {
	if len(s) > n && utf8.RuneCountInString(s) > n {
		v.Add(field, FieldTooLong, tooLong, Params{"max": n})
	}
}

// MaxBytes adds text, as FieldTooLong, if s is longer than n bytes. It
// has no param: bytes are not a number a person can count to, so text
// asks for a shorter value without one.
func (v *Invalid) MaxBytes(field, s string, n int, text Text) {
	if len(s) > n {
		v.Add(field, FieldTooLong, text)
	}
}

// Email adds text, as FieldInvalid, if s isn't shaped like an email
// address. Only the shape: whether the address works is for a
// confirmation email to prove.
func (v *Invalid) Email(field, s string, text Text) {
	if s == "" {
		return
	}
	if at := strings.LastIndexByte(s, '@'); at < 1 || at == len(s)-1 || strings.ContainsAny(s, " \t\r\n") {
		v.Add(field, FieldInvalid, text)
	}
}

// Merge adds the field errors of err, as another value's Validate
// returned them. Any other error is kept whole, and Err returns the
// first of those in place of the field errors.
func (v *Invalid) Merge(err error) {
	if err == nil {
		return
	}
	var e *Error
	if !errors.As(err, &e) || e.Code != EINVALID || len(e.Fields) == 0 {
		if v.err == nil {
			v.err = err
		}
		return
	}
	v.fields = append(v.fields, e.Fields...)
}

func (v *Invalid) MergeUnder(parent string, err error) {
	from := len(v.fields)
	v.Merge(err)
	for i := range v.fields[from:] {
		v.fields[from+i].Field = parent + "." + v.fields[from+i].Field
	}
}

// Err returns what was collected as an EINVALID error with Fields, or
// nil if nothing was.
func (v *Invalid) Err() error {
	if v.err != nil {
		return v.err
	}
	if len(v.fields) == 0 {
		return nil
	}
	return &Error{Code: EINVALID, Text: checkFields, Fields: slices.Clone(v.fields)}
}

// noCopy makes go vet's copylocks check report an Invalid passed by
// value.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}
