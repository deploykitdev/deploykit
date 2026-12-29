package deploykit_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/argon2"
	"github.com/deploykitdev/deploykit/inmem"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestValidatePassword(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, password string
		want           []fieldWant
	}{
		{"OK", "twelve chars", nil},
		{"OKMultibyte", strings.Repeat("é", deploykit.MinPasswordLen), nil},
		{"ErrRequired", "", []fieldWant{{Field: "newPassword", Code: deploykit.FieldRequired, Message: "Enter a password."}}},
		{"ErrTooShort", "eleven char", []fieldWant{{Field: "newPassword", Code: deploykit.FieldTooShort, Message: "Use at least 12 characters."}}},
		{"ErrTooLong", strings.Repeat("a", deploykit.MaxPasswordLen+1), []fieldWant{{Field: "newPassword", Code: deploykit.FieldTooLong, Message: "Use a shorter password."}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var v deploykit.Invalid
			deploykit.ValidatePassword(&v, "newPassword", tt.password)
			if tt.want == nil {
				if err := v.Err(); err != nil {
					t.Fatal(err)
				}
				return
			}
			mustFields(t, v.Err(), deploykit.EINVALID, tt.want...)
		})
	}
}

func TestPasswordLogin_LogIn(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		user := mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", "correct horse battery staple")

		session, token, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: " JO@example.com ", Password: "correct horse battery staple", Client: "203.0.113.7", UserAgent: "Firefox"})
		if err != nil {
			t.Fatal(err)
		}
		if session.UserID != user.ID || session.User == nil || session.User.ID != user.ID {
			t.Fatalf("session=%+v, want one for %s with the user attached", session, user.ID)
		}
		found, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if found.ID != session.ID {
			t.Fatalf("token finds %s, want %s", found.ID, session.ID)
		}
		if found.Client != "203.0.113.7" || found.UserAgent != "Firefox" {
			t.Fatalf("Client=%q UserAgent=%q, want the attempt's", found.Client, found.UserAgent)
		}
	})

	// Each login starts its own session, so logging in again never
	// reuses a session someone else may know the token of.
	t.Run("NewSessionEachTime", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", "correct horse battery staple")

		a, tokenA, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: "correct horse battery staple"})
		if err != nil {
			t.Fatal(err)
		}
		b, tokenB, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: "correct horse battery staple"})
		if err != nil {
			t.Fatal(err)
		}
		if a.ID == b.ID || tokenA == tokenB {
			t.Fatal("two logins share a session")
		}
	})

	// Every failure looks the same, and costs one verify, so a login
	// reveals nothing about which addresses have accounts.
	for _, tt := range []struct {
		name, email, password string
	}{
		{"ErrWrongPassword", "jo@example.com", "wrong horse battery staple"},
		{"ErrUnknownEmail", "nobody@example.com", "correct horse battery staple"},
		{"ErrNoPassword", "nopassword@example.com", "correct horse battery staple"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, db, hasher := newPasswordLogin(t)
			ctx := context.Background()
			mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", "correct horse battery staple")
			MustCreateUser(t, ctx, db, &deploykit.User{Name: "No Password", Email: "nopassword@example.com"})

			hasher.verifies.Store(0)
			_, _, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: tt.email, Password: tt.password})
			if deploykit.ErrorCode(err) != deploykit.EUNAUTHORIZED || deploykit.ErrorMessage(err) != "Invalid email address or password." {
				t.Fatalf("err=%v, want EUNAUTHORIZED %q", err, "Invalid email address or password.")
			}
			if n := hasher.verifies.Load(); n != 1 {
				t.Fatalf("verifies=%d, want 1", n)
			}
		})
	}

	t.Run("ErrPasswordTooLong", func(t *testing.T) {
		l, db, hasher := newPasswordLogin(t)
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", "correct horse battery staple")

		hasher.verifies.Store(0)
		_, _, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: strings.Repeat("a", deploykit.MaxPasswordLen+1)})
		if code := deploykit.ErrorCode(err); code != deploykit.EUNAUTHORIZED {
			t.Fatalf("code=%q, want %q", code, deploykit.EUNAUTHORIZED)
		}
		if n := hasher.verifies.Load(); n != 0 {
			t.Fatalf("verifies=%d, want 0: an over-long password isn't hashed", n)
		}
	})
}

