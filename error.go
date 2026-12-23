// It imports only the standard library;
// adapters in subpackages connect it to everything else.
package deploykit

import (
	"errors"
	"maps"
	"strings"
	"time"
)

// Add one only when a caller must branch on it.
//
// EUNAUTHORIZED means "log in first"; EFORBIDDEN means the caller is known
// but may not do this. EUNCONFIRMED means the session must confirm it is
// still its user's before it may do this, and is answered by confirming and
// asking again. ETOOMANYREQUESTS means a RateLimiter refused; the Error's
// RetryAfter says how long to wait.
const (
	ECONFLICT        = "conflict"
	EFORBIDDEN       = "forbidden"
	EINTERNAL        = "internal"
	EINVALID         = "invalid"
	ENOTFOUND        = "not_found"
	ENOTIMPLEMENTED  = "not_implemented"
	ETOOMANYREQUESTS = "too_many_requests"
	EUNAUTHORIZED    = "unauthorized"
	EUNCONFIRMED     = "unconfirmed"
)

// Any error that is not
// an *Error (a disk failure, a driver error) is reported as EINTERNAL,
// and users see only "Internal error."; the details go to the log.
type Error struct {
	Code string

	// Text is the message for the end user, and Params the values it
	// names. Message fills it in, in English; a transport that knows
	// the user's language fills in the translation instead.
	Text   Text
	Params Params

	// Fields says what is wrong with which field of the input, in the
	// order found. An EINVALID from an Invalid has them, and so does an
	// ECONFLICT over one field's value, from Taken. A form shows each
	// under its field, in place of Text.
	Fields []FieldError

	// RetryAfter is, for ETOOMANYREQUESTS, how long to wait before trying
	// again, in whole seconds. Transports pass it on, as HTTP's
	// Retry-After header.
	RetryAfter time.Duration
}

// Message returns the error's message for the end user, in English.
func (e *Error) Message() string {
	return e.Text.Format(e.Params)
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("deploykit error: code=" + e.Code + " message=" + e.Message())
	for _, f := range e.Fields {
		b.WriteString(" " + f.Field + ": " + f.Message())
	}
	return b.String()
}

// Add one only when
// a client must tell it from FieldInvalid.
const (
	FieldInvalid  = "invalid"  // not a value the field takes
	FieldRequired = "required" // empty
	FieldTaken    = "taken"    // another record has the value
	FieldTooLong  = "too_long"
	FieldTooShort = "too_short"
)

type FieldError struct {
	Field string // the field's key in the API's JSON

	Code string // a Field code, such as FieldRequired

	Text   Text
	Params Params
}

// Message returns the field's message for the end user, in English.
func (f FieldError) Message() string {
	return f.Text.Format(f.Params)
}

// Non-application errors always return EINTERNAL.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return EINTERNAL
}

const internalError Text = "Internal error."

// ErrorMessage unwraps an application error and returns its message, in
// English. Non-application errors always return "Internal error."
func ErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Message()
	}
	return internalError.Format(nil)
}

func ErrorFields(err error) []FieldError {
	var e *Error
	if errors.As(err, &e) {
		return e.Fields
	}
	return nil
}

// params holds
// the values text names, when it names any:
//
//	Errorf(ENOTFOUND, "Server not found.")
//	Errorf(EINVALID, "Use a port from {min} to {max}.", Params{"min": 1, "max": 65535})
func Errorf(code string, text Text, params ...Params) *Error {
	return &Error{Code: code, Text: text, Params: mergeParams(params)}
}

// Taken returns the ECONFLICT error for a field whose value another
// record already has, such as an email address. text is both the error's message
// and the field's.
func Taken(field string, text Text) *Error {
	return &Error{
		Code:   ECONFLICT,
		Text:   text,
		Fields: []FieldError{{Field: field, Code: FieldTaken, Text: text}},
	}
}

// mergeParams returns the one Params an optional argument holds, nil for
// none, or several joined.
func mergeParams(params []Params) Params {
	if len(params) == 0 {
		return nil
	}
	if len(params) == 1 {
		return params[0]
	}
	merged := Params{}
	for _, p := range params {
		maps.Copy(merged, p)
	}
	return merged
}
