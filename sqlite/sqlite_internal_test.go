package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func TestDB_Open_Pragmas(t *testing.T) {
	t.Parallel()
	db := mustOpenEmptyDB(t)

	for _, tt := range []struct {
		name   string
		pool   *sql.DB
		pragma string
		want   int
	}{
		{"Writer", db.write, "foreign_keys", 1},
		{"Writer", db.write, "busy_timeout", 5000},
		{"Writer", db.write, "synchronous", 1}, // NORMAL
		{"Writer", db.write, "query_only", 0},
		{"Reader", db.read, "foreign_keys", 1},
		{"Reader", db.read, "busy_timeout", 5000},
		{"Reader", db.read, "synchronous", 1},
		{"Reader", db.read, "query_only", 1},
	} {
		var got int
		if err := tt.pool.QueryRow(`PRAGMA ` + tt.pragma).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("%s: %s=%d, want %d", tt.name, tt.pragma, got, tt.want)
		}
	}
	if got := db.write.Stats().MaxOpenConnections; got != 1 {
		t.Errorf("writer MaxOpenConnections=%d, want 1", got)
	}
	var mode string
	if err := db.read.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode=%q, want wal", mode)
	}
}

func TestDB_BeginTx_TakesTheWriteLockBeforeTheFirstWrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "db")
	open := func() *DB {
		db := NewDB(path)
		db.migrations = fstest.MapFS{}
		return mustOpen(t, db)
	}
	db, anotherProcess := open(), open()
	if _, err := anotherProcess.write.Exec(`PRAGMA busy_timeout = 0`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if tx, err := anotherProcess.BeginTx(t.Context(), nil); !isBusy(err) {
		if err == nil {
			tx.Rollback()
		}
		t.Fatalf("err=%v, want SQLITE_BUSY", err)
	}
}

func TestDB_Open_WaitsLongerForOtherProcesses(t *testing.T) {
	t.Parallel()
	db := NewDB(filepath.Join(t.TempDir(), "db"))
	db.migrations = fstest.MapFS{"migration/0001_a.sql": {Data: []byte(`
		CREATE TABLE while_opening (busy_timeout INTEGER NOT NULL) STRICT;
		INSERT INTO while_opening SELECT timeout FROM pragma_busy_timeout;
	`)}}
	mustOpen(t, db)
	var got int64
	if err := db.write.QueryRow(`SELECT busy_timeout FROM while_opening`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := openBusyTimeout.Milliseconds(); got != want {
		t.Fatalf("busy_timeout=%d while opening, want %d", got, want)
	}
}

func TestDB_optimize(t *testing.T) {
	t.Parallel()
	db := mustOpenEmptyDB(t)
	outOfTime, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()

	if err := db.optimize(outOfTime); err != nil {
		t.Fatalf("out of time: err=%v, want nil, since optimizing is optional", err)
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := db.optimize(outOfTime); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("in a transaction nobody ended: err=%v, want %v", err, context.DeadlineExceeded)
	}
}

// Connections switching one new file to WAL together can get SQLITE_BUSY at
// once, whatever their busy_timeout (sqlite3BtreeSetVersion, from OP_JournalMode).
func TestDB_Open_ProcessesAtOnce(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("starts processes")
	}

	const processes, rounds = 8, 5
	paths := make([]string, rounds)
	for i := range paths {
		paths[i] = filepath.Join(t.TempDir(), "db")
	}
	var ready, opened sync.WaitGroup
	open := make(chan struct{})
	ready.Add(processes)
	for range processes {
		opened.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestHelperOpen$")
			// A race-enabled child otherwise sleeps a second before exiting.
			cmd.Env = append(os.Environ(), "SQLITE_TEST_OPEN="+strings.Join(paths, "\n"), "GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
			stdin, err := cmd.StdinPipe()
			stdout, err2 := cmd.StdoutPipe()
			if err := errors.Join(err, err2, cmd.Start()); err != nil {
				t.Error(err)
				ready.Done()
				return
			}
			stdout.Read(make([]byte, 1))
			ready.Done()
			<-open
			stdin.Close()
			out, _ := io.ReadAll(stdout)
			if err := cmd.Wait(); err != nil {
				t.Errorf("%v: %s", err, out)
			}
		})
	}
	ready.Wait()
	close(open)
	opened.Wait()
}

func TestHelperOpen(t *testing.T) {
	paths := os.Getenv("SQLITE_TEST_OPEN")
	if paths == "" {
		t.Skip("run by TestDB_Open_ProcessesAtOnce")
	}
	os.Stdout.WriteString("r")
	io.Copy(io.Discard, os.Stdin)
	start := time.Now()
	for i, path := range strings.Split(paths, "\n") {
		time.Sleep(time.Until(start.Add(time.Duration(i) * 50 * time.Millisecond)))
		db := NewDB(path)
		db.migrations = fstest.MapFS{}
		if err := db.Open(); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDB_BeginTx_Now(t *testing.T) {
	t.Parallel()
	db := mustOpenEmptyDB(t)
	db.Now = func() time.Time {
		return time.Date(2026, 12, 14, 19, 34, 5, 123456789, time.FixedZone("", 3600))
	}

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	want := time.Date(2026, 12, 14, 18, 34, 5, 123000000, time.UTC)
	if !tx.now.Equal(want) || tx.now.Location() != time.UTC {
		t.Fatalf("now=%v, want %v", tx.now, want)
	}
}

func TestFormatLimitOffset(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		limit, offset int
		want          string
	}{
		{0, 0, ""},
		{10, 0, "LIMIT 10"},
		{10, 20, "LIMIT 10 OFFSET 20"},
		{0, 20, "LIMIT -1 OFFSET 20"},
	} {
		if got := formatLimitOffset(tt.limit, tt.offset); got != tt.want {
			t.Errorf("formatLimitOffset(%d, %d)=%q, want %q", tt.limit, tt.offset, got, tt.want)
		}
	}
}

func TestIsUniqueViolation(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE) STRICT`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO t (id, name) VALUES (1, 'a')`); err != nil {
		t.Fatal(err)
	}

	t.Run("Unique", func(t *testing.T) {
		_, err := tx.Exec(`INSERT INTO t (id, name) VALUES (2, 'a')`)
		if !isUniqueViolation(err) {
			t.Fatalf("isUniqueViolation(%v)=false, want true", err)
		}
	})

	t.Run("PrimaryKey", func(t *testing.T) {
		_, err := tx.Exec(`INSERT INTO t (id, name) VALUES (1, 'b')`)
		if !isUniqueViolation(err) {
			t.Fatalf("isUniqueViolation(%v)=false, want true", err)
		}
	})

	t.Run("OtherConstraint", func(t *testing.T) {
		_, err := tx.Exec(`INSERT INTO t (id, name) VALUES (3, NULL)`)
		if err == nil || isUniqueViolation(err) {
			t.Fatalf("isUniqueViolation(%v)=true, want false", err)
		}
	})

	t.Run("NotADriverError", func(t *testing.T) {
		if isUniqueViolation(errors.New("unique")) || isUniqueViolation(nil) {
			t.Fatal("want false")
		}
	})
}
