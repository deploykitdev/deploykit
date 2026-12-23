# The storage adapter

Storage is one adapter package named after its engine: `sqlite` for SQLite. It implements the root service interfaces and **fully encapsulates** `database/sql` and the driver. No other package imports either one, and nothing outside `sqlite` sees a row, a `*sql.Tx` or a driver error. SQL is written by hand with `database/sql`: no ORM and no query builder.

Files mirror the root: `sqlite/sqlite.go` holds `DB`, `Tx` and the shared helpers, then there is one file per noun (`sqlite/server.go`, `sqlite/site.go`), each with its `_test.go`, plus `sqlite/migration/*.sql`.

## `DB`: lifecycle and shared state

```go
package sqlite

// migrationFS holds the schema migrations. The all: prefix keeps the
// directory embeddable while it holds only .gitkeep; migrate reads only
// the .sql files.
//
//go:embed all:migration
var migrationFS embed.FS

// DB represents the database: one connection for writes, a pool for reads.
type DB struct {
	write *sql.DB
	read  *sql.DB
	path  string

	// Now returns the current time. Defaults to time.Now; tests replace it.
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

// NewDB returns a new DB for the database file at path.
func NewDB(path string) *DB {
	return &DB{
		path:         path,
		Now:          time.Now,
		WriteTimeout: 30 * time.Second,
		SlowWrite:    time.Second,
		Logger:       slog.New(slog.DiscardHandler),
	}
}

// Open opens the database, enables WAL, and runs migrations. A DB is
// opened once: Open on a DB that was opened before returns an error.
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

	write, err := sql.Open(driverName, dsn+writePragmas)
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
	if err := db.migrate(migrationFS); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	// Refreshes the query planner's statistics where they are missing or
	// stale, within a time limit. Close runs it again.
	if _, err := db.write.Exec(`PRAGMA optimize = 0x10002`); err != nil {
		return fmt.Errorf("optimize: %w", err)
	}

	read, err := sql.Open(driverName, dsn+readPragmas)
	if err != nil {
		return err
	}
	readers := max(4, runtime.NumCPU()) // a starting value: fewer readers leave the writer more CPU
	read.SetMaxOpenConns(readers)
	read.SetMaxIdleConns(readers) // keep connections; reopening reruns the pragmas
	db.read = read
	return nil
}

// Close closes the database.
func (db *DB) Close() error {
	var errs []error
	if db.read != nil {
		// Only a fully opened DB is optimized. The timeout keeps a
		// transaction still holding the writer from blocking shutdown.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if _, err := db.write.ExecContext(ctx, `PRAGMA optimize`); err != nil {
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
```

- **Migrations** are embedded `.sql` files named `NNNN_<what>.sql` (`0001_create_servers.sql`). `Open` runs them in name order, one transaction per file, recording each file's name (without the directory) in a `migrations` table, so there is no separate migrate step. A migration never changes once released. Fix one with a new file. `migrate` takes an `fs.FS`, so a test inside the package can run it on an `fstest.MapFS`. Tables follow [Schema and time](#schema-and-time).
- **A migration may rebuild a table**, which is how SQLite makes most schema changes `ALTER TABLE` can't: create `x_new`, copy the rows, drop `x`, rename `x_new` to `x`, then recreate `x`'s indexes and triggers. `migrate` turns foreign keys off around the migrations (the pragma does nothing inside a transaction), so dropping a referenced table neither fails nor cascades. Before each file commits, `PRAGMA foreign_key_check` must find no violation, or the file rolls back. A migration never contains `BEGIN`, `COMMIT` or `PRAGMA foreign_keys`: `migrate` owns the transaction, and a `COMMIT` inside the file would leave it half-applied and unrecorded.
- **`Open` refuses a database a newer binary migrated.** If the `migrations` table lists a file this binary doesn't embed, someone rolled back to an older release, which would run against a schema it doesn't know. `Open` fails, naming the migration, instead.
- **The database files are private.** `open` creates the file with mode `0600` before SQLite opens it, and SQLite gives the `-wal` and `-shm` files the same mode. The database will hold secrets such as session token hashes.
- **`Open` and `Close` run `PRAGMA optimize`**, which refreshes the query planner's statistics where they are missing or stale, as SQLite recommends for long-lived connections. `Close` gives it 5 seconds, so a transaction still holding the writer can't block shutdown.
- **`Open` escapes the path and retries the switch to WAL.** The driver reads the DSN as a URI, so an unescaped `?`, `#` or `%` in the data directory would open a different file. `PRAGMA journal_mode = wal` doesn't wait on `busy_timeout`, so two processes opening a new file at once (`serve` and a CLI command) would fail with `database is locked` without the retry in `enableWAL`.
- **If the DB grows background work**, it gets an internal context that `Close` cancels, and `Close` waits for the goroutine before closing the connections.
- **Other domain dependencies come in as root interfaces.** For example, a service that publishes events takes a `deploykit.EventService` as a constructor argument or an optional field with a no-op default. The storage adapter never imports another adapter.