func TestPasswordLogin_LogIn_ErrEmailTooLong(t *testing.T) {
	t.Parallel()

	l, _, hasher := newPasswordLogin(t)
	l.AccountLimit = deploykit.Limit{Burst: 1, Every: time.Hour}
	ctx := context.Background()
	long := strings.Repeat("a", deploykit.MaxUserEmailLen-len("@example.com")+1) + "@example.com"
	for range 3 {
		_, _, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: long, Password: "correct horse battery staple"})
		if code := deploykit.ErrorCode(err); code != deploykit.EUNAUTHORIZED {
			t.Fatalf("code=%q, want %q", code, deploykit.EUNAUTHORIZED)
		}
	}
	if n := hasher.verifies.Load(); n != 0 {
		t.Fatalf("verifies=%d, want 0", n)
	}
}

func TestPasswordLogin_LogIn_ErrUserDeleted(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	hasher := &argon2.Hasher{Memory: 64, Time: 1, Threads: 1}
	sessions := goneSessions{sqlite.NewSessionService(db)}
	l := deploykit.NewPasswordLogin(sqlite.NewUserService(db), sqlite.NewPasswordService(db), sessions, hasher, newStoppedRateLimiter())
	ctx := context.Background()
	mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", "correct horse battery staple")

	_, _, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: "correct horse battery staple"})
	if deploykit.ErrorCode(err) != deploykit.EUNAUTHORIZED || deploykit.ErrorMessage(err) != "Invalid email address or password." {
		t.Fatalf("err=%v, want EUNAUTHORIZED", err)
	}
}

type goneSessions struct{ deploykit.SessionService }

func (goneSessions) CreateSession(ctx context.Context, session *deploykit.Session) (string, error) {
	return "", deploykit.Errorf(deploykit.ENOTFOUND, "User not found.")
}

// A login that verified the old password while the password changed gets
// no session: the change's new hash is there by the time it looks again.
func TestPasswordLogin_LogIn_ErrPasswordChanged(t *testing.T) {
	t.Parallel()

	const right, next = "correct horse battery staple", "a new and longer passphrase"
	db := sqlitetest.MustOpenDB(t)
	hasher := &hookHasher{PasswordHasher: &argon2.Hasher{Memory: 64, Time: 1, Threads: 1}}
	sessions := &tokenSessions{SessionService: sqlite.NewSessionService(db)}
	l := deploykit.NewPasswordLogin(sqlite.NewUserService(db), sqlite.NewPasswordService(db), sessions, hasher, newStoppedRateLimiter())
	ctx := context.Background()
	mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
	owner, ownerToken := mustLogIn(t, l, "jo@example.com", right)

	hasher.password, hasher.before = right, func() {
		if err := l.ChangePassword(ctx, owner.User, owner.ID, next); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: right})
	if code := deploykit.ErrorCode(err); code != deploykit.EUNAUTHORIZED {
		t.Fatalf("code=%q, want %q", code, deploykit.EUNAUTHORIZED)
	}
	if hasher.before != nil {
		t.Fatal("the password didn't change during the login")
	}
	for _, token := range sessions.tokens {
		_, err := sessions.FindSessionByToken(ctx, token)
		if token == ownerToken && err != nil {
			t.Fatalf("the session that changed the password: %v", err)
		}
		if token != ownerToken && deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("another session: err=%v, want ENOTFOUND", err)
		}
	}
	if n := len(sessions.tokens); n != 2 {
		t.Fatalf("sessions started=%d, want 2: the owner's and the login's", n)
	}
}

// hookHasher runs before the first time Verify checks password, then
// forgets it, so before may verify the same password itself.
type hookHasher struct {
	deploykit.PasswordHasher
	password string
	before   func()
}

func (h *hookHasher) Verify(hash, password string) (bool, error) {
	if before := h.before; before != nil && password == h.password {
		h.before = nil
		before()
	}
	return h.PasswordHasher.Verify(hash, password)
}

type tokenSessions struct {
	deploykit.SessionService
	tokens []string
}

func (s *tokenSessions) CreateSession(ctx context.Context, session *deploykit.Session) (string, error) {
	token, err := s.SessionService.CreateSession(ctx, session)
	if err == nil {
		s.tokens = append(s.tokens, token)
	}
	return token, err
}

