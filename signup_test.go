package deploykit_test

import (
	"context"
	"errors"
	"fmt"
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

const strongPassword = "correct horse battery staple"

func TestPasswordSignup_SignUp(t *testing.T) {
	t.Parallel()

	t.Run("FirstUser", func(t *testing.T) {
		s, db, _ := newPasswordSignup(t)
		ctx := context.Background()

		session, token, err := s.SignUp(ctx, deploykit.Signup{Name: " Jo ", Email: " jo@example.com ", Password: strongPassword, Client: "203.0.113.7", UserAgent: "Firefox"})
		if err != nil {
			t.Fatal(err)
		}
		if session.User == nil || session.User.Name != "Jo" || session.User.Email != "jo@example.com" || session.UserID != session.User.ID {
			t.Fatalf("session=%+v, want one for Jo with the user attached", session)
		}
		found, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, token)
		if err != nil || found.UserID != session.UserID {
			t.Fatalf("token finds %+v, %v; want the new session", found, err)
		}
		if found.Client != "203.0.113.7" || found.UserAgent != "Firefox" {
			t.Fatalf("Client=%q UserAgent=%q, want the sign-up's", found.Client, found.UserAgent)
		}
		logins := deploykit.NewPasswordLogin(sqlite.NewUserService(db), sqlite.NewPasswordService(db), sqlite.NewSessionService(db), cheapHasher(), inmem.NewRateLimiter())
		if _, _, err := logins.LogIn(ctx, deploykit.LoginAttempt{Email: "jo@example.com", Password: strongPassword}); err != nil {
			t.Fatalf("log in with the new account: %v", err)
		}

		orgs, n, err := sqlite.NewOrganizationService(db).FindOrganizations(ctx, session.UserID, deploykit.OrganizationFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 || orgs[0].Name != "Jo" || orgs[0].Type != deploykit.OrganizationPersonal {
			t.Fatalf("organizations=%d %+v, want a personal one named Jo", n, orgs)
		}
		members, _, err := sqlite.NewMemberService(db).FindMembers(ctx, orgs[0].ID, deploykit.MemberFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(members) != 1 || members[0].UserID != session.UserID || members[0].Role != deploykit.RoleOwner {
			t.Fatalf("members=%+v, want Jo as the owner", members)
		}
	})

	t.Run("LongestNameNamesOrganization", func(t *testing.T) {
		s, db, _ := newPasswordSignup(t)
		ctx := context.Background()
		name := strings.Repeat("é", deploykit.MaxUserNameLen)

		session, _, err := s.SignUp(ctx, deploykit.Signup{Name: name, Email: "jo@example.com", Password: strongPassword})
		if err != nil {
			t.Fatal(err)
		}
		orgs, _, err := sqlite.NewOrganizationService(db).FindOrganizations(ctx, session.UserID, deploykit.OrganizationFilter{})
		if err != nil || len(orgs) != 1 || orgs[0].Name != name {
			t.Fatalf("organizations=%+v err=%v, want one named after the user", orgs, err)
		}
	})

	t.Run("ErrClosed", func(t *testing.T) {
		s, _, hasher := newPasswordSignup(t)
		ctx := context.Background()
		mustSignUp(t, s, "jo@example.com")

		hasher.hashes.Store(0)
		_, _, err := s.SignUp(ctx, deploykit.Signup{Name: "Ana", Email: "ana@example.com", Password: strongPassword})
		if deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "Registration is closed." {
			t.Fatalf("err=%v, want EFORBIDDEN, Registration is closed.", err)
		}
		if n := hasher.hashes.Load(); n != 0 {
			t.Fatalf("hashes=%d, want 0", n)
		}
	})

	t.Run("Open", func(t *testing.T) {
		s, _, _ := newPasswordSignup(t)
		s.Open = true
		mustSignUp(t, s, "jo@example.com")
		mustSignUp(t, s, "ana@example.com")
	})

	t.Run("ErrEmailTaken", func(t *testing.T) {
		s, _, _ := newPasswordSignup(t)
		s.Open = true
		mustSignUp(t, s, "jo@example.com")
		_, _, err := s.SignUp(context.Background(), deploykit.Signup{Name: "Jo", Email: "JO@example.com", Password: strongPassword})
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
	})

	nameRequired := fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."}
	emailInvalid := fieldWant{Field: "email", Code: deploykit.FieldInvalid, Message: "Enter an email address, like you@company.com."}
	passwordTooShort := fieldWant{Field: "password", Code: deploykit.FieldTooShort, Message: "Use at least 12 characters."}
	for _, tt := range []struct {
		name string
		in   deploykit.Signup
		want []fieldWant
	}{
		{"ErrNoName", deploykit.Signup{Name: " ", Email: "jo@example.com", Password: strongPassword}, []fieldWant{nameRequired}},
		{"ErrBadEmail", deploykit.Signup{Name: "Jo", Email: "jo", Password: strongPassword}, []fieldWant{emailInvalid}},
		{"ErrEmailTooLong", deploykit.Signup{Name: "Jo", Email: strings.Repeat("a", 300) + "@example.com", Password: strongPassword}, []fieldWant{{Field: "email", Code: deploykit.FieldTooLong, Message: "Use a shorter email address."}}},
		{"ErrShortPassword", deploykit.Signup{Name: "Jo", Email: "jo@example.com", Password: "short"}, []fieldWant{passwordTooShort}},
		{"ErrLongPassword", deploykit.Signup{Name: "Jo", Email: "jo@example.com", Password: strings.Repeat("a", deploykit.MaxPasswordLen+1)}, []fieldWant{{Field: "password", Code: deploykit.FieldTooLong, Message: "Use a shorter password."}}},
		{"ErrAll", deploykit.Signup{Name: " ", Email: "jo", Password: "short"}, []fieldWant{nameRequired, emailInvalid, passwordTooShort}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, _, hasher := newPasswordSignup(t)
			_, _, err := s.SignUp(context.Background(), tt.in)
			mustFields(t, err, deploykit.EINVALID, tt.want...)
			if n := hasher.hashes.Load(); n != 0 {
				t.Fatalf("hashes=%d, want 0", n)
			}
		})
	}

	t.Run("ErrClientLimit", func(t *testing.T) {
		s, _, _ := newPasswordSignup(t)
		s.ClientLimit = deploykit.Limit{Burst: 2, Every: time.Hour}
		ctx := context.Background()
		for range 2 {
			s.SignUp(ctx, deploykit.Signup{Name: "Jo", Email: "jo@example.com", Password: "short"})
		}
		_, _, err := s.SignUp(ctx, deploykit.Signup{Name: "Jo", Email: "jo@example.com", Password: strongPassword, Client: "a"})
		if deploykit.ErrorCode(err) == deploykit.ETOOMANYREQUESTS {
			t.Fatal("invalid attempts without a client counted")
		}
		s2, _, _ := newPasswordSignup(t)
		s2.Open = true
		s2.ClientLimit = deploykit.Limit{Burst: 2, Every: time.Hour}
		s2.SignUp(ctx, deploykit.Signup{Name: "A", Email: "a@example.com", Password: strongPassword, Client: "a"})
		s2.SignUp(ctx, deploykit.Signup{Name: "A", Email: "a@example.com", Password: strongPassword, Client: "a"})
		_, _, err = s2.SignUp(ctx, deploykit.Signup{Name: "B", Email: "b@example.com", Password: strongPassword, Client: "a"})
		if code := deploykit.ErrorCode(err); code != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("third from one client: code=%q, want %q", code, deploykit.ETOOMANYREQUESTS)
		}
		if _, _, err := s2.SignUp(ctx, deploykit.Signup{Name: "B", Email: "b@example.com", Password: strongPassword, Client: "b"}); err != nil {
			t.Fatalf("from another client: %v", err)
		}
	})

	// A user whose password couldn't be stored is removed, or the first
	// would close registration with an account no one can use.
	t.Run("ErrSetPassword", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		users := sqlite.NewUserService(db)
		s := deploykit.NewPasswordSignup(users, failingPasswords{sqlite.NewPasswordService(db)}, sqlite.NewOrganizationService(db), sqlite.NewSessionService(db), cheapHasher(), inmem.NewRateLimiter())
		ctx := context.Background()
		if _, _, err := s.SignUp(ctx, deploykit.Signup{Name: "Jo", Email: "jo@example.com", Password: strongPassword}); err == nil {
			t.Fatal("want an error")
		}
		state, err := s.SignupState(ctx)
		if err != nil || !state.Open || !state.FirstUser {
			t.Fatalf("state=%+v err=%v, want still open for a first user", state, err)
		}
	})

	// Likewise a user whose organization couldn't be made, who would
	// have nowhere to work.
	t.Run("ErrCreateOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := deploykit.NewPasswordSignup(sqlite.NewUserService(db), sqlite.NewPasswordService(db), failingOrganizations{sqlite.NewOrganizationService(db)}, sqlite.NewSessionService(db), cheapHasher(), inmem.NewRateLimiter())
		ctx := context.Background()
		if _, _, err := s.SignUp(ctx, deploykit.Signup{Name: "Jo", Email: "jo@example.com", Password: strongPassword}); err == nil {
			t.Fatal("want an error")
		}
		state, err := s.SignupState(ctx)
		if err != nil || !state.Open || !state.FirstUser {
			t.Fatalf("state=%+v err=%v, want still open for a first user", state, err)
		}
	})
}

