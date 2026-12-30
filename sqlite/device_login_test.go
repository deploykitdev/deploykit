package sqlite_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

type deviceLogins struct {
	*sqlite.DeviceLoginService
	db  *sqlite.DB
	now time.Time
	jo  *deploykit.User
}

func mustOpenDeviceLogins(tb testing.TB) *deviceLogins {
	tb.Helper()
	d := &deviceLogins{db: sqlitetest.MustOpenDB(tb), now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	d.db.Now = func() time.Time { return d.now }
	d.DeviceLoginService = sqlite.NewDeviceLoginService(d.db)
	d.jo = MustCreateUser(tb, context.Background(), d.db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
	return d
}

func (d *deviceLogins) mustStart(tb testing.TB) (secret, code string) {
	tb.Helper()
	secret, code, err := d.CreateDeviceLogin(context.Background(), &deploykit.DeviceLogin{Name: "laptop", Client: "203.0.113.9"})
	if err != nil {
		tb.Fatal(err)
	}
	return secret, code
}

func (d *deviceLogins) mustApprove(tb testing.TB, code string) {
	tb.Helper()
	if err := d.ApproveDeviceLogin(context.Background(), d.jo.ID, code); err != nil {
		tb.Fatal(err)
	}
}

func mustCode(tb testing.TB, err error, want string) {
	tb.Helper()
	if got := deploykit.ErrorCode(err); got != want {
		tb.Fatalf("code=%q, want %q: %v", got, want, err)
	}
}

func TestDeviceLoginService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("OK", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)

		result, err := d.CollectDeviceLogin(ctx, secret)
		if err != nil || !result.Pending() {
			t.Fatalf("before approval: result=%+v err=%v, want pending", result, err)
		}
		login, err := d.FindPendingDeviceLogin(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		if login.Name != "laptop" || login.Client != "203.0.113.9" || !login.CreatedAt.Equal(d.now) || !login.ExpiresAt.Equal(d.now.Add(10*time.Minute)) {
			t.Fatalf("login=%+v", login)
		}

		d.mustApprove(t, code)
		result, err = d.CollectDeviceLogin(ctx, secret)
		if err != nil || result.Pending() {
			t.Fatalf("after approval: result=%+v err=%v, want a token", result, err)
		}
		token, err := sqlite.NewAccessTokenService(d.db).FindAccessTokenBySecret(ctx, result.Secret)
		if err != nil {
			t.Fatal(err)
		}
		if token.UserID != d.jo.ID || token.Name != "laptop" || !token.ExpiresAt.Equal(d.now.Add(90*24*time.Hour)) {
			t.Fatalf("token=%+v, want Jo's for 90 days", token)
		}

		_, err = d.CollectDeviceLogin(ctx, secret)
		mustCode(t, err, deploykit.ENOTFOUND)
	})

	t.Run("StoresOnlyHashes", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)
		var leaked int
		if err := MustBeginTx(t, d.db, "").QueryRow(`SELECT count(*) FROM device_logins WHERE instr(secret_hash || code_hash || name, ?) + instr(secret_hash || code_hash || name, ?) > 0`,
			secret[len("dkd_"):], code[:4]).Scan(&leaked); err != nil {
			t.Fatal(err)
		}
		if leaked != 0 {
			t.Fatal("the row holds the secret or the code")
		}
	})

	t.Run("CollectOnceWhenRacing", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)
		d.mustApprove(t, code)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { d.CollectDeviceLogin(ctx, secret) })
		}
		wg.Wait()
		if n := sqlitetest.MustCountRows(t, d.db, "access_tokens"); n != 1 {
			t.Fatalf("tokens=%d, want 1", n)
		}
	})

	t.Run("LeavesOtherLoginsAlone", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		otherSecret, otherCode := d.mustStart(t)
		other, err := d.FindPendingDeviceLogin(ctx, otherCode)
		if err != nil {
			t.Fatal(err)
		}
		secret, code := d.mustStart(t)

		unknown := deploykit.NewDeviceCode()
		_, err = d.FindPendingDeviceLogin(ctx, unknown)
		mustCode(t, err, deploykit.ENOTFOUND)
		mustCode(t, d.ApproveDeviceLogin(ctx, d.jo.ID, unknown), deploykit.ENOTFOUND)
		_, err = d.CollectDeviceLogin(ctx, deploykit.NewDeviceLoginSecret())
		mustCode(t, err, deploykit.ENOTFOUND)

		d.mustApprove(t, code)
		if result, err := d.CollectDeviceLogin(ctx, otherSecret); err != nil || !result.Pending() {
			t.Fatalf("other: result=%+v err=%v, want still pending", result, err)
		}
		if result, err := d.CollectDeviceLogin(ctx, secret); err != nil || result.Pending() {
			t.Fatalf("result=%+v err=%v, want a token", result, err)
		}
		mustStored(t, other)(d.FindPendingDeviceLogin(ctx, otherCode))
	})

	t.Run("ErrApprovedCodeIsSpent", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		eve := MustCreateUser(t, ctx, d.db, &deploykit.User{Name: "Eve", Email: "eve@example.com"})
		secret, code := d.mustStart(t)
		d.mustApprove(t, code)

		mustCode(t, d.ApproveDeviceLogin(ctx, eve.ID, code), deploykit.ENOTFOUND)
		mustCode(t, d.RefuseDeviceLogin(ctx, code), deploykit.ENOTFOUND)
		_, err := d.FindPendingDeviceLogin(ctx, code)
		mustCode(t, err, deploykit.ENOTFOUND)
		if result, err := d.CollectDeviceLogin(ctx, secret); err != nil || result.Token.UserID != d.jo.ID {
			t.Fatalf("result=%+v err=%v, want Jo's token", result, err)
		}
	})

	t.Run("ErrRefused", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)
		if err := d.RefuseDeviceLogin(ctx, code); err != nil {
			t.Fatal(err)
		}
		mustCode(t, d.ApproveDeviceLogin(ctx, d.jo.ID, code), deploykit.ENOTFOUND)
		_, err := d.CollectDeviceLogin(ctx, secret)
		mustCode(t, err, deploykit.ENOTFOUND)
	})

	t.Run("ErrNoUserApprovesNothing", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)
		mustCode(t, d.ApproveDeviceLogin(ctx, deploykit.UserID{}, code), deploykit.ENOTFOUND)
		if result, err := d.CollectDeviceLogin(ctx, secret); err != nil || !result.Pending() {
			t.Fatalf("result=%+v err=%v, want still pending", result, err)
		}
	})

	t.Run("ErrExpired", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)
		d.now = d.now.Add(deploykit.DeviceLoginLifetime)
		mustCode(t, d.ApproveDeviceLogin(ctx, d.jo.ID, code), deploykit.ENOTFOUND)
		_, err := d.CollectDeviceLogin(ctx, secret)
		mustCode(t, err, deploykit.ENOTFOUND)
	})

	t.Run("ErrTooManyTokens", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		for range deploykit.MaxAccessTokens {
			mustCreateAccessToken(t, d.db, d.jo.ID, time.Time{})
		}
		_, code := d.mustStart(t)
		mustCode(t, d.ApproveDeviceLogin(ctx, d.jo.ID, code), deploykit.ECONFLICT)
	})

	t.Run("ErrTooManyPending", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		mustExec(t, d.db, `
			WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?1)
			INSERT INTO device_logins (id, secret_hash, code_hash, name, client, created_at, expires_at)
			SELECT 'devlogin_' || printf('%026d', i), 's' || i, 'c' || i, 'laptop', '', ?2, ?3 FROM n
		`, deploykit.MaxPendingDeviceLogins-1, (*sqlite.NullTime)(&d.now), (*sqlite.NullTime)(ptr(d.now.Add(deploykit.DeviceLoginLifetime))))
		d.mustStart(t)
		_, _, err := d.CreateDeviceLogin(ctx, &deploykit.DeviceLogin{Name: "laptop"})
		mustCode(t, err, deploykit.ETOOMANYREQUESTS)

		d.now = d.now.Add(deploykit.DeviceLoginLifetime)
		d.mustStart(t)
		if n := sqlitetest.MustCountRows(t, d.db, "device_logins"); n != 1 {
			t.Fatalf("rows=%d, want the expired ones gone", n)
		}
	})

	t.Run("DeletedWithItsUser", func(t *testing.T) {
		d := mustOpenDeviceLogins(t)
		secret, code := d.mustStart(t)
		d.mustApprove(t, code)
		MustDeleteUser(t, ctx, d.db, d.jo.ID)
		_, err := d.CollectDeviceLogin(ctx, secret)
		mustCode(t, err, deploykit.ENOTFOUND)
	})
}
