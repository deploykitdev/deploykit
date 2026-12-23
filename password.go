package deploykit

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MinPasswordLen is the fewest characters a password can have.
const MinPasswordLen = 12

// MaxPasswordLen is the most bytes a password can have. It bounds the work
// one login can make the hasher do.
const MaxPasswordLen = 1024

// ValidatePassword adds to v what keeps password from being set as a
// user's password, under field: the key differs between forms, such as
// sign-up's password and a change of password's new one.
func ValidatePassword(v *Invalid, field, password string) {
	v.Required(field, password, "Enter a password.")
	v.MinRunes(field, password, MinPasswordLen)
	v.MaxBytes(field, password, MaxPasswordLen, "Use a shorter password.")
}

// The hash names its algorithm and cost, so the cost can rise without
// invalidating stored hashes.
type PasswordHasher interface {
	Hash(password string) (string, error)

	// Verify reports whether password matches hash. An error means the
	// hash itself is malformed.
	Verify(hash, password string) (bool, error)
}

type PasswordService interface {
	// FindPasswordHash retrieves a user's password hash.
	// Returns ENOTFOUND if the user has no password.
	FindPasswordHash(ctx context.Context, userID UserID) (string, error)

	// SetPasswordHash sets or replaces a user's password hash.
	// Returns ENOTFOUND if the user does not exist.
	SetPasswordHash(ctx context.Context, userID UserID, hash string) error
}

type LoginService interface {
	// LogIn checks an email address and password and starts a session,
	// returning it, with its user attached, and its token. An unknown
	// email and a wrong password both return EUNAUTHORIZED with the same
	// message, in about the same time, so a login reveals nothing about
	// which addresses have accounts. Too many attempts for one address
	// return ETOOMANYREQUESTS, whether or not it has an account.
	LogIn(ctx context.Context, attempt LoginAttempt) (*Session, string, error)
}

type LoginAttempt struct {
	Email    string
	Password string

	// Client says where the attempt comes from, such as the client's
	// network address, so guessing from one place can be stopped without
	// locking the account's owner out everywhere. Empty when the caller
	// has no such notion; then only the per-account limit applies.
	Client string

	// UserAgent says what the attempt comes with, such as the browser's
	// User-Agent.
	UserAgent string
}

type CredentialService interface {
	// ConfirmPassword checks that password is the session's user's, and if
	// so confirms the session. A wrong password, or a user who has none, is
	// EINVALID on the field password, never EUNAUTHORIZED, which a client
	// answers by leaving for the log-in page. Returns ETOOMANYREQUESTS
	// after too many wrong passwords from one session, and EUNAUTHORIZED
	// if the session ended meanwhile.
	ConfirmPassword(ctx context.Context, session *Session, password string) error

	// ChangePassword sets user's password, then ends their other sessions,
	// keeping session, the one that asks; the zero SessionID ends them
	// all. Returns EINVALID with the field password. The transport checks
	// that the session is confirmed before calling it.
	ChangePassword(ctx context.Context, user *User, session SessionID, password string) error
}

var _ CredentialService = (*PasswordLogin)(nil)

type PasswordLogin struct {
	users     UserService
	passwords PasswordService
	sessions  SessionService
	hasher    PasswordHasher
	limiter   RateLimiter

	// ClientLimit limits attempts at one account from one client.
	// Defaults to 5, then one a minute.
	ClientLimit Limit

	// AccountLimit limits attempts at one account from all clients.
	// Defaults to 20, then one every 30 seconds: more than one client
	// can try under ClientLimit, so it takes at least three to lock an
	// account out.
	AccountLimit Limit

	// ConfirmLimit limits tries at the current password from one session.
	// Defaults to 5, then one a minute.
	ConfirmLimit Limit

	// dummy is a hash to verify against when the email is unknown, so that
	// takes as long as a wrong password.
	dummyOnce sync.Once
	dummy     string
	dummyErr  error
}

func NewPasswordLogin(users UserService, passwords PasswordService, sessions SessionService, hasher PasswordHasher, limiter RateLimiter) *PasswordLogin {
	return &PasswordLogin{
		users:        users,
		passwords:    passwords,
		sessions:     sessions,
		hasher:       hasher,
		limiter:      limiter,
		ClientLimit:  Limit{Burst: 5, Every: time.Minute},
		AccountLimit: Limit{Burst: 20, Every: 30 * time.Second},
		ConfirmLimit: Limit{Burst: 5, Every: time.Minute},
	}
}

type limitKey struct {
	key   string
	limit Limit
}

var errInvalidLogin = Errorf(EUNAUTHORIZED, "Invalid email address or password.")