## Concurrency: one writer, many readers

SQLite allows one writer at a time. Helpers read before they write (an update loads its row first), and that shape decides the settings:

```go
const (
	// Every connection. busy_timeout covers waits on other processes (a CLI
	// command, Litestream). synchronous=NORMAL is safe in WAL mode: a power
	// cut can lose the last commits but never corrupts the file.
	connectionPragmas = "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(normal)"

	// The writer takes the write lock at BEGIN, so a transaction that reads
	// and then writes never has to upgrade a read lock.
	writePragmas = connectionPragmas + "&_txlock=immediate"

	// Readers can't write by accident.
	readPragmas = connectionPragmas + "&_pragma=query_only(1)"
)
```

- **Per-connection settings go in the DSN**, so every pooled connection gets them. A `PRAGMA` run through `Exec` reaches only one connection. `journal_mode = wal` is the exception: it is stored in the file, so `Open` sets it once.
- **Read-only methods begin with `&sql.TxOptions{ReadOnly: true}`** and run on the read pool, concurrently with the writer. Every other method passes `nil` and queues for the writer.
- **Why one writer connection.** A deferred transaction that reads and then writes fails at once with `database is locked` if another connection wrote in between, and `busy_timeout` doesn't apply. `_txlock=immediate` alone fixes that, but writers then retry in SQLite's busy handler, where a few lucky writers win and the rest give up after `busy_timeout`. Measured with 500 concurrent writers for 15 seconds: plain deferred transactions failed most writes, immediate on a shared pool still failed 881, and one writer connection failed none. Five apps built on this skill showed the same: zero lock errors after the change, against 23–247 in 10 seconds before. Throughput depends on the workload (it rose in some apps and fell in others, where readers now compete with the writer for CPU). The trade: a waiting writer is bounded only by its context (`database/sql` hands the freed connection to a random waiter), so median write latency rises under load (6 ms to 25–80 ms in the test apps at 100 writers) while the worst case drops from a failure at 5 s to under about a second.
- **Never begin a write transaction while one is open in the same call chain.** With one writer connection, the second `BeginTx` waits for the first to finish, which never happens: the call waits until its context ends, which `WriteTimeout` bounds to 30 s for a context without a deadline, and then fails. Helpers take the `tx` they're given, and a service method never calls another service method.
- **Keep read transactions short.** The WAL file resets only when a checkpoint finds no reader still using it. Readers that overlap without pause starve checkpoints and the WAL grows: 450 MB in 10 seconds in a benchmark with 100 readers in a tight loop, against 4 MB with writers only. Real traffic has gaps. Litestream's forced truncating checkpoint (at `truncate-page-n`, about 500 MB by default) is no cure: in a 45-second test it fired five times without a lock error, and the WAL still reached 700 MB. Watch the `-wal` file's size in production.
- **Other processes still contend through `busy_timeout`.** A CLI command writing to the same file, or Litestream, waits in SQLite's busy handler, not in the Go queue. Keep their transactions short: with a second process writing non-stop, the server's worst write waited 3.6 s of the 5 s allowed.
- **Litestream compatibility.** Leave `wal_autocheckpoint` at its default; Litestream advises turning it off only at tens of thousands of writes per second. The application never runs `wal_checkpoint(TRUNCATE)` or `RESTART`; Litestream controls checkpoints. Use `VACUUM INTO` a new file, never an in-place `VACUUM`. Don't switch the journal mode away from WAL. Delete a database only together with its `-wal` and `-shm` files.
- **The WAL file keeps its peak size, so leave `journal_size_limit` unset.** After a burst, the next writes reset the WAL, but SQLite keeps the file at its peak size and reuses it: disk space only, no slowdown. `journal_size_limit(67108864)` would shrink it to 64 MB at each reset (measured: 388 MB → 64 MB), but the app can't tell whether Litestream is running, and under Litestream the limit didn't shrink the file and Litestream logged `checkpoint: … database is locked` sync errors in 3 of 4 heavy runs with it, against 0 of 4 without. Under Litestream, its own `truncate-page-n` setting governs the file's size.

