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

func TestAccessTokenService_CreateAccessToken(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		db.Now = func() time.Time { return now }
		s := sqlite.NewAccessTokenService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		expires := now.Add(90*24*time.Hour + 123456789)
		token := &deploykit.AccessToken{UserID: user.ID, Name: "  CI  ", ExpiresAt: expires}
		secret, err := s.CreateAccessToken(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(token.ID.String(), "tok_") || !strings.HasPrefix(secret, "dkp_") || len(secret) != deploykit.AccessTokenSecretLen {
			t.Fatalf("ID=%q secret=%q, want tok_ and dkp_", token.ID, secret)
		}
		if token.Name != "CI" || len(token.Hint) != 4 || !strings.HasSuffix(secret, token.Hint) {
			t.Fatalf("Name=%q Hint=%q, want CI and the secret's last 4 characters", token.Name, token.Hint)
		}
		if !token.CreatedAt.Equal(now) || !token.UsedAt.IsZero() || !token.ExpiresAt.Equal(expires.Truncate(time.Millisecond)) {
			t.Fatalf("CreatedAt=%v UsedAt=%v ExpiresAt=%v", token.CreatedAt, token.UsedAt, token.ExpiresAt)
		}

		got, err := s.FindAccessTokenBySecret(ctx, secret)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != token.ID || got.User == nil || got.User.ID != user.ID {
			t.Fatalf("got %+v, want token %s of user %s", got, token.ID, user.ID)
		}
		if got.Name != "CI" || got.Hint != token.Hint || !got.CreatedAt.Equal(now) || !got.UsedAt.IsZero() || !got.ExpiresAt.Equal(token.ExpiresAt) {
			t.Fatalf("got %+v, want %+v", got, token)
		}
	})

	t.Run("StoresOnlyHash", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, secret := mustCreateAccessToken(t, db, user.ID, time.Time{})

		tx := MustBeginTx(t, db, "")
		var n, leaked int
		if err := tx.QueryRow(`SELECT count(*) FROM access_tokens WHERE secret_hash = ?`, deploykit.HashToken(secret)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(`SELECT count(*) FROM access_tokens WHERE instr(id || user_id || secret_hash || name, ?) > 0`, secret[len("dkp_"):]).Scan(&leaked); err != nil {
			t.Fatal(err)
		}
		if n != 1 || leaked != 0 {
			t.Fatalf("rows by hash=%d, rows holding the secret=%d; want 1 and 0", n, leaked)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		s := sqlite.NewAccessTokenService(db)
		_, err := s.CreateAccessToken(ctx, &deploykit.AccessToken{UserID: user.ID, Name: " "})
		mustFieldError(t, err, deploykit.EINVALID, "name", deploykit.FieldRequired, "Enter a name.")
		_, err = s.CreateAccessToken(ctx, &deploykit.AccessToken{UserID: user.ID, Name: "CI", ExpiresAt: now})
		mustFieldError(t, err, deploykit.EINVALID, "expiresAt", deploykit.FieldInvalid, "Choose a date in the future.")
		if n := sqlitetest.MustCountRows(t, db, "access_tokens"); n != 0 {
			t.Fatalf("rows=%d, want 0", n)
		}
	})

	t.Run("ErrUserNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		MustDeleteUser(t, ctx, db, user.ID)

		_, err := sqlite.NewAccessTokenService(db).CreateAccessToken(ctx, &deploykit.AccessToken{UserID: user.ID, Name: "CI"})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("ErrTooManyExpiredIncluded", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		mustCreateAccessToken(t, db, jo.ID, start.Add(time.Hour))
		for range deploykit.MaxAccessTokens - 1 {
			mustCreateAccessToken(t, db, jo.ID, time.Time{})
		}
		now = start.Add(2 * time.Hour)

		_, err := sqlite.NewAccessTokenService(db).CreateAccessToken(ctx, &deploykit.AccessToken{UserID: jo.ID, Name: "One more"})
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
		mustCreateAccessToken(t, db, ana.ID, time.Time{})
	})
}

