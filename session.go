package deploykit

import (
	"context"
	"crypto/rand"
	"time"
)

// SessionLifetime is how long a session lasts after it was last used.
const SessionLifetime = 30 * 24 * time.Hour

// SessionActiveInterval is how stale a session's ActiveAt may get.
const SessionActiveInterval = 5 * time.Minute

// SessionConfirmLifetime is how long a session stays confirmed after its
// user last proved it was them.
const SessionConfirmLifetime = 15 * time.Minute

// MaxSessionUserAgentLen is the most bytes of a User-Agent a session
// keeps. A longer one is cut, not refused: it only describes the device.
const MaxSessionUserAgentLen = 512

type Session struct {
	ID     SessionID `json:"id"`
	UserID UserID    `json:"userId"`

	// Attached by FindSessionByToken.
	User *User `json:"user,omitempty"`

	// Client is where the session was started from, such as the client's
	// network address, and UserAgent what it was started with, such as
	// the browser's User-Agent. They only describe the session to its
	// user, in the list of their devices, and either may be empty.
	Client    string `json:"client"`
	UserAgent string `json:"userAgent"`

	CreatedAt time.Time `json:"createdAt"`

	// ActiveAt is when the session was last used, to within
	// SessionActiveInterval. ExpiresAt is SessionLifetime after it.
	ActiveAt  time.Time `json:"activeAt"`
	ExpiresAt time.Time `json:"expiresAt"`

	// ConfirmedAt is when its user last proved it was them: when the
	// session started, or since then with ConfirmSession. Zero for a
	// session that never has.
	ConfirmedAt time.Time `json:"confirmedAt,omitzero"`
}

func (s *Session) Confirmed(now time.Time) bool {
	return now.Sub(s.ConfirmedAt) < SessionConfirmLifetime
}

// NeedsTouch reports whether a use of the session at now is due to be
// recorded with TouchSession: its last recorded use is
// SessionActiveInterval old or more.
func (s *Session) NeedsTouch(now time.Time) bool {
	return now.Sub(s.ActiveAt) >= SessionActiveInterval
}

func (Session) IDPrefix() string { return "sess" }

type SessionID = ID[Session]

// Every method that reads or ends a user's sessions takes the user as a
// required argument and touches only theirs: another user's session is
// ENOTFOUND, and the zero UserID matches no session. It checks no
// permission beyond that.
type SessionService interface {
	// CreateSession starts a session for session.UserID, sets its ID,
	// timestamps and expiry, and returns its token. The token is shown
	// only here. A UserAgent over MaxSessionUserAgentLen is cut. It starts
	// confirmed. Returns ENOTFOUND if the user does not exist.
	CreateSession(ctx context.Context, session *Session) (token string, err error)

	// FindSessionByToken retrieves the unexpired session a token belongs
	// to, along with its user. Returns ENOTFOUND for an unknown or
	// expired token. It never writes: TouchSession records the use.
	FindSessionByToken(ctx context.Context, token string) (*Session, error)

	// FindSessions retrieves a user's unexpired sessions, most recently
	// active first. Also returns their total count, which may differ from
	// the number returned if filter.Limit is set.
	FindSessions(ctx context.Context, userID UserID, filter SessionFilter) ([]*Session, int, error)

	// TouchSession records that session is in use now: it sets ActiveAt
	// and pushes ExpiresAt out to SessionLifetime from now, in storage
	// and on session. Returns ENOTFOUND if the session does not exist or
	// has expired.
	TouchSession(ctx context.Context, session *Session) error

	// ConfirmSession records that session's user proved it was them now,
	// in storage and on session. Returns ENOTFOUND if the session does not
	// exist, has expired or isn't session.UserID's.
	ConfirmSession(ctx context.Context, session *Session) error

	// DeleteSession ends one of a user's sessions. Returns ENOTFOUND if
	// the session does not exist or is another user's.
	DeleteSession(ctx context.Context, userID UserID, id SessionID) error

	// DeleteUserSessions ends every session of a user but except, such as
	// the one that asks. The zero except ends them all.
	DeleteUserSessions(ctx context.Context, userID UserID, except SessionID) error
}

type SessionFilter struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

const sessionTokenPrefix = "dks_"

func NewSessionToken() string {
	return sessionTokenPrefix + rand.Text()
}