## `Tx`: one timestamp, one deadline

```go
// Tx wraps sql.Tx to give helpers a fixed "now" for the whole transaction,
// in UTC and cut to the milliseconds timeFormat stores, so a time read back
// equals the one written.
type Tx struct {
	*sql.Tx
	db  *DB
	now time.Time

	readOnly bool
	cancel   context.CancelFunc // ends WriteTimeout's context
	start    time.Time
	caller   string // the file:line that called BeginTx
	done     bool
}

// Commit commits the transaction.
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

// finish releases the transaction's context and logs a slow write, once.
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
		now:      db.Now().UTC().Truncate(time.Millisecond),
		readOnly: readOnly,
		cancel:   cancel,
		start:    time.Now(),
		caller:   caller,
	}, nil
}
```

Every write in a transaction shares `tx.now`. It is cut to milliseconds, the precision `NullTime` stores, so a time read back equals the one written. Tests replace `db.Now`, which makes timestamps deterministic.

- **A write transaction whose context has no deadline gets `WriteTimeout`** (30 s), counted from waiting for the writer to `Commit`. An HTTP request's context has none, so without it a second write transaction begun in the same call chain would hang forever (see [Concurrency](#concurrency-one-writer-many-readers)); with it, it fails with `context.DeadlineExceeded`. A caller with its own deadline, such as a worker, keeps it.
- **A write transaction that holds the writer longer than `SlowWrite`** (1 s) is logged to `Logger` with the file and line that called `BeginTx`, so the one transaction slowing every other write is easy to find. `cmd` sets `db.Logger`.
- **`Tx` overrides `Commit` and `Rollback`** to release the deadline and log. `defer tx.Rollback()` after a `Commit` is still safe: it returns `sql.ErrTxDone` and logs nothing.

## Schema and time

- **Every table is `STRICT`.** SQLite otherwise stores a value of the wrong type in any column without complaint: a string in an `INTEGER` column, a time in whatever shape the code happened to write. A `STRICT` table rejects it at the insert. Column types are then limited to `INTEGER`, `REAL`, `TEXT`, `BLOB` and `ANY`.
- **Time columns are named `*_at`** (`created_at`, `last_seen_at`), and every `*_at` column is a time. `TestSchema` finds them by that suffix.
- **Time columns are `TEXT` with a format check**, `NOT NULL` unless the zero time means "not yet" (`deleted_at`, `finished_at`):
  ```sql
  created_at TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
  ```
  `STRICT` checks only that the value is text, so without the check a `time.Time` passed without `NullTime` is stored in Go's `String()` form, and every later read of that row fails. The check passes only the exact stored form (and `NULL`, which `NOT NULL` handles). Never declare `DATETIME` or `TIMESTAMP`: `STRICT` refuses them, and on a non-strict table they make the driver return a `time.Time` where other columns return a string.