func TestPasswordLogin_LogIn_RateLimit(t *testing.T) {
	t.Parallel()

	const right, wrong = "correct horse battery staple", "wrong horse battery staple"
	from := func(client, email, password string) deploykit.LoginAttempt {
		return deploykit.LoginAttempt{Email: email, Password: password, Client: client}
	}

	t.Run("ErrClientLimit", func(t *testing.T) {
		l, db, hasher := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 2, Every: time.Minute}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)

		for range 2 {
			l.LogIn(ctx, from("a", "jo@example.com", wrong))
		}
		hasher.verifies.Store(0)
		_, _, err := l.LogIn(ctx, from("a", "jo@example.com", right))
		var e *deploykit.Error
		if !errors.As(err, &e) || e.Code != deploykit.ETOOMANYREQUESTS || e.Message() != "Too many attempts. Try again in 60 seconds." || e.RetryAfter != time.Minute {
			t.Fatalf("err=%v, want ETOOMANYREQUESTS, 60 seconds", err)
		}
		if n := hasher.verifies.Load(); n != 0 {
			t.Fatalf("verifies=%d, want 0", n)
		}
		if _, _, err := l.LogIn(ctx, from("b", "jo@example.com", right)); err != nil {
			t.Fatalf("from another client: %v", err)
		}
	})

	t.Run("ErrAccountLimit", func(t *testing.T) {
		l, db, hasher := newPasswordLogin(t)
		l.AccountLimit = deploykit.Limit{Burst: 3, Every: time.Minute}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)

		for _, client := range []string{"a", "b", "c"} {
			l.LogIn(ctx, from(client, "jo@example.com", wrong))
		}
		hasher.verifies.Store(0)
		_, _, err := l.LogIn(ctx, from("d", "jo@example.com", right))
		if code := deploykit.ErrorCode(err); code != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("code=%q, want %q", code, deploykit.ETOOMANYREQUESTS)
		}
		if n := hasher.verifies.Load(); n != 0 {
			t.Fatalf("verifies=%d, want 0", n)
		}
	})

	t.Run("ClientLimitSparesAccount", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 1, Every: time.Minute}
		l.AccountLimit = deploykit.Limit{Burst: 2, Every: time.Minute}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)

		for range 10 {
			l.LogIn(ctx, from("a", "jo@example.com", wrong))
		}
		if _, _, err := l.LogIn(ctx, from("b", "jo@example.com", right)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("SuccessResets", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 2, Every: time.Hour}
		l.AccountLimit = deploykit.Limit{Burst: 2, Every: time.Hour}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)

		for i := range 6 {
			if _, _, err := l.LogIn(ctx, from("a", "jo@example.com", right)); err != nil {
				t.Fatalf("login %d: %v", i+1, err)
			}
		}
		for i := range 3 {
			l.LogIn(ctx, from("a", "jo@example.com", wrong))
			if _, _, err := l.LogIn(ctx, from("a", "jo@example.com", right)); err != nil {
				t.Fatalf("login after failure %d: %v", i+1, err)
			}
		}
	})

	// Concurrent guesses can't slip past the limit: each attempt is
	// counted before its password is checked.
	t.Run("Concurrent", func(t *testing.T) {
		l, db, hasher := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 3, Every: time.Hour}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)

		hasher.verifies.Store(0)
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() { l.LogIn(ctx, from("a", "jo@example.com", wrong)) })
		}
		wg.Wait()
		if n := hasher.verifies.Load(); n != 3 {
			t.Fatalf("verifies=%d, want the burst of 3", n)
		}
	})

	t.Run("NoClient", func(t *testing.T) {
		l, _, _ := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 1, Every: time.Minute}
		l.AccountLimit = deploykit.Limit{Burst: 2, Every: time.Minute}
		ctx := context.Background()
		for i := range 2 {
			if _, _, err := l.LogIn(ctx, from("", "jo@example.com", wrong)); deploykit.ErrorCode(err) != deploykit.EUNAUTHORIZED {
				t.Fatalf("attempt %d: err=%v, want EUNAUTHORIZED", i+1, err)
			}
		}
		if _, _, err := l.LogIn(ctx, from("", "jo@example.com", wrong)); deploykit.ErrorCode(err) != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("err=%v, want ETOOMANYREQUESTS", err)
		}
	})

	t.Run("UnknownEmailLimited", func(t *testing.T) {
		l, _, _ := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 2, Every: time.Minute}
		ctx := context.Background()
		for range 2 {
			l.LogIn(ctx, from("a", "nobody@example.com", right))
		}
		_, _, err := l.LogIn(ctx, from("a", "nobody@example.com", right))
		if code := deploykit.ErrorCode(err); code != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("code=%q, want %q", code, deploykit.ETOOMANYREQUESTS)
		}
	})

	for _, tt := range []struct {
		name    string
		limit   func(*deploykit.PasswordLogin) *deploykit.Limit
		clients [3]string
	}{
		{"CaseVariantsShareClientLimit", func(l *deploykit.PasswordLogin) *deploykit.Limit { return &l.ClientLimit }, [3]string{"a", "a", "a"}},
		{"CaseVariantsShareAccountLimit", func(l *deploykit.PasswordLogin) *deploykit.Limit { return &l.AccountLimit }, [3]string{"a", "b", "c"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, _, _ := newPasswordLogin(t)
			*tt.limit(l) = deploykit.Limit{Burst: 2, Every: time.Minute}
			ctx := context.Background()
			l.LogIn(ctx, from(tt.clients[0], "jo@example.com", wrong))
			l.LogIn(ctx, from(tt.clients[1], " JO@example.com", wrong))
			_, _, err := l.LogIn(ctx, from(tt.clients[2], "Jo@Example.com", wrong))
			if code := deploykit.ErrorCode(err); code != deploykit.ETOOMANYREQUESTS {
				t.Fatalf("code=%q, want %q", code, deploykit.ETOOMANYREQUESTS)
			}
		})
	}

	t.Run("AccountsSeparate", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		l.ClientLimit = deploykit.Limit{Burst: 1, Every: time.Minute}
		l.AccountLimit = deploykit.Limit{Burst: 1, Every: time.Minute}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		l.LogIn(ctx, from("a", "ana@example.com", wrong))
		if _, _, err := l.LogIn(ctx, from("a", "jo@example.com", right)); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPasswordLogin_SetPassword_ErrUserNotFound(t *testing.T) {
	t.Parallel()

	l, db, _ := newPasswordLogin(t)
	ctx := context.Background()
	user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
	if err := sqlite.NewUserService(db).DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}

	err := l.SetPassword(ctx, user.ID, "correct horse battery staple")
	if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
		t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
	}
}

