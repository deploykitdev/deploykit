package deploykit

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type SignupService interface {
	// SignUp creates a user with a password and an organization they
	// own, and starts a session for them, returning it, with its user
	// attached, and its token.
	// Returns EFORBIDDEN when registration is closed, EINVALID for a bad
	// name, email or password, ECONFLICT if the email address has an
	// account, and ETOOMANYREQUESTS when one client signs up too often.
	SignUp(ctx context.Context, signup Signup) (*Session, string, error)

	// SignupState reports whether registration is open, and whether the
	// next user would be the first.
	SignupState(ctx context.Context) (SignupState, error)
}

type Signup struct {
	Name     string
	Email    string
	Password string

	// Client says where the request comes from, such as the client's
	// network address, to limit how many accounts one place makes.
	// Empty when the caller has no such notion; then nothing is limited.
	Client string

	// UserAgent says what the request comes with, such as the browser's
	// User-Agent.
	UserAgent string
}

type SignupState struct {
	Open      bool `json:"open"`
	FirstUser bool `json:"firstUser"` // no user exists yet
}

type PasswordSignup struct {
	users         UserService
	passwords     PasswordService
	organizations OrganizationService
	sessions      SessionService
	hasher        PasswordHasher
	limiter       RateLimiter

	// Open keeps registration open after the first user. Defaults to
	// false.
	Open bool

	// ClientLimit limits sign-ups from one client, counting refused ones.
	// Defaults to 5, then one every 10 minutes.
	ClientLimit Limit
}

func NewPasswordSignup(users UserService, passwords PasswordService, organizations OrganizationService, sessions SessionService, hasher PasswordHasher, limiter RateLimiter) *PasswordSignup {
	return &PasswordSignup{
		users:         users,
		passwords:     passwords,
		organizations: organizations,
		sessions:      sessions,
		hasher:        hasher,
		limiter:       limiter,
		ClientLimit:   Limit{Burst: 5, Every: 10 * time.Minute},
	}
}

var errSignupClosed = Errorf(EFORBIDDEN, "Registration is closed.")

func (s *PasswordSignup) SignUp(ctx context.Context, signup Signup) (*Session, string, error) {
	user := &User{Name: strings.TrimSpace(signup.Name), Email: strings.TrimSpace(signup.Email)}
	// Checked before anything that costs, so a huge field can't. The
	// user's and the password's problems go together, so a form shows
	// them all at once.
	var v Invalid
	v.Merge(user.Validate())
	ValidatePassword(&v, "password", signup.Password)
	if err := v.Err(); err != nil {
		return nil, "", err
	}

	if signup.Client != "" {
		ok, retryAfter, err := s.limiter.Allow(ctx, "signup:client:"+signup.Client, s.ClientLimit)
		if err != nil {
			return nil, "", fmt.Errorf("rate limit: %w", err)
		}
		if !ok {
			return nil, "", TooManyRequests(retryAfter)
		}
	}

	// Refuse a closed registration before hashing, which is the slow
	// part. CreateFirstUser checks again, in its transaction.
	state, err := s.SignupState(ctx)
	if err != nil {
		return nil, "", err
	}
	if !state.Open {
		return nil, "", errSignupClosed
	}

	hash, err := s.hasher.Hash(signup.Password)
	if err != nil {
		return nil, "", fmt.Errorf("hash password: %w", err)
	}
	if s.Open {
		err = s.users.CreateUser(ctx, user)
	} else {
		err = s.users.CreateFirstUser(ctx, user)
	}
	if err != nil {
		return nil, "", err
	}
	// Identity and organizations may live in different stores, so these
	// are separate steps. A user left without a password could never log
	// in and, as the first, would close registration for good; one left
	// without an organization would have nowhere to work. Either is undone.
	if err := s.passwords.SetPasswordHash(ctx, user.ID, hash); err != nil {
		return nil, "", s.undo(ctx, user, fmt.Errorf("set password hash: %w", err))
	}
	org := &Organization{Name: user.Name, Type: OrganizationPersonal}
	if err := s.organizations.CreateOrganization(ctx, org, user.ID); err != nil {
		return nil, "", s.undo(ctx, user, fmt.Errorf("create organization: %w", err))
	}

	session := &Session{UserID: user.ID, Client: signup.Client, UserAgent: signup.UserAgent}
	token, err := s.sessions.CreateSession(ctx, session)
	if err != nil {
		return nil, "", fmt.Errorf("create session: %w", err)
	}
	session.User = user
	return session, token, nil
}

// undo deletes a user whose sign-up failed with err, and returns err.
func (s *PasswordSignup) undo(ctx context.Context, user *User, err error) error {
	if delErr := s.users.DeleteUser(ctx, user.ID); delErr != nil {
		return fmt.Errorf("%w (and delete user: %v)", err, delErr)
	}
	return err
}

func (s *PasswordSignup) SignupState(ctx context.Context) (SignupState, error) {
	_, n, err := s.users.FindUsers(ctx, UserFilter{Limit: 1})
	if err != nil {
		return SignupState{}, fmt.Errorf("count users: %w", err)
	}
	return SignupState{Open: s.Open || n == 0, FirstUser: n == 0}, nil
}