- **Every foreign key's columns start an index**, or are the table's `INTEGER PRIMARY KEY`. SQLite doesn't index them by itself, so without one each delete or key change in the parent table scans the whole child table to check or cascade. `CREATE INDEX sites_server_id ON sites (server_id)` beside the table that declares the key.
- **`TestSchema` enforces these rules** on the schema the migrations build (`sqlite/schema_test.go`): every table `STRICT`, every `*_at` column `TEXT` with the format check, every foreign key indexed. A migration that breaks one fails it, naming the table and column. Add a rule there when you add one here.
- **Every time goes in and out through `NullTime`**: `(*NullTime)(&server.CreatedAt)` as an argument and as a `Scan` destination. Never pass a `time.Time` or a formatted string directly, and never scan into one. That includes times that come from outside (an agent's report, an API request): `NullTime` converts them to UTC and milliseconds like any other.
- **The stored form is UTC with exactly three fractional digits**: `2026-12-14T18:34:05.123Z`. The fixed width makes text order equal time order, so `ORDER BY created_at` and `WHERE created_at > ?` compare correctly. Go's `RFC3339Nano` trims trailing zeros, which breaks that: `…05Z` sorts after `…05.5Z`. `Value` refuses years outside 0000–9999, which don't fit the width; `Validate` should reject such a time from outside before it gets here.
- **Compare against a time computed in SQL only in the same form.** SQLite's date functions read the stored form, but `datetime()` writes a space where it has a `T`, and `'T' > ' '`, so `created_at > datetime('now', '-1 hour')` is true for every row of the day. Use `strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-1 hour')`, or better, compute the time in Go from `tx.now` and pass it through `NullTime`.
- **The zero time is stored as `NULL`**, and `NULL` reads back as the zero time. A domain field that may be unset stays a plain `time.Time`; check it with `IsZero`. `Scan` returns UTC cut to milliseconds whatever the stored text says, so a time read can be written back unchanged.

## Services: one transaction per call

A service is a thin struct whose methods do two jobs: implement the root interface, and mark the transaction boundary. The work happens in unexported helpers.

```go
// Ensure service implements interface.
var _ deploykit.ServerService = (*ServerService)(nil)

// ServerService represents a service for managing servers.
type ServerService struct {
	db *DB
}

// NewServerService returns a new instance of ServerService.
func NewServerService(db *DB) *ServerService {
	return &ServerService{db: db}
}

// CreateServer creates a new server.
func (s *ServerService) CreateServer(ctx context.Context, server *deploykit.Server) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createServer(ctx, tx, server); err != nil {
		return err
	}
	return tx.Commit()
}