func TestPasswordLogin_ConfirmPassword(t *testing.T) {
	t.Parallel()

	const right, wrong = "correct horse battery staple", "wrong horse battery staple"

	t.Run("OK", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, token := mustLogIn(t, l, "jo@example.com", right)

		now = start.Add(time.Hour)
		if err := l.ConfirmPassword(ctx, s, right); err != nil {
			t.Fatal(err)
		}
		if !s.ConfirmedAt.Equal(now) {
			t.Fatalf("ConfirmedAt=%v, want %v", s.ConfirmedAt, now)
		}
		got, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if !got.ConfirmedAt.Equal(now) {
			t.Fatalf("stored ConfirmedAt=%v, want %v", got.ConfirmedAt, now)
		}
	})

	for _, tt := range []struct {
		name, password string
		want           fieldWant
		verifies       int32
	}{
		{"ErrRequired", "", fieldWant{Field: "password", Code: deploykit.FieldRequired, Message: "Enter your current password."}, 0},
		{"ErrWrongPassword", wrong, fieldWant{Field: "password", Code: deploykit.FieldInvalid, Message: "This isn't your current password."}, 1},
		{"ErrTooLong", strings.Repeat("a", deploykit.MaxPasswordLen+1), fieldWant{Field: "password", Code: deploykit.FieldInvalid, Message: "This isn't your current password."}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, db, hasher := newPasswordLogin(t)
			start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
			now := start
			db.Now = func() time.Time { return now }
			ctx := context.Background()
			mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
			s, token := mustLogIn(t, l, "jo@example.com", right)

			now = start.Add(time.Hour)
			hasher.verifies.Store(0)
			mustFields(t, l.ConfirmPassword(ctx, s, tt.password), deploykit.EINVALID, tt.want)
			if n := hasher.verifies.Load(); n != tt.verifies {
				t.Fatalf("verifies=%d, want %d", n, tt.verifies)
			}
			got, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, token)
			if err != nil {
				t.Fatal(err)
			}
			if !got.ConfirmedAt.Equal(start) || !s.ConfirmedAt.Equal(start) {
				t.Fatalf("ConfirmedAt=%v, stored %v, want %v", s.ConfirmedAt, got.ConfirmedAt, start)
			}
		})
	}

	t.Run("ErrNoPassword", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		s := &deploykit.Session{UserID: user.ID}
		if _, err := sqlite.NewSessionService(db).CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}

		mustFields(t, l.ConfirmPassword(ctx, s, right), deploykit.EINVALID, fieldWant{Field: "password", Code: deploykit.FieldInvalid, Message: "This isn't your current password."})
	})

	t.Run("ErrSessionEnded", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, _ := mustLogIn(t, l, "jo@example.com", right)
		if err := sqlite.NewSessionService(db).DeleteSession(ctx, s.UserID, s.ID); err != nil {
			t.Fatal(err)
		}

		err := l.ConfirmPassword(ctx, s, right)
		if code := deploykit.ErrorCode(err); code != deploykit.EUNAUTHORIZED {
			t.Fatalf("code=%q, want %q", code, deploykit.EUNAUTHORIZED)
		}
	})
}

