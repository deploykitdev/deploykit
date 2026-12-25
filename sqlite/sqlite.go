package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/deploykitdev/deploykit"
	sqlitedriver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migration/*.sql
var migrationFS embed.FS

const (
	// busy_timeout covers waits on other processes (a CLI command,
	// Litestream). synchronous=NORMAL is safe in WAL mode: a power
	// cut can lose the last commits but never corrupts the file.
	connectionPragmas = "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(normal)"
	resetBusyTimeout  = `PRAGMA busy_timeout = 5000`

	// The writer takes the write lock at BEGIN, so a transaction that reads
	// and then writes never has to upgrade a read lock.
	writePragmas = connectionPragmas + "&_txlock=immediate"

	readPragmas = connectionPragmas + "&_pragma=query_only(1)"
)

const openBusyTimeout = time.Minute

type DB struct {
	write *sql.DB
	read  *sql.DB
	path  string
	ids   deploykit.IDGenerator

	migrations fs.FS

	// Defaults to time.Now; tests replace it.
	Now func() time.Time

	// WriteTimeout bounds a write transaction whose context has no
	// deadline, from waiting for the writer to Commit. Without it, beginning
	// a write transaction while one is open in the same call chain would
	// wait forever. Defaults to 30 seconds.
	WriteTimeout time.Duration

	// SlowWrite is how long a write transaction may hold the writer before
	// it is logged as slow, with the code that began it. Zero turns it off.
	// Defaults to 1 second.
	SlowWrite time.Duration

	// Logger receives slow write transactions. Defaults to discarding them.
	Logger *slog.Logger
}

func NewDB(path string) *DB {
	return &DB{
		path:         path,
		migrations:   migrationFS,
		Now:          time.Now,
		WriteTimeout: 30 * time.Second,
		SlowWrite:    time.Second,
		Logger:       slog.New(slog.DiscardHandler),
	}
}

// A DB is opened once: Open on a DB that was opened before returns an
// error.
func (db *DB) Open() error {
	if db.path == "" {
		return errors.New("path required")
	}
	if db.write != nil {
		return errors.New("already opened")
	}
	if err := db.open(); err != nil {
		db.Close()
		return err
	}
	return nil
}

func (db *DB) open() error {
	// SQLite creates the -wal and -shm files with the database file's
	// permissions, so creating it first keeps all three private.
	f, err := os.OpenFile(db.path, os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	f.Close()

	// The driver hands SQLite a URI, so the path is escaped: an unescaped
	// "?" or "#" would end it, and "%" would start an escape.
	dsn := "file:" + (&url.URL{Path: db.path}).EscapedPath()

	write, err := openCaching(dsn + writePragmas)
	if err != nil {
		return err
	}
	// One writer connection: writers wait in database/sql, for as long as
	// their context allows, instead of in SQLite's busy handler, which gives
	// up after busy_timeout.
	write.SetMaxOpenConns(1)
	db.write = write

	if err := enableWAL(db.write); err != nil {
		return fmt.Errorf("enable wal: %w", err)
	}
	if _, err := db.write.Exec(fmt.Sprintf(`PRAGMA busy_timeout = %d`, openBusyTimeout.Milliseconds())); err != nil {
		return err
	}
	if err := db.migrate(db.migrations); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	// 0x10002 checks every table, not only those this connection used, as
	// SQLite's docs advise when a long-lived connection opens.
	if _, err := db.write.Exec(`PRAGMA optimize = 0x10002`); err != nil {
		return fmt.Errorf("optimize: %w", err)
	}
	if _, err := db.write.Exec(resetBusyTimeout); err != nil {
		return err
	}

	read, err := openCaching(dsn + readPragmas)
	if err != nil {
		return err
	}
	readers := max(4, runtime.NumCPU()) // a starting value: fewer readers leave the writer more CPU
	read.SetMaxOpenConns(readers)
	read.SetMaxIdleConns(readers) // keep connections; reopening reruns the pragmas
	db.read = read
	return nil
}

func (db *DB) Close() error {
	var errs []error
	if db.read != nil {
		// Only a fully opened DB is optimized. The timeout keeps a
		// transaction still holding the writer from blocking shutdown.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := db.optimize(ctx); err != nil {
			errs = append(errs, fmt.Errorf("optimize: %w", err))
		}
		cancel()
		errs = append(errs, db.read.Close())
	}
	if db.write != nil {
		errs = append(errs, db.write.Close())
	}
	return errors.Join(errs...)
}

func (db *DB) optimize(ctx context.Context) error {
	_, err := db.write.ExecContext(ctx, `PRAGMA optimize`)
	inTransaction := db.write.Stats().InUse > 0
	if ranOutOfTime := ctx.Err() != nil || isBusy(err); ranOutOfTime && !inTransaction {
		return nil
	}
	return err
}

// BeginTx starts a transaction: on the read pool when opts.ReadOnly is set,
// otherwise on the writer. A write transaction whose ctx has no deadline
// gets WriteTimeout.
func (db *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	readOnly := opts != nil && opts.ReadOnly
	pool := db.write
	if readOnly {
		pool = db.read
	}

	cancel := context.CancelFunc(func() {})
	if _, ok := ctx.Deadline(); !ok && !readOnly && db.WriteTimeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, db.WriteTimeout)
	}
	tx, err := pool.BeginTx(ctx, opts)
	if err != nil {
		cancel()
		return nil, err
	}

	var caller string
	if _, file, line, ok := runtime.Caller(1); ok {
		caller = fmt.Sprintf("%s:%d", filepath.Base(file), line)
	}
	return &Tx{
		Tx:       tx,
		db:       db,
		now:      storedTime(db.Now()),
		readOnly: readOnly,
		cancel:   cancel,
		start:    time.Now(),
		caller:   caller,
	}, nil
}

// enableWAL switches the database to WAL. journal_mode is stored in the
// file, so only the first open of a new database changes anything. The
// switch doesn't wait on busy_timeout, so while another process holds the
// new file (a CLI command opening it at the same moment), it retries for
// as long as busy_timeout would have waited.
func enableWAL(db *sql.DB) error {
	deadline := time.Now().Add(openBusyTimeout)
	for {
		var mode string
		err := db.QueryRow(`PRAGMA journal_mode = wal`).Scan(&mode)
		if err == nil && mode != "wal" {
			return fmt.Errorf("journal mode is %q", mode)
		}
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// migrate runs, in name order, each migration/*.sql file in fsys that the
// migrations table doesn't list yet. Each file runs in its own transaction
// on the writer, together with the row that records it. The table records
// the file name without its directory.
//
// Foreign keys are off while migrations run, so a migration can rebuild a
// table that other tables reference, which most schema changes in SQLite
// need. The pragma does nothing inside a transaction, so it is set around
// them, and each file checks foreign_key_check before it commits instead.
func (db *DB) migrate(fsys fs.FS) (err error) {
	ctx := context.Background()
	conn, err := db.write.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS migrations (name TEXT PRIMARY KEY NOT NULL) STRICT`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	names, err := fs.Glob(fsys, "migration/*.sql")
	if err != nil {
		return err
	}
	slices.Sort(names)
	if err := checkNoUnknownMigrations(ctx, conn, names); err != nil {
		return err
	}

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() {
		// The writer must never be left without foreign keys.
		if _, e := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`); e != nil {
			conn.Raw(func(any) error { return driver.ErrBadConn }) // discards the connection
			err = errors.Join(err, fmt.Errorf("enable foreign keys: %w", e))
		}
	}()

	for _, name := range names {
		if err := migrateFile(ctx, conn, fsys, name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func checkNoUnknownMigrations(ctx context.Context, conn *sql.Conn, names []string) error {
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[path.Base(name)] = true
	}

	rows, err := conn.QueryContext(ctx, `SELECT name FROM migrations ORDER BY name`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if !known[name] {
			return fmt.Errorf("the database has migration %s, which this binary doesn't: a newer version of deploykit migrated it", name)
		}
	}
	return rows.Err()
}

func migrateFile(ctx context.Context, conn *sql.Conn, fsys fs.FS, name string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM migrations WHERE name = ?`, path.Base(name)).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return nil
	}

	buf, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(string(buf)); err != nil {
		return err
	}

	var table string
	err = tx.QueryRow(`SELECT "table" FROM pragma_foreign_key_check LIMIT 1`).Scan(&table)
	if err == nil {
		return fmt.Errorf("foreign key violation in table %s", table)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("foreign key check: %w", err)
	}

	if _, err := tx.Exec(`INSERT INTO migrations (name) VALUES (?)`, path.Base(name)); err != nil {
		return err
	}
	return tx.Commit()
}

// Tx wraps sql.Tx to give helpers a fixed "now" for the whole transaction,
// in UTC and cut to the milliseconds timeFormat stores, so a time read back
// equals the one written.
type Tx struct {
	*sql.Tx
	db  *DB
	now time.Time

	readOnly bool
	cancel   context.CancelFunc
	start    time.Time
	caller   string // the file:line that called BeginTx
	done     bool
}

func (tx *Tx) Commit() error {
	err := tx.Tx.Commit()
	tx.finish()
	return err
}

// Rollback aborts the transaction. After Commit it does nothing and
// returns sql.ErrTxDone, so it is safe to defer.
func (tx *Tx) Rollback() error {
	err := tx.Tx.Rollback()
	tx.finish()
	return err
}

func (tx *Tx) finish() {
	if tx.done {
		return
	}
	tx.done = true
	tx.cancel()
	if d := time.Since(tx.start); !tx.readOnly && tx.db.SlowWrite > 0 && d > tx.db.SlowWrite {
		tx.db.Logger.Warn("slow write transaction", "duration", d, "caller", tx.caller)
	}
}

// storedTime is t as it reads back once stored: in UTC, cut to
// milliseconds.
func storedTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Millisecond)
}

// timeFormat is how times are stored: UTC with exactly three fractional
// digits. The fixed width makes text order match time order, so ORDER BY
// and comparisons on a time column are correct, and SQLite's date
// functions read it.
const timeFormat = "2006-01-02T15:04:05.000Z"

// NullTime converts a time.Time to and from a TEXT column in timeFormat,
// storing the zero time as NULL.
type NullTime time.Time

// Scan reads a time from a TEXT column, or NULL as the zero time, in UTC
// and cut to milliseconds like Value. It also accepts a time.Time, which
// the driver returns for a column declared DATETIME or TIMESTAMP.
func (n *NullTime) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*n = NullTime{}
	case time.Time:
		*n = NullTime(storedTime(v))
	case string:
		return n.parse(v)
	case []byte:
		return n.parse(string(v))
	default:
		return fmt.Errorf("scan time: unsupported type %T", value)
	}
	return nil
}

func (n *NullTime) parse(s string) error {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return fmt.Errorf("scan time: %w", err)
	}
	*n = NullTime(storedTime(t))
	return nil
}

// Value writes the time in UTC in timeFormat, or NULL for the zero time.
// Precision past milliseconds is dropped. Years outside 0000–9999 are an
// error: they don't fit the fixed width, so they would neither sort nor
// scan back.
func (n NullTime) Value() (driver.Value, error) {
	if time.Time(n).IsZero() {
		return nil, nil
	}
	t := time.Time(n).UTC()
	if y := t.Year(); y < 0 || y > 9999 {
		return nil, fmt.Errorf("time %v: year outside 0000-9999", t)
	}
	return t.Format(timeFormat), nil
}

// newID makes the ID of a record created in tx. Its timestamp is the
// transaction's now, so it agrees with created_at, unless the DB's
// generator is already past it (4096 IDs in one millisecond, or a clock
// that stepped back). IDs made by one DB sort in the order it made them.
func newID[K deploykit.IDKind](tx *Tx) deploykit.ID[K] {
	return deploykit.NewID[K](&tx.db.ids, tx.now)
}

// NullID converts an ID to and from a TEXT column in its TypeID form,
// storing the zero ID as NULL.
type NullID[K deploykit.IDKind] deploykit.ID[K]

// Unlike a plain conversion, it infers K.
func nullID[K deploykit.IDKind](id *deploykit.ID[K]) *NullID[K] {
	return (*NullID[K])(id)
}

// Scan reads an ID from a TEXT column, or NULL as the zero ID. Another
// kind's ID is an error.
func (n *NullID[K]) Scan(value any) error {
	var s string
	switch v := value.(type) {
	case nil:
		*n = NullID[K]{}
		return nil
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("scan id: unsupported type %T", value)
	}
	id, err := deploykit.ParseID[K](s)
	if err != nil {
		// %v, not %w: a bad stored ID is an internal error, not the
		// caller's EINVALID.
		return fmt.Errorf("scan id %q: %v", s, err)
	}
	*n = NullID[K](id)
	return nil
}

// Value writes the ID's TypeID form, or NULL for the zero ID.
func (n NullID[K]) Value() (driver.Value, error) {
	id := deploykit.ID[K](n)
	if id.IsZero() {
		return nil, nil
	}
	return id.String(), nil
}

// A limit of 0 means no limit; SQLite needs LIMIT -1 to apply an offset alone.
func formatLimitOffset(limit, offset int) string {
	switch {
	case limit > 0 && offset > 0:
		return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset)
	case limit > 0:
		return fmt.Sprintf("LIMIT %d", limit)
	case offset > 0:
		return fmt.Sprintf("LIMIT -1 OFFSET %d", offset)
	}
	return ""
}

func isBusy(err error) bool {
	var e *sqlitedriver.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_BUSY
}

func isUniqueViolation(err error) bool {
	var e *sqlitedriver.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || e.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}

func encodeStrings(v []string) (string, error) {
	if v == nil {
		v = []string{}
	}
	buf, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

func decodeStrings(s string) ([]string, error) {
	var v []string
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, err
	}
	if len(v) == 0 {
		return nil, nil
	}
	return v, nil
}

func nullBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

type nullString string

func (n *nullString) Scan(value any) error {
	var s sql.NullString
	if err := s.Scan(value); err != nil {
		return err
	}
	*n = nullString(s.String)
	return nil
}

func (n nullString) Value() (driver.Value, error) {
	if n == "" {
		return nil, nil
	}
	return string(n), nil
}

func nullInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}