// FindServerByID retrieves a server by ID along with its sites.
func (s *ServerService) FindServerByID(ctx context.Context, id int) (*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	server, err := findServerByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := attachServerAssociations(ctx, tx, server); err != nil {
		return nil, err
	}
	return server, nil
}
```

## Helpers: where the SQL lives

Helpers are package functions that take `(ctx, tx, ...)`. Any service can call any helper, so `createSite` can call `findServerByID` from `server.go`. Validation, timestamps and, once it is designed, authorization happen inside them.

```go
func createServer(ctx context.Context, tx *Tx, server *deploykit.Server) error {
	server.CreatedAt = tx.now
	server.UpdatedAt = server.CreatedAt

	if err := server.Validate(); err != nil {
		return err
	}

	result, err := tx.ExecContext(ctx, `
		INSERT INTO servers (name, created_at, updated_at)
		VALUES (?, ?, ?)
	`, server.Name, (*NullTime)(&server.CreatedAt), (*NullTime)(&server.UpdatedAt))
	if isUniqueViolation(err) {
		return deploykit.Errorf(deploykit.ECONFLICT, "A server with that name already exists.")
	}
	if err != nil {
		return fmt.Errorf("insert server: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	server.ID = int(id)
	return nil
}

func findServers(ctx context.Context, tx *Tx, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
	where, args := []string{"1 = 1"}, []any{}
	if v := filter.ID; v != nil {
		where, args = append(where, "id = ?"), append(args, *v)
	}
	if v := filter.Name; v != nil {
		where, args = append(where, "name = ?"), append(args, *v)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, created_at, updated_at, COUNT(*) OVER()
		FROM servers
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var servers []*deploykit.Server
	var n int
	for rows.Next() {
		var server deploykit.Server
		if err := rows.Scan(
			&server.ID,
			&server.Name,
			(*NullTime)(&server.CreatedAt),
			(*NullTime)(&server.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		servers = append(servers, &server)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return servers, n, nil
}

func findServerByID(ctx context.Context, tx *Tx, id int) (*deploykit.Server, error) {
	servers, _, err := findServers(ctx, tx, deploykit.ServerFilter{ID: &id})
	if err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return nil, &deploykit.Error{Code: deploykit.ENOTFOUND, Message: "Server not found."}
	}
	return servers[0], nil
}
```

- **One query path per entity.** `findXByID` wraps `findXs` and turns an empty result into `ENOTFOUND`. Write a specialised query only for a path measured as hot.
- **The total count comes from the same query** (`COUNT(*) OVER()`), not a second `SELECT COUNT`. Its one blind spot: a page past the end has no rows to carry the count, so it reports 0. That's acceptable for UI pagination. Run a separate count only where an exact total past the end matters.
- **WHERE clauses are built as `[]string{"1 = 1"}` plus `args`, joined with `" AND "`.** Values always go through `?` placeholders. A sort key is mapped from the fixed set the filter allows: user input is never spliced into SQL.
- **Update helpers return the object even when they fail.** Load the row, apply the non-nil fields of the update, then validate. On an error, return the modified object alongside it.
- **Domain ↔ row conversion stays here**, including small scan types such as `NullTime` (see [Schema and time](#schema-and-time)).
- **The schema enforces uniqueness, and the helper names the conflict.** `isUniqueViolation(err)` recognises the driver's constraint error, and the helper that ran the write returns `ECONFLICT` with a message about its own noun ("A server with that name already exists."). Any other driver error is wrapped and becomes internal.

## Authorization

Who may see and change what (users, teams, memberships) is not designed yet, so the examples above check nothing: ask before introducing it. When it arrives, it follows this rule. Authorization is checked at the lowest level possible: inside the helper, and ideally in the query itself. Every `find<Noun>s` helper applies the same visibility clause, so a row the user can't see is simply not found, which gives `ENOTFOUND`. A check embedded in SQL is hard to forget, and the query fetches less data.

Shape only. The membership model here is illustrative:

```go
// Only return sites on servers the current user is a member of.
userID := deploykit.UserIDFromContext(ctx)
where = append(where, `server_id IN (SELECT server_id FROM server_members WHERE user_id = ?)`)
args = append(args, userID)
```

Rules that need only domain values (`deploykit.CanEditServer(ctx, server)`) live in the root, and helpers call them. The interface's doc comment states the rule, and the tests prove it.

## Tests

Storage tests run against real SQLite, in a file under `tb.TempDir()`. One test runs updates and creates from many goroutines at once, alongside finds, and fails on any error: that is the test that catches a transaction taking the wrong lock. `MustOpenDB` is defined in the `sqlite` package's own tests (`sqlite/sqlite_test.go`), and moves to `internal/sqlitetest` once a second package needs it. That is fast enough to run on every change. Don't use `:memory:`: it gives every connection its own empty database, so the writer and the readers would never see each other. Mocking the database would test nothing. See [testing.md](testing.md#storage).

These are package helpers in `sqlite.go`:
- `NullTime` and `timeFormat` (see [Schema and time](#schema-and-time));
- `formatLimitOffset(limit, offset)`, which returns `LIMIT n`, `LIMIT n OFFSET m`, `LIMIT -1 OFFSET m` for an offset alone (SQLite has no `OFFSET` without `LIMIT`), or an empty string when both are 0;
- `isUniqueViolation`, which matches the driver's `*sqlite.Error` with code `SQLITE_CONSTRAINT_UNIQUE` or `SQLITE_CONSTRAINT_PRIMARYKEY`. It needs the driver's types, so the driver is imported by name, aliased because it is also called `sqlite`: `sqlitedriver "modernc.org/sqlite"` and `sqlite3 "modernc.org/sqlite/lib"`;
- `driverName`;
- `connectionPragmas`, `writePragmas` and `readPragmas` (see [Concurrency](#concurrency-one-writer-many-readers));
- `isBusy`, which matches `SQLITE_BUSY`, for `enableWAL`'s retry;
- `enableWAL` and `migrate` (see [`DB`](#db-lifecycle-and-shared-state)). `migrate` creates `migrations(name TEXT PRIMARY KEY NOT NULL) STRICT` if needed and runs each unrecorded file in its own transaction, on one connection taken from the writer with `Conn`. The pragmas are written in the driver's DSN syntax, shown here for `modernc.org/sqlite`; `mattn/go-sqlite3` spells them differently (`_busy_timeout`, `_txlock`), so translate them if that driver is chosen. Choosing the driver, cgo (`mattn/go-sqlite3`) or pure Go (`modernc.org/sqlite`), is the user's call. Its import lives in `sqlite.go` and nowhere else.
