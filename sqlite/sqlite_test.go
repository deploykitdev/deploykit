package sqlite_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestDB_Open(t *testing.T) {
	t.Parallel()

	t.Run("Reopen", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "db")
		for range 2 {
			db := sqlite.NewDB(path)
			if err := db.Open(); err != nil {
				t.Fatal(err)
			}
			var mode string
			tx := MustBeginTx(t, db, "")
			mustQueryRow(t, tx, `PRAGMA journal_mode`, nil, &mode)
			tx.Rollback()
			if got, want := mode, "wal"; got != want {
				t.Fatalf("journal_mode=%q, want %q", got, want)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})

	// The driver reads the path as a URI, where these characters mean something.
	t.Run("PrivateFilesAtPathWithURICharacters", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "a?b#c%41d e")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "db")
		sqlitetest.MustOpen(t, path)

		for _, name := range []string{path, path + "-wal", path + "-shm"} {
			fi, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := fi.Mode().Perm(), os.FileMode(0o600); got != want {
				t.Errorf("%s: mode=%v, want %v", filepath.Base(name), got, want)
			}
		}
	})

	t.Run("ErrAlreadyOpened", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		if err := db.Open(); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("ErrPathRequired", func(t *testing.T) {
		if err := sqlite.NewDB("").Open(); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestDB_BeginTx(t *testing.T) {
	t.Parallel()

	// The second write transaction waits for the one writer connection,
	// which the first holds until it ends: without a timeout, forever.
	t.Run("ErrWriteTimeout", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		db.WriteTimeout = 50 * time.Millisecond

		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		outer, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer outer.Rollback()
		if _, err := db.BeginTx(context.Background(), nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err=%v, want %v", err, context.DeadlineExceeded)
		}
	})

	t.Run("SlowWriteLogged", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		var buf bytes.Buffer
		db.Logger = slog.New(slog.NewTextHandler(&buf, nil))
		db.SlowWrite = time.Nanosecond

		tx, err := db.BeginTx(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := tx.Rollback(); !errors.Is(err, sql.ErrTxDone) {
			t.Fatalf("Rollback after Commit: err=%v, want %v", err, sql.ErrTxDone)
		}

		log := buf.String()
		if got := strings.Count(log, "slow write transaction"); got != 1 {
			t.Fatalf("logged %d times, want once:\n%s", got, log)
		}
		if !strings.Contains(log, "caller=sqlite_test.go:") {
			t.Fatalf("log has no caller:\n%s", log)
		}
	})

	t.Run("ErrReadOnly", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY)`); err == nil {
			t.Fatal("expected a read-only transaction to refuse a write")
		}
	})
}

// Every write transaction reads before it writes, the shape that fails with
// "database is locked" unless writes go through one connection that takes
// the write lock at BEGIN.
func TestDB_ConcurrentWrites(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	tx := MustBeginTx(t, db, `CREATE TABLE counter (n INTEGER NOT NULL) STRICT; INSERT INTO counter VALUES (0);`)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	const writers, readers, rounds = 20, 10, 20
	var wg sync.WaitGroup
	errs := make(chan error, writers+readers)
	for range writers {
		wg.Go(func() {
			for range rounds {
				if err := increment(ctx, db); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	for range readers {
		wg.Go(func() {
			for range rounds {
				if _, err := count(ctx, db); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	n, err := count(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := n, writers*rounds; got != want {
		t.Fatalf("n=%d, want %d", got, want)
	}
}

func increment(ctx context.Context, db *sqlite.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT n FROM counter`).Scan(&n); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE counter SET n = ?`, n+1); err != nil {
		return err
	}
	return tx.Commit()
}

func count(ctx context.Context, db *sqlite.DB) (int, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int
	err = tx.QueryRowContext(ctx, `SELECT n FROM counter`).Scan(&n)
	return n, err
}

func TestNullTime(t *testing.T) {
	t.Parallel()

	t.Run("RoundTrip", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, timeTable)

		lisbon := time.FixedZone("WET+1", 3600)
		in := time.Date(2026, 12, 14, 19, 34, 5, 123456789, lisbon)
		if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, (*sqlite.NullTime)(&in)); err != nil {
			t.Fatal(err)
		}

		var raw string
		if err := tx.QueryRow(`SELECT at FROM t`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if got, want := raw, "2026-12-14T18:34:05.123Z"; got != want {
			t.Fatalf("stored=%q, want %q", got, want)
		}

		var out time.Time
		if err := tx.QueryRow(`SELECT at FROM t`).Scan((*sqlite.NullTime)(&out)); err != nil {
			t.Fatal(err)
		}
		if want := in.Truncate(time.Millisecond); !out.Equal(want) {
			t.Fatalf("read=%v, want %v", out, want)
		}
		if got, want := out.Location(), time.UTC; got != want {
			t.Fatalf("location=%v, want %v", got, want)
		}
	})

	t.Run("CheckRejectsUnconvertedTime", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, timeTable)

		for _, v := range []any{time.Now(), "2026-12-14 18:34:05", "2026-12-14T18:34:05Z", ""} {
			if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, v); err == nil {
				t.Fatalf("stored %v, want the check to refuse it", v)
			}
		}
	})

	t.Run("ZeroIsNull", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, `CREATE TABLE t (at TEXT) STRICT`)

		var zero time.Time
		if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, (*sqlite.NullTime)(&zero)); err != nil {
			t.Fatal(err)
		}
		var isNull bool
		if err := tx.QueryRow(`SELECT at IS NULL FROM t`).Scan(&isNull); err != nil {
			t.Fatal(err)
		}
		if !isNull {
			t.Fatal("zero time was not stored as NULL")
		}

		out := time.Now()
		if err := tx.QueryRow(`SELECT at FROM t`).Scan((*sqlite.NullTime)(&out)); err != nil {
			t.Fatal(err)
		}
		if !out.IsZero() {
			t.Fatalf("read=%v, want the zero time", out)
		}
	})

	// With RFC3339Nano, "…05Z" sorts after "…05.5Z" as text.
	t.Run("TextOrderIsTimeOrder", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, `CREATE TABLE t (at TEXT) STRICT`)

		base := time.Date(2026, 12, 14, 18, 34, 5, 0, time.UTC)
		times := []time.Time{base.Add(500 * time.Millisecond), base, base.Add(time.Second)}
		for _, at := range times {
			if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, (*sqlite.NullTime)(&at)); err != nil {
				t.Fatal(err)
			}
		}

		rows, err := tx.Query(`SELECT at FROM t ORDER BY at`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []time.Time
		for rows.Next() {
			var at time.Time
			if err := rows.Scan((*sqlite.NullTime)(&at)); err != nil {
				t.Fatal(err)
			}
			got = append(got, at)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		want := []time.Time{base, base.Add(500 * time.Millisecond), base.Add(time.Second)}
		for i := range want {
			if !got[i].Equal(want[i]) {
				t.Fatalf("order=%v, want %v", got, want)
			}
		}
	})

	t.Run("ByValue", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, `CREATE TABLE t (at TEXT) STRICT`)

		in := time.Date(2026, 12, 14, 18, 34, 5, 0, time.UTC)
		if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, sqlite.NullTime(in)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ScanCutsToMilliseconds", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, `CREATE TABLE t (at TEXT) STRICT; INSERT INTO t VALUES ('2026-12-14T19:34:05.123456789+01:00');`)

		var out time.Time
		if err := tx.QueryRow(`SELECT at FROM t`).Scan((*sqlite.NullTime)(&out)); err != nil {
			t.Fatal(err)
		}
		if want := time.Date(2026, 12, 14, 18, 34, 5, 123000000, time.UTC); !out.Equal(want) || out.Location() != time.UTC {
			t.Fatalf("read=%v, want %v", out, want)
		}
	})

	t.Run("ErrYearOutOfRange", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, `CREATE TABLE t (at TEXT) STRICT`)

		for _, in := range []time.Time{
			time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC),
		} {
			if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, (*sqlite.NullTime)(&in)); err == nil {
				t.Fatalf("stored %v, want an error", in)
			}
		}
	})

	// The driver returns a time.Time, not a string, for a DATETIME column.
	t.Run("DatetimeColumn", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		tx := MustBeginTx(t, db, `CREATE TABLE t (at DATETIME)`)

		in := time.Date(2026, 12, 14, 18, 34, 5, 123000000, time.UTC)
		if _, err := tx.Exec(`INSERT INTO t (at) VALUES (?)`, (*sqlite.NullTime)(&in)); err != nil {
			t.Fatal(err)
		}
		var out time.Time
		if err := tx.QueryRow(`SELECT at FROM t`).Scan((*sqlite.NullTime)(&out)); err != nil {
			t.Fatal(err)
		}
		if !out.Equal(in) {
			t.Fatalf("read=%v, want %v", out, in)
		}
	})
}

const timeTable = `CREATE TABLE t (at TEXT NOT NULL CHECK (at IS strftime('%Y-%m-%dT%H:%M:%fZ', at))) STRICT`

// MustBeginTx begins a write transaction, runs schema in it, and rolls it
// back when the test ends.
func MustBeginTx(tb testing.TB, db *sqlite.DB, schema string) *sqlite.Tx {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { tx.Rollback() })
	if _, err := tx.Exec(schema); err != nil {
		tb.Fatal(err)
	}
	return tx
}

func mustFieldError(tb testing.TB, err error, code, field, fieldCode, message string) {
	tb.Helper()
	if got := deploykit.ErrorCode(err); got != code {
		tb.Fatalf("code=%q, want %q (err=%v)", got, code, err)
	}
	fields := deploykit.ErrorFields(err)
	if len(fields) != 1 {
		tb.Fatalf("fields=%+v, want one", fields)
	}
	if f := fields[0]; f.Field != field || f.Code != fieldCode || f.Message() != message {
		tb.Fatalf("field error=%s %s %q, want %s %s %q", f.Field, f.Code, f.Message(), field, fieldCode, message)
	}
}