func TestPasswordLogin_ChangePassword(t *testing.T) {
	t.Parallel()

	const right, next = "correct horse battery staple", "a new and longer passphrase"

	t.Run("OK", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, token := mustLogIn(t, l, "jo@example.com", right)
		_, otherToken := mustLogIn(t, l, "jo@example.com", right)

		if err := l.ChangePassword(ctx, s.User, s.ID, next); err != nil {
			t.Fatal(err)
		}
		_, _, err := l.LogIn(context.Background(), deploykit.LoginAttempt{Email: "jo@example.com", Password: right})
		if code := deploykit.ErrorCode(err); code != deploykit.EUNAUTHORIZED {
			t.Fatalf("log in with the old password: code=%q, want %q", code, deploykit.EUNAUTHORIZED)
		}
		if _, _, err := l.LogIn(context.Background(), deploykit.LoginAttempt{Email: "jo@example.com", Password: next}); err != nil {
			t.Fatalf("log in with the new password: %v", err)
		}
		sessions := sqlite.NewSessionService(db)
		if _, err := sessions.FindSessionByToken(context.Background(), token); err != nil {
			t.Fatalf("the session that asked: %v", err)
		}
		_, err = sessions.FindSessionByToken(context.Background(), otherToken)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("another session: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("NoPasswordBefore", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		if err := l.ChangePassword(ctx, user, deploykit.SessionID{}, next); err != nil {
			t.Fatal(err)
		}
		mustLogIn(t, l, "jo@example.com", next)
	})

	t.Run("NoSession", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		user := mustCreateUserWithPassword(t, context.Background(), l, db, "jo@example.com", right)
		_, token := mustLogIn(t, l, "jo@example.com", right)

		if err := l.ChangePassword(context.Background(), user, deploykit.SessionID{}, next); err != nil {
			t.Fatal(err)
		}
		_, err := sqlite.NewSessionService(db).FindSessionByToken(context.Background(), token)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("session: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, _ := mustLogIn(t, l, "jo@example.com", right)
		_, otherToken := mustLogIn(t, l, "jo@example.com", right)

		mustFields(t, l.ChangePassword(ctx, s.User, s.ID, "short"), deploykit.EINVALID, fieldWant{Field: "password", Code: deploykit.FieldTooShort, Message: "Use at least 12 characters."})
		mustLogIn(t, l, "jo@example.com", right)
		if _, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, otherToken); err != nil {
			t.Fatalf("another session: %v", err)
		}
	})
}

func TestPasswordLogin_ChangePassword_RefusesTheOldPasswordOnceSessionsEnd(t *testing.T) {
	t.Parallel()

	const right, next = "correct horse battery staple", "a new and longer passphrase"
	db := sqlitetest.MustOpenDB(t)
	sessions := &sessionsEndedHook{SessionService: sqlite.NewSessionService(db)}
	l := deploykit.NewPasswordLogin(sqlite.NewUserService(db), sqlite.NewPasswordService(db), sessions, cheapHasher(), newStoppedRateLimiter())
	ctx := context.Background()
	user := mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)

	code := "never tried"
	sessions.after = func() {
		_, _, err := l.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: right})
		code = deploykit.ErrorCode(err)
	}
	if err := l.ChangePassword(ctx, user, deploykit.SessionID{}, next); err != nil {
		t.Fatal(err)
	}
	if code != deploykit.EUNAUTHORIZED {
		t.Fatalf("log in with the old password just after the sessions ended: code=%q, want %q", code, deploykit.EUNAUTHORIZED)
	}
}

type sessionsEndedHook struct {
	deploykit.SessionService
	after func()
}

func (s *sessionsEndedHook) DeleteUserSessions(ctx context.Context, userID deploykit.UserID, except deploykit.SessionID) error {
	err := s.SessionService.DeleteUserSessions(ctx, userID, except)
	s.after()
	return err
}

