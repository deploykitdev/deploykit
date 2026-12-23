package sqlite_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestSessionService_CreateSession(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		session := &deploykit.Session{UserID: user.ID, Client: "203.0.113.7", UserAgent: "Firefox"}
		token, err := s.CreateSession(ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(session.ID.String(), "sess_") || !strings.HasPrefix(token, "dks_") {
			t.Fatalf("ID=%q token=%q, want sess_ and dks_", session.ID, token)
		}
		if !session.CreatedAt.Equal(now) || !session.ActiveAt.Equal(now) || !session.ExpiresAt.Equal(now.Add(deploykit.SessionLifetime)) || !session.ConfirmedAt.Equal(now) {
			t.Fatalf("CreatedAt=%v ActiveAt=%v ExpiresAt=%v ConfirmedAt=%v", session.CreatedAt, session.ActiveAt, session.ExpiresAt, session.ConfirmedAt)
		}

		got, err := s.FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != session.ID || got.User == nil || got.User.ID != user.ID {
			t.Fatalf("got %+v, want session %s of user %s", got, session.ID, user.ID)
		}
		if got.Client != "203.0.113.7" || got.UserAgent != "Firefox" {
			t.Fatalf("Client=%q UserAgent=%q, want 203.0.113.7 and Firefox", got.Client, got.UserAgent)
		}
		if !got.CreatedAt.Equal(now) || !got.ActiveAt.Equal(now) || !got.ExpiresAt.Equal(session.ExpiresAt) || !got.ConfirmedAt.Equal(now) {
			t.Fatalf("CreatedAt=%v ActiveAt=%v ExpiresAt=%v ConfirmedAt=%v", got.CreatedAt, got.ActiveAt, got.ExpiresAt, got.ConfirmedAt)
		}
	})

	// A long User-Agent is cut, between characters: here a two-byte one
	// straddles the limit, so it goes whole.
	t.Run("CutsUserAgent", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		prefix := strings.Repeat("a", deploykit.MaxSessionUserAgentLen-1)
		session := &deploykit.Session{UserID: user.ID, UserAgent: prefix + "é and more"}
		token, err := sqlite.NewSessionService(db).CreateSession(ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		if session.UserAgent != prefix {
			t.Fatalf("UserAgent is %d bytes, want the %d before the é", len(session.UserAgent), len(prefix))
		}
		got, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if got.UserAgent != prefix {
			t.Fatalf("stored UserAgent is %d bytes, want %d", len(got.UserAgent), len(prefix))
		}
	})

	t.Run("StoresOnlyHash", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		token, err := sqlite.NewSessionService(db).CreateSession(ctx, &deploykit.Session{UserID: user.ID})
		if err != nil {
			t.Fatal(err)
		}

		tx := MustBeginTx(t, db, "")
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM sessions WHERE token_hash = ?`, deploykit.HashToken(token)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		var leaked int
		if err := tx.QueryRow(`SELECT count(*) FROM sessions WHERE instr(id || user_id || token_hash, ?) > 0`, token[len("dks_"):]).Scan(&leaked); err != nil {
			t.Fatal(err)
		}
		if n != 1 || leaked != 0 {
			t.Fatalf("rows by hash=%d, rows holding the token=%d; want 1 and 0", n, leaked)
		}
	})

	t.Run("ErrUserNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		MustDeleteUser(t, ctx, db, user.ID)

		_, err := sqlite.NewSessionService(db).CreateSession(ctx, &deploykit.Session{UserID: user.ID})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestSessionService_FindSessionByToken(t *testing.T) {
	t.Parallel()

	t.Run("ErrExpired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		token, err := s.CreateSession(ctx, &deploykit.Session{UserID: user.ID})
		if err != nil {
			t.Fatal(err)
		}

		now = start.Add(deploykit.SessionLifetime - time.Millisecond)
		if _, err := s.FindSessionByToken(ctx, token); err != nil {
			t.Fatalf("just before expiry: %v", err)
		}
		now = start.Add(deploykit.SessionLifetime)
		_, err = s.FindSessionByToken(ctx, token)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("at expiry: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("ErrUnknownToken", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		_, err := sqlite.NewSessionService(db).FindSessionByToken(context.Background(), deploykit.NewSessionToken())
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestSessionService_FindSessions(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		mustCreateSession(t, db, jo.ID) // expires before the others begin

		now = start.Add(deploykit.SessionLifetime)
		a, _ := mustCreateSession(t, db, jo.ID)
		now = now.Add(time.Minute)
		b, _ := mustCreateSession(t, db, jo.ID)
		now = now.Add(time.Minute)
		c, _ := mustCreateSession(t, db, jo.ID)
		mustCreateSession(t, db, ana.ID)
		now = now.Add(time.Hour)
		if err := s.TouchSession(ctx, a); err != nil {
			t.Fatal(err)
		}

		got, n, err := s.FindSessions(ctx, jo.ID, deploykit.SessionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustSessionIDs(t, got, a, c, b)
		if n != 3 {
			t.Fatalf("n=%d, want 3", n)
		}
		if got[0].Client != a.Client || !got[0].ActiveAt.Equal(a.ActiveAt) || !got[0].ExpiresAt.Equal(a.ExpiresAt) || got[0].User != nil {
			t.Fatalf("first=%+v, want %+v without its user", got[0], a)
		}

		got, n, err = s.FindSessions(ctx, jo.ID, deploykit.SessionFilter{Offset: 1, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		mustSessionIDs(t, got, c)
		if n != 3 {
			t.Fatalf("with a limit: n=%d, want 3", n)
		}
	})

	t.Run("SameActiveAt", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		older, _ := mustCreateSession(t, db, jo.ID)
		newer, _ := mustCreateSession(t, db, jo.ID)

		got, _, err := sqlite.NewSessionService(db).FindSessions(ctx, jo.ID, deploykit.SessionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustSessionIDs(t, got, newer, older)
	})

	t.Run("ZeroUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		mustCreateSession(t, db, jo.ID)

		got, n, err := sqlite.NewSessionService(db).FindSessions(ctx, deploykit.UserID{}, deploykit.SessionFilter{})
		if err != nil || n != 0 || len(got) != 0 {
			t.Fatalf("sessions=%+v n=%d err=%v, want none", got, n, err)
		}
	})
}

func TestSessionService_TouchSession(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		session, token := mustCreateSession(t, db, user.ID)

		now = start.Add(time.Hour)
		if err := s.TouchSession(ctx, session); err != nil {
			t.Fatal(err)
		}
		if !session.ActiveAt.Equal(now) || !session.ExpiresAt.Equal(now.Add(deploykit.SessionLifetime)) {
			t.Fatalf("ActiveAt=%v ExpiresAt=%v, want now and SessionLifetime after", session.ActiveAt, session.ExpiresAt)
		}
		got, err := s.FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if !got.ActiveAt.Equal(session.ActiveAt) || !got.ExpiresAt.Equal(session.ExpiresAt) || !got.CreatedAt.Equal(start) {
			t.Fatalf("stored CreatedAt=%v ActiveAt=%v ExpiresAt=%v", got.CreatedAt, got.ActiveAt, got.ExpiresAt)
		}
	})

	t.Run("ExtendsExpiry", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		used, usedToken := mustCreateSession(t, db, user.ID)
		_, idleToken := mustCreateSession(t, db, user.ID)

		now = start.Add(deploykit.SessionLifetime - time.Millisecond)
		if err := s.TouchSession(ctx, used); err != nil {
			t.Fatal(err)
		}
		now = start.Add(deploykit.SessionLifetime + time.Hour)
		if _, err := s.FindSessionByToken(ctx, usedToken); err != nil {
			t.Fatalf("touched session: %v", err)
		}
		_, err := s.FindSessionByToken(ctx, idleToken)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("idle session: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("ErrExpired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		session, token := mustCreateSession(t, db, user.ID)

		now = start.Add(deploykit.SessionLifetime)
		err := sqlite.NewSessionService(db).TouchSession(ctx, session)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		if !session.ActiveAt.Equal(start) {
			t.Fatalf("ActiveAt=%v, want %v", session.ActiveAt, start)
		}
		if _, err := sqlite.NewSessionService(db).FindSessionByToken(ctx, token); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("after the touch: err=%v, want ENOTFOUND", err)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		session := &deploykit.Session{ID: deploykit.NewID[deploykit.Session](&deploykit.IDGenerator{}, time.Now())}
		err := sqlite.NewSessionService(db).TouchSession(context.Background(), session)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestSessionService_ConfirmSession(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		session, token := mustCreateSession(t, db, user.ID)

		now = start.Add(time.Hour)
		if err := s.ConfirmSession(ctx, session); err != nil {
			t.Fatal(err)
		}
		got, err := s.FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if !session.ConfirmedAt.Equal(now) || !got.ConfirmedAt.Equal(now) || !got.ActiveAt.Equal(start) {
			t.Fatalf("ConfirmedAt=%v, stored %v, ActiveAt=%v", session.ConfirmedAt, got.ConfirmedAt, got.ActiveAt)
		}
	})

	t.Run("ErrOtherUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		session, token := mustCreateSession(t, db, jo.ID)

		now = start.Add(time.Hour)
		err := s.ConfirmSession(ctx, &deploykit.Session{ID: session.ID, UserID: ana.ID})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		err = s.ConfirmSession(ctx, &deploykit.Session{ID: session.ID})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("zero user: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		got, err := s.FindSessionByToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if !got.ConfirmedAt.Equal(start) {
			t.Fatalf("ConfirmedAt=%v, want %v", got.ConfirmedAt, start)
		}
	})

	t.Run("ErrExpired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		session, _ := mustCreateSession(t, db, user.ID)

		now = start.Add(deploykit.SessionLifetime)
		err := sqlite.NewSessionService(db).ConfirmSession(ctx, session)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		if !session.ConfirmedAt.Equal(start) {
			t.Fatalf("ConfirmedAt=%v, want %v", session.ConfirmedAt, start)
		}
	})
}

func TestSessionService_DeleteSession(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		session, token := mustCreateSession(t, db, user.ID)

		if err := s.DeleteSession(ctx, user.ID, session.ID); err != nil {
			t.Fatal(err)
		}
		_, err := s.FindSessionByToken(ctx, token)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("after delete: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		err = s.DeleteSession(ctx, user.ID, session.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("second delete: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("ErrZeroUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		session, token := mustCreateSession(t, db, user.ID)

		err := s.DeleteSession(ctx, deploykit.UserID{}, session.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		if _, err := s.FindSessionByToken(ctx, token); err != nil {
			t.Fatalf("session: %v", err)
		}
	})

	t.Run("ErrOtherUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		session, token := mustCreateSession(t, db, jo.ID)

		err := s.DeleteSession(ctx, ana.ID, session.ID)
		if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Session not found." {
			t.Fatalf("err=%v, want ENOTFOUND, Session not found.", err)
		}
		if _, err := s.FindSessionByToken(ctx, token); err != nil {
			t.Fatalf("Jo's session: %v", err)
		}
	})

	t.Run("UserDeleted", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		token, err := sqlite.NewSessionService(db).CreateSession(ctx, &deploykit.Session{UserID: user.ID})
		if err != nil {
			t.Fatal(err)
		}
		if err := sqlite.NewPasswordService(db).SetPasswordHash(ctx, user.ID, "hash"); err != nil {
			t.Fatal(err)
		}

		MustDeleteUser(t, ctx, db, user.ID)
		_, err = sqlite.NewSessionService(db).FindSessionByToken(ctx, token)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("session: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		_, err = sqlite.NewPasswordService(db).FindPasswordHash(ctx, user.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("password: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestSessionService_DeleteUserSessions(t *testing.T) {
	t.Parallel()

	t.Run("Except", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		keep, keepToken := mustCreateSession(t, db, jo.ID)
		_, otherToken := mustCreateSession(t, db, jo.ID)
		_, thirdToken := mustCreateSession(t, db, jo.ID)
		_, anaToken := mustCreateSession(t, db, ana.ID)

		if err := s.DeleteUserSessions(ctx, jo.ID, keep.ID); err != nil {
			t.Fatal(err)
		}
		for _, token := range []string{otherToken, thirdToken} {
			if _, err := s.FindSessionByToken(ctx, token); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
				t.Fatalf("other session: err=%v, want ENOTFOUND", err)
			}
		}
		for _, token := range []string{keepToken, anaToken} {
			if _, err := s.FindSessionByToken(ctx, token); err != nil {
				t.Fatalf("kept session: %v", err)
			}
		}
	})

	t.Run("All", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		_, joToken := mustCreateSession(t, db, jo.ID)
		_, joOtherToken := mustCreateSession(t, db, jo.ID)
		_, anaToken := mustCreateSession(t, db, ana.ID)

		if err := s.DeleteUserSessions(ctx, jo.ID, deploykit.SessionID{}); err != nil {
			t.Fatal(err)
		}
		for _, token := range []string{joToken, joOtherToken} {
			if _, err := s.FindSessionByToken(ctx, token); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
				t.Fatalf("Jo's session: err=%v, want ENOTFOUND", err)
			}
		}
		if _, err := s.FindSessionByToken(ctx, anaToken); err != nil {
			t.Fatalf("Ana's session: %v", err)
		}
	})

	t.Run("None", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		if err := sqlite.NewSessionService(db).DeleteUserSessions(ctx, jo.ID, deploykit.SessionID{}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ZeroUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewSessionService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, token := mustCreateSession(t, db, jo.ID)

		if err := s.DeleteUserSessions(ctx, deploykit.UserID{}, deploykit.SessionID{}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FindSessionByToken(ctx, token); err != nil {
			t.Fatalf("Jo's session: %v", err)
		}
	})
}

func TestPasswordService(t *testing.T) {
	t.Parallel()

	t.Run("SetAndReplace", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPasswordService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		_, err := s.FindPasswordHash(ctx, user.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("before set: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		for _, hash := range []string{"first", "second"} {
			if err := s.SetPasswordHash(ctx, user.ID, hash); err != nil {
				t.Fatal(err)
			}
			got, err := s.FindPasswordHash(ctx, user.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got != hash {
				t.Fatalf("hash=%q, want %q", got, hash)
			}
		}
	})

	t.Run("ErrUserNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		MustDeleteUser(t, ctx, db, user.ID)

		err := sqlite.NewPasswordService(db).SetPasswordHash(ctx, user.ID, "hash")
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func mustCreateSession(tb testing.TB, db *sqlite.DB, userID deploykit.UserID) (*deploykit.Session, string) {
	tb.Helper()
	session := &deploykit.Session{UserID: userID}
	token, err := sqlite.NewSessionService(db).CreateSession(context.Background(), session)
	if err != nil {
		tb.Fatal(err)
	}
	return session, token
}

func mustSessionIDs(tb testing.TB, got []*deploykit.Session, want ...*deploykit.Session) {
	tb.Helper()
	ids := func(sessions []*deploykit.Session) []deploykit.SessionID {
		var ids []deploykit.SessionID
		for _, s := range sessions {
			ids = append(ids, s.ID)
		}
		return ids
	}
	if !slices.Equal(ids(got), ids(want)) {
		tb.Fatalf("sessions=%v, want %v", ids(got), ids(want))
	}
}
