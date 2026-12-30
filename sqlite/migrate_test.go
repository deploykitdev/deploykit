package sqlite

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestDB_migrate(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := mustOpenEmptyDB(t)
		fsys := fstest.MapFS{
			"migration/0002_b.sql": {Data: []byte(`INSERT INTO a (id) VALUES (1);`)},
			"migration/0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)},
			"migration/notes.txt":  {Data: []byte(`not sql`)},
			"migration/.gitkeep":   {},
			"other/0000_skip.sql":  {Data: []byte(`not sql`)},
		}
		if err := db.migrate(fsys); err != nil {
			t.Fatal(err)
		}
		// A second run finds both recorded and runs nothing: rerunning
		// 0002 would fail on the duplicate primary key.
		if err := db.migrate(fsys); err != nil {
			t.Fatal(err)
		}

		if got, want := queryStrings(t, db, `SELECT name FROM migrations ORDER BY name`), []string{"0001_a.sql", "0002_b.sql"}; !slices.Equal(got, want) {
			t.Fatalf("recorded=%q, want %q", got, want)
		}
	})

	t.Run("ErrRollsBackFailedFile", func(t *testing.T) {
		db := mustOpenEmptyDB(t)
		fsys := fstest.MapFS{
			"migration/0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY); SELECT * FROM missing;`)},
		}
		if err := db.migrate(fsys); err == nil {
			t.Fatal("expected error")
		}

		var n int
		if err := db.write.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('a')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatal("table a exists, want the failed migration rolled back")
		}
		if err := db.write.QueryRow(`SELECT COUNT(*) FROM migrations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatal("failed migration was recorded")
		}
	})
}

func TestDB_migrate_ErrUnknownMigration(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	newer := fstest.MapFS{
		"migration/0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY) STRICT;`)},
		"migration/0002_b.sql": {Data: []byte(`CREATE TABLE b (id INTEGER PRIMARY KEY) STRICT;`)},
	}
	if err := db.migrate(newer); err != nil {
		t.Fatal(err)
	}

	older := fstest.MapFS{"migration/0001_a.sql": newer["migration/0001_a.sql"]}
	err := db.migrate(older)
	if err == nil || !strings.Contains(err.Error(), "0002_b.sql") {
		t.Fatalf("err=%v, want one naming 0002_b.sql", err)
	}
}

// Most schema changes in SQLite rebuild the table: create a new one, copy,
// drop the old, rename. With foreign keys on, dropping a referenced table
// fails, or with ON DELETE CASCADE silently empties the tables that
// reference it.
func TestDB_migrate_RebuildReferencedTable(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := mustOpenEmptyDB(t)
		fsys := fstest.MapFS{
			"migration/0001_create.sql": {Data: []byte(`
				CREATE TABLE parent (id INTEGER PRIMARY KEY) STRICT;
				CREATE TABLE child (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL REFERENCES parent (id) ON DELETE CASCADE) STRICT;
				INSERT INTO parent VALUES (1);
				INSERT INTO child VALUES (1, 1), (2, 1);
			`)},
			"migration/0002_rebuild.sql": {Data: []byte(`
				CREATE TABLE parent_new (id INTEGER PRIMARY KEY, name TEXT NOT NULL DEFAULT '') STRICT;
				INSERT INTO parent_new (id) SELECT id FROM parent;
				DROP TABLE parent;
				ALTER TABLE parent_new RENAME TO parent;
			`)},
		}
		if err := db.migrate(fsys); err != nil {
			t.Fatal(err)
		}

		var n int
		if err := db.write.QueryRow(`SELECT COUNT(*) FROM child`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if got, want := n, 2; got != want {
			t.Fatalf("child rows=%d, want %d", got, want)
		}
		var fk int
		if err := db.write.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if fk != 1 {
			t.Fatal("foreign keys are off after migrate")
		}
	})

	t.Run("ErrForeignKeyViolation", func(t *testing.T) {
		db := mustOpenEmptyDB(t)
		fsys := fstest.MapFS{
			"migration/0001_create.sql": {Data: []byte(`
				CREATE TABLE parent (id INTEGER PRIMARY KEY) STRICT;
				CREATE TABLE child (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL REFERENCES parent (id)) STRICT;
				INSERT INTO child VALUES (1, 42);
			`)},
		}
		if err := db.migrate(fsys); err == nil {
			t.Fatal("expected error")
		}
		var n int
		if err := db.write.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE name = 'child'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatal("the failed migration was committed")
		}
	})
}