func TestPasswordLogin_ConfirmLimit(t *testing.T) {
	t.Parallel()

	const right, wrong = "correct horse battery staple", "wrong horse battery staple"

	t.Run("ErrLimit", func(t *testing.T) {
		l, db, hasher := newPasswordLogin(t)
		l.ConfirmLimit = deploykit.Limit{Burst: 2, Every: time.Minute}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, _ := mustLogIn(t, l, "jo@example.com", right)

		l.ConfirmPassword(ctx, s, wrong)
		l.ConfirmPassword(ctx, s, wrong)
		hasher.verifies.Store(0)
		err := l.ConfirmPassword(ctx, s, right)
		var e *deploykit.Error
		if !errors.As(err, &e) || e.Code != deploykit.ETOOMANYREQUESTS || e.Message() != "Too many attempts. Try again in 60 seconds." || e.RetryAfter != time.Minute {
			t.Fatalf("err=%v, want ETOOMANYREQUESTS, 60 seconds", err)
		}
		if n := hasher.verifies.Load(); n != 0 {
			t.Fatalf("verifies=%d, want 0", n)
		}
	})

	t.Run("SessionsSeparate", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		l.ConfirmLimit = deploykit.Limit{Burst: 2, Every: time.Hour}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		owner, _ := mustLogIn(t, l, "jo@example.com", right)
		thief, _ := mustLogIn(t, l, "jo@example.com", right)

		for range 5 {
			l.ConfirmPassword(ctx, thief, wrong)
		}
		if err := l.ConfirmPassword(ctx, owner, right); err != nil {
			t.Fatalf("the owner's session: %v", err)
		}
	})

	t.Run("SuccessResets", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		l.ConfirmLimit = deploykit.Limit{Burst: 2, Every: time.Hour}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, _ := mustLogIn(t, l, "jo@example.com", right)

		for i := range 3 {
			l.ConfirmPassword(ctx, s, wrong)
			if err := l.ConfirmPassword(ctx, s, right); err != nil {
				t.Fatalf("confirm after failure %d: %v", i+1, err)
			}
		}
	})

	t.Run("EmptyNotCounted", func(t *testing.T) {
		l, db, _ := newPasswordLogin(t)
		l.ConfirmLimit = deploykit.Limit{Burst: 1, Every: time.Hour}
		ctx := context.Background()
		mustCreateUserWithPassword(t, ctx, l, db, "jo@example.com", right)
		s, _ := mustLogIn(t, l, "jo@example.com", right)

		for range 3 {
			l.ConfirmPassword(ctx, s, "")
		}
		if err := l.ConfirmPassword(ctx, s, right); err != nil {
			t.Fatal(err)
		}
	})
}

type countingHasher struct {
	deploykit.PasswordHasher
	verifies atomic.Int32
}

func (h *countingHasher) Verify(hash, password string) (bool, error) {
	h.verifies.Add(1)
	return h.PasswordHasher.Verify(hash, password)
}

func newPasswordLogin(tb testing.TB) (*deploykit.PasswordLogin, *sqlite.DB, *countingHasher) {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	hasher := &countingHasher{PasswordHasher: &argon2.Hasher{Memory: 64, Time: 1, Threads: 1}}
	l := deploykit.NewPasswordLogin(sqlite.NewUserService(db), sqlite.NewPasswordService(db), sqlite.NewSessionService(db), hasher, newStoppedRateLimiter())
	return l, db, hasher
}

func MustCreateUser(tb testing.TB, ctx context.Context, db *sqlite.DB, user *deploykit.User) *deploykit.User {
	tb.Helper()
	if err := sqlite.NewUserService(db).CreateUser(ctx, user); err != nil {
		tb.Fatal(err)
	}
	return user
}

func mustCreateUserWithPassword(tb testing.TB, ctx context.Context, l *deploykit.PasswordLogin, db *sqlite.DB, email, password string) *deploykit.User {
	tb.Helper()
	user := MustCreateUser(tb, ctx, db, &deploykit.User{Name: "Jo", Email: email})
	if err := l.SetPassword(ctx, user.ID, password); err != nil {
		tb.Fatal(err)
	}
	return user
}

func mustLogIn(tb testing.TB, l *deploykit.PasswordLogin, email, password string) (*deploykit.Session, string) {
	tb.Helper()
	session, token, err := l.LogIn(context.Background(), deploykit.LoginAttempt{Email: email, Password: password})
	if err != nil {
		tb.Fatal(err)
	}
	return session, token
}

func newStoppedRateLimiter() *inmem.RateLimiter {
	now := time.Now()
	limiter := inmem.NewRateLimiter()
	limiter.Now = func() time.Time { return now }
	return limiter
}