func (l *PasswordLogin) LogIn(ctx context.Context, attempt LoginAttempt) (*Session, string, error) {
	// No account can have a longer email or password; refusing them first
	// bounds the work and memory one attempt can cost.
	email, password := strings.TrimSpace(attempt.Email), attempt.Password
	if len(email) > MaxUserEmailLen || len(password) > MaxPasswordLen {
		return nil, "", errInvalidLogin
	}

	// The client's limit goes first, so a lone guesser it stops doesn't
	// use up the account's.
	var limits []limitKey
	if attempt.Client != "" {
		limits = append(limits, limitKey{"login:client:" + attempt.Client + " " + strings.ToLower(email), l.ClientLimit})
	}
	limits = append(limits, limitKey{"login:account:" + strings.ToLower(email), l.AccountLimit})
	for _, k := range limits {
		ok, retryAfter, err := l.limiter.Allow(ctx, k.key, k.limit)
		if err != nil {
			return nil, "", fmt.Errorf("rate limit: %w", err)
		}
		if !ok {
			return nil, "", TooManyRequests(retryAfter)
		}
	}

	user, hash, err := l.findCredentials(ctx, email)
	if err != nil {
		return nil, "", err
	}
	if user == nil {
		if hash, err = l.dummyHash(); err != nil {
			return nil, "", err
		}
	}

	ok, err := l.hasher.Verify(hash, password)
	if err != nil {
		return nil, "", fmt.Errorf("verify password: %w", err)
	}
	if !ok || user == nil {
		return nil, "", errInvalidLogin
	}

	session := &Session{UserID: user.ID, Client: attempt.Client, UserAgent: attempt.UserAgent}
	token, err := l.sessions.CreateSession(ctx, session)
	if ErrorCode(err) == ENOTFOUND {
		return nil, "", errInvalidLogin // the user was deleted meanwhile
	}
	if err != nil {
		return nil, "", fmt.Errorf("create session: %w", err)
	}
	// A password change meanwhile ends this session too. It exists before
	// the hash is read again, so either the change's new hash is already
	// stored and seen here, or it is stored later and the change's
	// DeleteUserSessions, which runs after it, ends this session.
	current, err := l.passwords.FindPasswordHash(ctx, user.ID)
	if err != nil && ErrorCode(err) != ENOTFOUND {
		return nil, "", fmt.Errorf("find password hash: %w", err)
	}
	if current != hash {
		if err := l.sessions.DeleteSession(ctx, user.ID, session.ID); err != nil && ErrorCode(err) != ENOTFOUND {
			return nil, "", fmt.Errorf("delete session: %w", err)
		}
		return nil, "", errInvalidLogin
	}
	for _, k := range limits {
		if err := l.limiter.Reset(ctx, k.key); err != nil {
			return nil, "", fmt.Errorf("reset rate limit: %w", err)
		}
	}
	session.User = user
	return session, token, nil
}

// findCredentials returns the user with the email address and their
// password hash, or a nil user if there is no such user or they have no
// password.
func (l *PasswordLogin) findCredentials(ctx context.Context, email string) (*User, string, error) {
	users, _, err := l.users.FindUsers(ctx, UserFilter{Email: &email, Limit: 1})
	if err != nil {
		return nil, "", fmt.Errorf("find user: %w", err)
	}
	if len(users) == 0 {
		return nil, "", nil
	}
	hash, err := l.passwords.FindPasswordHash(ctx, users[0].ID)
	if ErrorCode(err) == ENOTFOUND {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("find password hash: %w", err)
	}
	return users[0], hash, nil
}

func (l *PasswordLogin) dummyHash() (string, error) {
	l.dummyOnce.Do(func() {
		l.dummy, l.dummyErr = l.hasher.Hash("not anyone's password")
	})
	return l.dummy, l.dummyErr
}

// SetPassword sets a user's password, after checking it with
// ValidatePassword. Returns ENOTFOUND if the user does not exist.
func (l *PasswordLogin) SetPassword(ctx context.Context, userID UserID, password string) error {
	var v Invalid
	ValidatePassword(&v, "password", password)
	if err := v.Err(); err != nil {
		return err
	}
	hash, err := l.hasher.Hash(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	return l.passwords.SetPasswordHash(ctx, userID, hash)
}

func (l *PasswordLogin) ConfirmPassword(ctx context.Context, session *Session, password string) error {
	var v Invalid
	v.Required("password", password, "Enter your current password.")
	if err := v.Err(); err != nil {
		return err
	}

	key := "confirm:" + session.ID.String()
	ok, retryAfter, err := l.limiter.Allow(ctx, key, l.ConfirmLimit)
	if err != nil {
		return fmt.Errorf("rate limit: %w", err)
	}
	if !ok {
		return TooManyRequests(retryAfter)
	}

	if ok, err = l.verifyPassword(ctx, session.UserID, password); err != nil {
		return err
	}
	if !ok {
		v.Add("password", FieldInvalid, "This isn't your current password.")
		return v.Err()
	}
	if err := l.limiter.Reset(ctx, key); err != nil {
		return fmt.Errorf("reset rate limit: %w", err)
	}
	err = l.sessions.ConfirmSession(ctx, session)
	if ErrorCode(err) == ENOTFOUND {
		return Errorf(EUNAUTHORIZED, "You must be logged in.")
	}
	if err != nil {
		return fmt.Errorf("confirm session: %w", err)
	}
	return nil
}

func (l *PasswordLogin) ChangePassword(ctx context.Context, actor *User, session SessionID, password string) error {
	// The password changes before the sessions end. LogIn relies on that
	// order: a login that verified the old password reads the hash again
	// after starting its session, so it sees the new hash or its session
	// is among those ended here.
	if err := l.SetPassword(ctx, actor.ID, password); err != nil {
		return err
	}
	if err := l.sessions.DeleteUserSessions(ctx, actor.ID, session); err != nil {
		return fmt.Errorf("delete other sessions: %w", err)
	}
	return nil
}

// verifyPassword reports whether password is the user's. A user without a
// password has none that matches, and an over-long one is never hashed:
// no password that long can be set.
func (l *PasswordLogin) verifyPassword(ctx context.Context, userID UserID, password string) (bool, error) {
	if len(password) > MaxPasswordLen {
		return false, nil
	}
	hash, err := l.passwords.FindPasswordHash(ctx, userID)
	if ErrorCode(err) == ENOTFOUND {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find password hash: %w", err)
	}
	ok, err := l.hasher.Verify(hash, password)
	if err != nil {
		return false, fmt.Errorf("verify password: %w", err)
	}
	return ok, nil
}