func TestDB_migrate_FromV0_1_0(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0020")); err != nil {
		t.Fatal(err)
	}
	const file = "testdata/v0.1.0.sql"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.write.Exec(string(data)); err != nil {
		t.Fatal(err)
	}
	before := map[string][]string{}
	for _, table := range queryStrings(t, db, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name != 'migrations'`) {
		columns := queryStrings(t, db, `SELECT 'quote(' || name || ')' FROM pragma_table_info(?)`, table)
		query := `SELECT concat_ws(', ', ` + strings.Join(columns, ", ") + `) FROM ` + table + ` ORDER BY 1`
		if before[query] = queryStrings(t, db, query); len(before[query]) == 0 {
			t.Fatalf("%s has no row for %s", file, table)
		}
	}
	const indexesAndForeignKeys = `
		SELECT concat_ws(' ', t.name, 'index, unique', i."unique", (SELECT group_concat(name ORDER BY seqno) FROM pragma_index_info(i.name)))
		FROM sqlite_schema t, pragma_index_list(t.name) i WHERE t.type = 'table'
		UNION ALL
		SELECT concat_ws(' ', t.name, 'references', f."table", group_concat(f."from" || '=' || f."to" ORDER BY f.seq), 'on delete', f.on_delete)
		FROM sqlite_schema t, pragma_foreign_key_list(t.name) f WHERE t.type = 'table' GROUP BY t.name, f.id`
	guards := queryStrings(t, db, indexesAndForeignKeys)

	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	for query, want := range before {
		if got := queryStrings(t, db, query); !slices.Equal(got, want) {
			t.Errorf("%s:\n%s\nwant\n%s", query, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	after := queryStrings(t, db, indexesAndForeignKeys)
	for _, guard := range guards {
		if !slices.Contains(after, guard) {
			t.Errorf("lost: %s", guard)
		}
	}

	acme := mustParseID[deploykit.Organization](t, "org_00000000000000000000000001")
	ana := mustParseID[deploykit.Organization](t, "org_00000000000000000000000002")
	conn := mustParseID[deploykit.Connection](t, "conn_00000000000000000000000001")
	at := func(clock string) time.Time {
		v, err := time.Parse(time.DateTime, "2026-12-20 "+clock)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	servers, _, err := NewServerService(db).FindServers(t.Context(), acme, deploykit.ServerFilter{})
	if err != nil || len(servers) != 257 {
		t.Fatalf("servers=%d err=%v, want 257", len(servers), err)
	}
	for i, want := range []*deploykit.Server{
		{
			ID: mustParseID[deploykit.Server](t, "srv_00000000000000000000000010"), OrganizationID: acme, ConnectionID: conn,
			Name: "web-1", Region: "fsn1", Size: "cx22", Status: deploykit.ServerReady, CloudID: "4711",
			IPv4: netip.MustParseAddr("203.0.113.7"), IPv6: netip.MustParseAddr("2001:db8::1"),
			SSHPort: 22, ListenPort: 7443, AgentVersion: "0.1.0", FailedAgentVersion: "0.1.1", ConnectedAt: at("09:05:00"),
			Via: deploykit.CarrierDirect, Carriers: []deploykit.CarrierStatus{{Carrier: deploykit.CarrierDirect, Available: true}},
			AgentKey: "ssh-ed25519 A", AgentPins: []string{"0123456789abcdef"}, SSHHostKey: "ssh-ed25519 H",
			SecurityUpdates: true, NetworkAddress: netip.MustParseAddr("10.93.0.1"),
			CreatedAt: at("09:00:00"), UpdatedAt: at("09:05:00"),
		},
		{
			ID: mustParseID[deploykit.Server](t, "srv_00000000000000000000000020"), OrganizationID: acme, ConnectionID: conn,
			Name: "web-2", Region: "fsn1", Size: "cx22", Status: deploykit.ServerFailed,
			Problem: &deploykit.Error{Code: deploykit.EINVALID, Text: "Refused."}, Attempts: 2, NextAttemptAt: at("09:00:40"),
			SecurityUpdates: true, NetworkAddress: netip.MustParseAddr("10.93.0.2"),
			CreatedAt: at("09:00:00"), UpdatedAt: at("09:01:00"),
		},
		{
			ID: mustParseID[deploykit.Server](t, "srv_00000000000000000000000030"), OrganizationID: acme,
			Name: "web-3", Status: deploykit.ServerRunning, JoinNonce: []byte("n"), JoinExpiresAt: at("10:00:00"),
			SecurityUpdates: true, NetworkAddress: netip.MustParseAddr("10.93.0.3"),
			CreatedAt: at("09:00:00"), UpdatedAt: at("09:00:00"),
		},
	} {
		if !reflect.DeepEqual(servers[i], want) {
			t.Errorf("server %+v, want %+v", servers[i], want)
		}
	}
	for i, want := range map[int]string{254: "10.93.0.255", 255: "10.93.1.0", 256: "10.93.1.1"} {
		if got := servers[i].NetworkAddress; got != netip.MustParseAddr(want) {
			t.Errorf("%s is at %s, want %s", servers[i].Name, got, want)
		}
	}
	servers, _, err = NewServerService(db).FindServers(t.Context(), ana, deploykit.ServerFilter{})
	if err != nil || len(servers) != 2 {
		t.Fatalf("servers=%d err=%v, want 2", len(servers), err)
	}
	for i, want := range []string{"10.93.0.1", "10.93.0.2"} {
		if got := servers[i].NetworkAddress; got != netip.MustParseAddr(want) {
			t.Errorf("another organization's %s is at %s, want %s", servers[i].Name, got, want)
		}
	}
}

func TestMigrations_ReleasedNeverChange(t *testing.T) {
	t.Parallel()

	const file = "testdata/released_migrations.sha256"
	released, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	sums := map[string]string{}
	for _, name := range mustMigrations(t) {
		data, err := fs.ReadFile(migrationFS, name)
		if err != nil {
			t.Fatal(err)
		}
		sums[name] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	for line := range strings.Lines(string(released)) {
		sum, name, _ := strings.Cut(strings.TrimSpace(line), "  ")
		if sums[name] != sum {
			t.Errorf("%s has been released and can't change any more. Write a new migration.", name)
		}
		delete(sums, name)
	}
	if !*addReleased || t.Failed() {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(sums)) {
		released = fmt.Appendf(released, "%s  %s\n", sums[name], name)
	}
	if err := os.WriteFile(file, released, 0o644); err != nil {
		t.Fatal(err)
	}
}

var addReleased = flag.Bool("update", false, "add the migrations of the coming release to testdata/released_migrations.sha256")

func mustMigrations(tb testing.TB) []string {
	tb.Helper()
	paths, err := fs.Glob(migrationFS, "migration/*.sql")
	if err != nil {
		tb.Fatal(err)
	}
	return paths
}

func migrationsBefore(tb testing.TB, name string) fstest.MapFS {
	tb.Helper()
	fsys := fstest.MapFS{}
	for _, n := range mustMigrations(tb) {
		if path.Base(n) >= name {
			continue
		}
		data, err := fs.ReadFile(migrationFS, n)
		if err != nil {
			tb.Fatal(err)
		}
		fsys[n] = &fstest.MapFile{Data: data}
	}
	return fsys
}

func mustOpenEmptyDB(tb testing.TB) *DB {
	tb.Helper()
	db := NewDB(filepath.Join(tb.TempDir(), "db"))
	db.migrations = fstest.MapFS{}
	return mustOpen(tb, db)
}

func mustOpen(tb testing.TB, db *DB) *DB {
	tb.Helper()
	db.WriteTimeout = 10 * time.Minute
	if err := db.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { db.Close() })
	return db
}

func mustParseID[K deploykit.IDKind](tb testing.TB, s string) deploykit.ID[K] {
	tb.Helper()
	id, err := deploykit.ParseID[K](s)
	if err != nil {
		tb.Fatal(err)
	}
	return id
}

func queryStrings(tb testing.TB, db *DB, query string, args ...any) []string {
	tb.Helper()
	rows, err := db.write.Query(query, args...)
	if err != nil {
		tb.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			tb.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	return out
}
