package sqlite_test

import (
	"context"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestKeyService_UseKeys(t *testing.T) {
	t.Parallel()

	const a, b, c = "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", "cccccccccccccccc"

	t.Run("OK", func(t *testing.T) {
		s := sqlite.NewKeyService(sqlitetest.MustOpenDB(t))
		ctx := context.Background()

		MustUseKeys(t, ctx, s, a)
		MustUseKeys(t, ctx, s, a)
	})

	t.Run("Rotate", func(t *testing.T) {
		s := sqlite.NewKeyService(sqlitetest.MustOpenDB(t))
		ctx := context.Background()

		MustUseKeys(t, ctx, s, a)
		MustUseKeys(t, ctx, s, b, a)
		MustUseKeys(t, ctx, s, b)
		MustUseKeys(t, ctx, s, a)
	})

	t.Run("ErrUnknownKey", func(t *testing.T) {
		s := sqlite.NewKeyService(sqlitetest.MustOpenDB(t))
		ctx := context.Background()
		MustUseKeys(t, ctx, s, a)
		MustUseKeys(t, ctx, s, b, a)

		err := s.UseKeys(ctx, []string{c})
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
		if msg := deploykit.ErrorMessage(err); !strings.Contains(msg, a) || !strings.Contains(msg, b) {
			t.Fatalf("message %q doesn't name the database's keys", msg)
		}
		if err := s.UseKeys(ctx, []string{c}); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("second try: err=%v, want ECONFLICT", err)
		}
	})
}

// A key that data is still sealed under can't be dropped, even though
// another of the database's keys is given.
func TestKeyService_UseKeys_ErrSealedUnderMissingKey(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	s := sqlite.NewKeyService(db)
	a, b, c := deploykit.NewKey(), deploykit.NewKey(), deploykit.NewKey()
	MustUseKeys(t, ctx, s, a.ID())
	MustUseKeys(t, ctx, s, b.ID(), a.ID())
	org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
	mustConnection(t, sqlite.NewConnectionService(db, mustSealer(t, a)), org.ID, "hetzner", "A")

	err := s.UseKeys(ctx, []string{c.ID(), b.ID()})
	if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
		t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
	}
	if msg := deploykit.ErrorMessage(err); !strings.Contains(msg, a.ID()) || strings.Contains(msg, b.ID()) {
		t.Fatalf("message %q doesn't name only the key the data is under", msg)
	}
	if err := s.UseKeys(ctx, []string{c.ID()}); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Fatalf("refused key recorded: err=%v, want ECONFLICT", err)
	}
	MustUseKeys(t, ctx, s, c.ID(), b.ID(), a.ID())
}

func MustUseKeys(tb testing.TB, ctx context.Context, s *sqlite.KeyService, ids ...string) {
	tb.Helper()
	if err := s.UseKeys(ctx, ids); err != nil {
		tb.Fatal(err)
	}
}