func TestAccessTokenService_FindAccessTokenBySecret(t *testing.T) {
	t.Parallel()

	t.Run("ErrExpired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewAccessTokenService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, secret := mustCreateAccessToken(t, db, user.ID, start.Add(time.Hour))

		now = start.Add(time.Hour - time.Millisecond)
		if _, err := s.FindAccessTokenBySecret(ctx, secret); err != nil {
			t.Fatalf("just before expiry: %v", err)
		}
		now = start.Add(time.Hour)
		_, err := s.FindAccessTokenBySecret(ctx, secret)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("at expiry: code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("NeverExpires", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, secret := mustCreateAccessToken(t, db, user.ID, time.Time{})

		now = start.AddDate(50, 0, 0)
		if _, err := sqlite.NewAccessTokenService(db).FindAccessTokenBySecret(ctx, secret); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrUnknownSecret", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, secret := mustCreateAccessToken(t, db, user.ID, time.Time{})
		s := sqlite.NewAccessTokenService(db)

		for _, unknown := range []string{"", "dkp_", secret[:len(secret)-1], deploykit.HashToken(secret)} {
			_, err := s.FindAccessTokenBySecret(ctx, unknown)
			if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
				t.Fatalf("%q: code=%q, want %q", unknown, code, deploykit.ENOTFOUND)
			}
		}
	})

	t.Run("ErrSessionToken", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, token := mustCreateSession(t, db, user.ID)

		_, err := sqlite.NewAccessTokenService(db).FindAccessTokenBySecret(ctx, token)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestAccessTokenService_FindAccessTokens(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	now := start
	db.Now = func() time.Time { return now }
	s := sqlite.NewAccessTokenService(db)
	ctx := context.Background()
	jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
	ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
	expired, _ := mustCreateAccessToken(t, db, jo.ID, start.Add(time.Minute))
	now = start.Add(time.Second)
	newer, _ := mustCreateAccessToken(t, db, jo.ID, time.Time{})
	mustCreateAccessToken(t, db, ana.ID, time.Time{})
	now = start.Add(time.Hour)

	t.Run("NewestFirstExpiredIncluded", func(t *testing.T) {
		got, n, err := s.FindAccessTokens(ctx, jo.ID, deploykit.AccessTokenFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Fatalf("n=%d, want 2", n)
		}
		mustAccessTokenIDs(t, got, newer, expired)
		if got[0].User != nil {
			t.Fatal("user attached, want none")
		}
	})

	t.Run("Limit", func(t *testing.T) {
		got, n, err := s.FindAccessTokens(ctx, jo.ID, deploykit.AccessTokenFilter{Limit: 1, Offset: 1})
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Fatalf("n=%d, want 2", n)
		}
		mustAccessTokenIDs(t, got, expired)
	})

	t.Run("ZeroUserMatchesNone", func(t *testing.T) {
		got, n, err := s.FindAccessTokens(ctx, deploykit.UserID{}, deploykit.AccessTokenFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if n != 0 || len(got) != 0 {
			t.Fatalf("n=%d tokens=%d, want none", n, len(got))
		}
	})
}

func TestAccessTokenService_TouchAccessToken(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewAccessTokenService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		_, secret := mustCreateAccessToken(t, db, user.ID, time.Time{})
		other, otherSecret := mustCreateAccessToken(t, db, user.ID, time.Time{})
		other.User = user

		now = start.Add(time.Hour)
		token, err := s.FindAccessTokenBySecret(ctx, secret)
		if err != nil {
			t.Fatal(err)
		}
		if !token.NeedsTouch(now) {
			t.Fatal("a never used token doesn't need a touch")
		}
		if err := s.TouchAccessToken(ctx, token); err != nil {
			t.Fatal(err)
		}
		if !token.UsedAt.Equal(now) || token.NeedsTouch(now.Add(deploykit.AccessTokenUseInterval-time.Millisecond)) {
			t.Fatalf("UsedAt=%v, want %v", token.UsedAt, now)
		}
		got, err := s.FindAccessTokenBySecret(ctx, secret)
		if err != nil {
			t.Fatal(err)
		}
		if !got.UsedAt.Equal(now) {
			t.Fatalf("stored UsedAt=%v, want %v", got.UsedAt, now)
		}
		mustStored(t, other)(s.FindAccessTokenBySecret(ctx, otherSecret))
	})

	t.Run("ErrExpired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		now := start
		db.Now = func() time.Time { return now }
		s := sqlite.NewAccessTokenService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		token, _ := mustCreateAccessToken(t, db, user.ID, start.Add(time.Minute))

		now = start.Add(time.Minute)
		err := s.TouchAccessToken(ctx, token)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		if !token.UsedAt.IsZero() {
			t.Fatalf("UsedAt=%v, want it unset", token.UsedAt)
		}
	})
}

func TestAccessTokenService_DeleteAccessToken(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewAccessTokenService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		token, secret := mustCreateAccessToken(t, db, user.ID, time.Time{})
		other, otherSecret := mustCreateAccessToken(t, db, user.ID, time.Time{})
		other.User = user

		if err := s.DeleteAccessToken(ctx, user.ID, token.ID); err != nil {
			t.Fatal(err)
		}
		_, err := s.FindAccessTokenBySecret(ctx, secret)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		mustStored(t, other)(s.FindAccessTokenBySecret(ctx, otherSecret))
	})

	t.Run("ErrOtherUsers", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewAccessTokenService(db)
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		token, secret := mustCreateAccessToken(t, db, jo.ID, time.Time{})

		for _, userID := range []deploykit.UserID{ana.ID, {}} {
			err := s.DeleteAccessToken(ctx, userID, token.ID)
			if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
				t.Fatalf("as %q: code=%q, want %q", userID, code, deploykit.ENOTFOUND)
			}
		}
		if _, err := s.FindAccessTokenBySecret(ctx, secret); err != nil {
			t.Fatalf("token gone after another user's delete: %v", err)
		}
	})

	t.Run("WithUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		mustCreateAccessToken(t, db, user.ID, time.Time{})

		MustDeleteUser(t, ctx, db, user.ID)
		if n := sqlitetest.MustCountRows(t, db, "access_tokens"); n != 0 {
			t.Fatalf("rows=%d after the user was deleted, want 0", n)
		}
	})
}

func mustCreateAccessToken(tb testing.TB, db *sqlite.DB, userID deploykit.UserID, expiresAt time.Time) (*deploykit.AccessToken, string) {
	tb.Helper()
	token := &deploykit.AccessToken{UserID: userID, Name: "CI", ExpiresAt: expiresAt}
	secret, err := sqlite.NewAccessTokenService(db).CreateAccessToken(context.Background(), token)
	if err != nil {
		tb.Fatal(err)
	}
	return token, secret
}

func mustAccessTokenIDs(tb testing.TB, got []*deploykit.AccessToken, want ...*deploykit.AccessToken) {
	tb.Helper()
	ids := func(tokens []*deploykit.AccessToken) []deploykit.AccessTokenID {
		var ids []deploykit.AccessTokenID
		for _, t := range tokens {
			ids = append(ids, t.ID)
		}
		return ids
	}
	if !slices.Equal(ids(got), ids(want)) {
		tb.Fatalf("tokens=%v, want %v", ids(got), ids(want))
	}
}
