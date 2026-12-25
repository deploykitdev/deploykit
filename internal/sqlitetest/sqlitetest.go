package sqlitetest

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/sqlite"
)

// It is closed when the test ends.
func MustOpenDB(tb testing.TB) *sqlite.DB {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "db")
	MustWriteMigrated(tb, path)
	return MustOpen(tb, path)
}

func MustWriteMigrated(tb testing.TB, path string) {
	tb.Helper()
	b, err := migratedOnce()
	if err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		tb.Fatal(err)
	}
}

var migratedOnce = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "sqlitetest")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "db")
	db := sqlite.NewDB(path)
	if err := db.Open(); err != nil {
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// MustOpen opens the database file at path, which another DB may also
// have open, and closes it when the test ends.
func MustOpen(tb testing.TB, path string) *sqlite.DB {
	tb.Helper()
	db := sqlite.NewDB(path)
	db.WriteTimeout = 10 * time.Minute
	if err := db.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := db.Close(); err != nil {
			tb.Error(err)
		}
	})
	return db
}

// MustCountRows returns how many rows table holds, whoever they belong
// to: no service reads across every user or organization, so a test that
// must know nothing was left anywhere counts the table.
func MustCountRows(tb testing.TB, db *sqlite.DB, table string) int {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		tb.Fatal(err)
	}
	return n
}

// memberIDs is shared so members added in one millisecond still sort in
// the order they were added.
var memberIDs deploykit.IDGenerator

func MustAddMember(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID, userID deploykit.UserID, role deploykit.Role) *deploykit.Member {
	tb.Helper()
	// A second later than now, so the member sorts after the owner made
	// in the same millisecond by another generator.
	id := deploykit.NewID[deploykit.Member](&memberIDs, time.Now().Add(time.Second))
	const ts = "2026-12-17T09:30:00.000Z"

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		INSERT INTO members (id, organization_id, user_id, role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, id.String(), orgID.String(), userID.String(), string(role), ts, ts); err != nil {
		tb.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}

	member, err := sqlite.NewMemberService(db).FindMemberByID(context.Background(), orgID, id)
	if err != nil {
		tb.Fatal(err)
	}
	return member
}

func MustOwner(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID) *deploykit.Member {
	tb.Helper()
	role := deploykit.RoleOwner
	members, n, err := sqlite.NewMemberService(db).FindMembers(context.Background(), orgID, deploykit.MemberFilter{Role: &role})
	if err != nil {
		tb.Fatal(err)
	}
	if n != 1 {
		tb.Fatalf("owners=%d, want 1", n)
	}
	return members[0]
}