func TestPasswordSignup_SignUp_FirstUserRace(t *testing.T) {
	t.Parallel()

	s, db, _ := newPasswordSignup(t)
	var wg sync.WaitGroup
	var created atomic.Int32
	for i := range 8 {
		wg.Go(func() {
			_, _, err := s.SignUp(context.Background(), deploykit.Signup{Name: "U", Email: fmt.Sprintf("u%d@example.com", i), Password: strongPassword})
			if err == nil {
				created.Add(1)
			} else if deploykit.ErrorCode(err) != deploykit.EFORBIDDEN {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := created.Load(); n != 1 {
		t.Fatalf("created %d users, want 1", n)
	}
	if n := sqlitetest.MustCountRows(t, db, "organizations"); n != 1 {
		t.Fatalf("organizations=%d, want 1", n)
	}
}

func TestPasswordSignup_SignupState(t *testing.T) {
	t.Parallel()

	s, _, _ := newPasswordSignup(t)
	ctx := context.Background()
	if got, _ := s.SignupState(ctx); got != (deploykit.SignupState{Open: true, FirstUser: true}) {
		t.Fatalf("fresh: %+v", got)
	}
	mustSignUp(t, s, "jo@example.com")
	if got, _ := s.SignupState(ctx); got != (deploykit.SignupState{}) {
		t.Fatalf("after first: %+v", got)
	}
	s.Open = true
	if got, _ := s.SignupState(ctx); got != (deploykit.SignupState{Open: true}) {
		t.Fatalf("open: %+v", got)
	}
}

type hashCountingHasher struct {
	deploykit.PasswordHasher
	hashes atomic.Int32
}

func (h *hashCountingHasher) Hash(password string) (string, error) {
	h.hashes.Add(1)
	return h.PasswordHasher.Hash(password)
}

type failingPasswords struct{ deploykit.PasswordService }

func (failingPasswords) SetPasswordHash(context.Context, deploykit.UserID, string) error {
	return errors.New("disk full")
}

type failingOrganizations struct{ deploykit.OrganizationService }

func (failingOrganizations) CreateOrganization(context.Context, *deploykit.Organization, deploykit.UserID) error {
	return errors.New("disk full")
}

func cheapHasher() deploykit.PasswordHasher {
	return &argon2.Hasher{Memory: 64, Time: 1, Threads: 1}
}

func newPasswordSignup(tb testing.TB) (*deploykit.PasswordSignup, *sqlite.DB, *hashCountingHasher) {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	hasher := &hashCountingHasher{PasswordHasher: cheapHasher()}
	s := deploykit.NewPasswordSignup(sqlite.NewUserService(db), sqlite.NewPasswordService(db), sqlite.NewOrganizationService(db), sqlite.NewSessionService(db), hasher, inmem.NewRateLimiter())
	return s, db, hasher
}

func mustSignUp(tb testing.TB, s *deploykit.PasswordSignup, email string) *deploykit.Session {
	tb.Helper()
	session, _, err := s.SignUp(context.Background(), deploykit.Signup{Name: "Jo", Email: email, Password: strongPassword})
	if err != nil {
		tb.Fatal(err)
	}
	return session
}
