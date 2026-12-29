package sqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestSchema(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	for _, v := range schemaViolations(t, tx) {
		t.Error(v)
	}
}

func TestRows_PointOnlyIntoTheirOrganization(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	org, conn := mustOrganizationWithConnection(t, f.db, "bo@example.com")
	server := mustServer(t, f.db, org.ID, conn.ID, "web-1")

	for _, tt := range []struct{ query, parent, id string }{
		{`UPDATE servers SET connection_id = ? WHERE id = ?`, conn.ID.String(), f.server.ID.String()},
		{`UPDATE jobs SET server_id = ? WHERE id = ?`, server.ID.String(), mustJob(t, f.db, f.org.ID, f.server.ID).ID.String()},
		{`UPDATE apps SET server_id = ? WHERE id = ?`, server.ID.String(), f.mustApp(t, "A").ID.String()},
	} {
		if err := execTx(f.db, tt.query, tt.parent, tt.id); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			t.Errorf("%s: err=%v, want a FOREIGN KEY constraint", tt.query, err)
		}
	}
}

func TestSchemaViolations(t *testing.T) {
	t.Parallel()

	const server = `(id GLOB 'srv_*' AND length(id) = 30)`
	db := sqlitetest.MustOpenDB(t)
	tx := MustBeginTx(t, db, `
		CREATE TABLE ok_servers (
			id         TEXT PRIMARY KEY CHECK `+server+`,
			created_at TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
			deleted_at TEXT CHECK (deleted_at IS strftime('%Y-%m-%dT%H:%M:%fZ', deleted_at))
		) STRICT;
		CREATE TABLE ok_sites (
			id          TEXT PRIMARY KEY CHECK (id GLOB 'site_*' AND length(id) = 31),
			server_id   TEXT NOT NULL REFERENCES ok_servers (id) CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30),
			provider_id INTEGER NOT NULL
		) STRICT;
		CREATE INDEX ok_sites_server_id ON ok_sites (server_id);
		CREATE TABLE ok_site_domains (
			site_id TEXT NOT NULL REFERENCES ok_sites CHECK (site_id GLOB 'site_*' AND length(site_id) = 31),
			name    TEXT NOT NULL,
			PRIMARY KEY (site_id, name)
		) STRICT;

		CREATE TABLE not_strict (name TEXT);
		CREATE TABLE time_not_text (created_at INTEGER NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at))) STRICT;
		CREATE TABLE time_without_check (created_at TEXT NOT NULL) STRICT;
		CREATE TABLE time_check_on_another (updated_at TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)), created_at TEXT CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at))) STRICT;
		CREATE TABLE id_not_text (id INTEGER PRIMARY KEY) STRICT;
		CREATE TABLE id_not_primary (id TEXT NOT NULL CHECK `+server+`, name TEXT PRIMARY KEY) STRICT;
		CREATE TABLE id_without_check (id TEXT PRIMARY KEY) STRICT;
		CREATE TABLE id_wrong_length (id TEXT PRIMARY KEY CHECK (id GLOB 'srv_*' AND length(id) = 31)) STRICT;
		CREATE TABLE fk_without_check (server_id TEXT NOT NULL REFERENCES ok_servers (id)) STRICT;
		CREATE INDEX fk_without_check_server_id ON fk_without_check (server_id);
		CREATE TABLE fk_other_prefix (server_id TEXT NOT NULL REFERENCES ok_servers CHECK (server_id GLOB 'site_*' AND length(server_id) = 31)) STRICT;
		CREATE INDEX fk_other_prefix_server_id ON fk_other_prefix (server_id);
		CREATE TABLE fk_not_indexed (server_id TEXT NOT NULL REFERENCES ok_servers (id) CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30)) STRICT;
		CREATE TABLE fk_not_first (name TEXT NOT NULL, server_id TEXT NOT NULL REFERENCES ok_servers (id) CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30)) STRICT;
		CREATE INDEX fk_not_first_name_server_id ON fk_not_first (name, server_id);
		CREATE TABLE fk_in_expression (server_id TEXT NOT NULL REFERENCES ok_servers (id) CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30)) STRICT;
		CREATE INDEX fk_in_expression_server_id ON fk_in_expression (lower(server_id));
	`)
	want := []string{
		"table not_strict: not STRICT",
		"time_not_text.created_at: time column is INTEGER, want TEXT",
		"time_without_check.created_at: time column has no format CHECK",
		"time_check_on_another.updated_at: time column has no format CHECK",
		"id_not_text.id: ID column is INTEGER, want TEXT",
		"id_not_primary.id: ID column is not the PRIMARY KEY",
		"id_without_check.id: ID column has no CHECK (id GLOB '<prefix>_*' AND length(id) = <n>)",
		"id_wrong_length.id: ID CHECK has length 31, want 30 for prefix srv",
		"fk_without_check.server_id: ID column has no CHECK (server_id GLOB '<prefix>_*' AND length(server_id) = <n>)",
		"fk_other_prefix.server_id: ID prefix is site, but it references ok_servers.id with prefix srv",
		"fk_not_indexed (server_id): foreign key has no index starting with its columns",
		"fk_not_first (server_id): foreign key has no index starting with its columns",
		"fk_in_expression (server_id): foreign key has no index starting with its columns",
	}
	got := schemaViolations(t, tx)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("violations=\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// schemaViolations returns, one line each, every place the schema breaks
// a rule of storage.md's "Schema and time" or CLAUDE.md's "IDs":
//   - every table is STRICT;
//   - a column named *_at is a time: TEXT, with the format CHECK;
//   - a column named id is the table's PRIMARY KEY: TEXT, with the ID
//     CHECK, whose length fits its prefix;
//   - a foreign key column referencing an id is an ID too, with the same
//     prefix as the id it references;
//   - every foreign key's columns start an index (or are the table's
//     INTEGER PRIMARY KEY), so a delete in the parent table doesn't scan
//     the child table.
//
// Other *_id columns, such as a cloud provider's ID for a server, are not
// TypeIDs, so the ID rules don't touch them.
func schemaViolations(tb testing.TB, tx *sqlite.Tx) []string {
	tb.Helper()
	var violations []string
	createSQL := func(table string) string {
		var sql string
		mustQueryRow(tb, tx, `SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = ?`, []any{table}, &sql)
		return sql
	}
	checkID := func(table, col string) string {
		prefix, length, ok := idCheck(createSQL(table), col)
		switch {
		case !ok:
			violations = append(violations, fmt.Sprintf("%s.%s: ID column has no CHECK (%s GLOB '<prefix>_*' AND length(%s) = <n>)", table, col, col, col))
		case length != len(prefix)+27:
			violations = append(violations, fmt.Sprintf("%s.%s: ID CHECK has length %d, want %d for prefix %s", table, col, length, len(prefix)+27, prefix))
		}
		return prefix
	}

	for _, table := range tableNames(tb, tx) {
		var strict bool
		mustQueryRow(tb, tx, `SELECT strict FROM pragma_table_list WHERE schema = 'main' AND name = ?`, []any{table}, &strict)
		if !strict {
			violations = append(violations, fmt.Sprintf("table %s: not STRICT", table))
		}

		cols := columns(tb, tx, table)
		for _, col := range cols {
			if col.name != "id" {
				continue
			}
			if col.typ != "TEXT" {
				violations = append(violations, fmt.Sprintf("%s.id: ID column is %s, want TEXT", table, col.typ))
				continue
			}
			if pk := primaryKey(cols); len(pk) != 1 || pk[0].name != "id" {
				violations = append(violations, fmt.Sprintf("%s.id: ID column is not the PRIMARY KEY", table))
			}
			checkID(table, "id")
		}

		for _, col := range cols {
			if !strings.HasSuffix(col.name, "_at") {
				continue
			}
			if col.typ != "TEXT" {
				violations = append(violations, fmt.Sprintf("%s.%s: time column is %s, want TEXT", table, col.name, col.typ))
			}
			if !hasTimeCheck(createSQL(table), col.name) {
				violations = append(violations, fmt.Sprintf("%s.%s: time column has no format CHECK", table, col.name))
			}
		}

		for _, fk := range foreignKeys(tb, tx, table) {
			if !isIndexed(tb, tx, table, fk.cols) {
				violations = append(violations, fmt.Sprintf("%s (%s): foreign key has no index starting with its columns", table, strings.Join(fk.cols, ", ")))
			}
			for i, col := range fk.cols {
				if fk.parentCols[i] != "id" {
					continue
				}
				prefix := checkID(table, col)
				parentPrefix, _, _ := idCheck(createSQL(fk.parent), "id")
				if prefix != "" && parentPrefix != "" && prefix != parentPrefix {
					violations = append(violations, fmt.Sprintf("%s.%s: ID prefix is %s, but it references %s.id with prefix %s", table, col, prefix, fk.parent, parentPrefix))
				}
			}
		}
	}
	return violations
}

func hasTimeCheck(createSQL, col string) bool {
	want := fmt.Sprintf("check(%sisstrftime('%%y-%%m-%%dt%%h:%%m:%%fz',%s))", col, col)
	return strings.Contains(whitespace.ReplaceAllString(strings.ToLower(createSQL), ""), want)
}

var whitespace = regexp.MustCompile(`\s+`)

func idCheck(createSQL, col string) (prefix string, length int, ok bool) {
	re := regexp.MustCompile(`check\(` + regexp.QuoteMeta(col) + `glob'([a-z_]+)_\*'andlength\(` + regexp.QuoteMeta(col) + `\)=(\d+)\)`)
	m := re.FindStringSubmatch(whitespace.ReplaceAllString(strings.ToLower(createSQL), ""))
	if m == nil {
		return "", 0, false
	}
	length, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return m[1], length, true
}

func tableNames(tb testing.TB, tx *sqlite.Tx) []string {
	tb.Helper()
	return mustQueryStrings(tb, tx, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`)
}

type column struct {
	name string
	typ  string
	pk   int // position in the primary key, from 1; 0 if not part of it
}

func columns(tb testing.TB, tx *sqlite.Tx, table string) []column {
	tb.Helper()
	rows, err := tx.Query(`SELECT name, upper(type), pk FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		tb.Fatal(err)
	}
	defer rows.Close()
	var cols []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.name, &c.typ, &c.pk); err != nil {
			tb.Fatal(err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	return cols
}

func primaryKey(cols []column) []column {
	var pk []column
	for _, c := range cols {
		if c.pk > 0 {
			pk = append(pk, c)
		}
	}
	slices.SortFunc(pk, func(a, b column) int { return a.pk - b.pk })
	return pk
}

type foreignKey struct {
	cols       []string
	parent     string
	parentCols []string
}

// A key declared without
// columns ("REFERENCES sites") references the parent's primary key.
func foreignKeys(tb testing.TB, tx *sqlite.Tx, table string) []foreignKey {
	tb.Helper()
	rows, err := tx.Query(`SELECT id, "table", "from", "to" FROM pragma_foreign_key_list(?) ORDER BY id, seq`, table)
	if err != nil {
		tb.Fatal(err)
	}
	defer rows.Close()
	var fks []foreignKey
	last := -1
	for rows.Next() {
		var id int
		var parent, col string
		var to sql.NullString
		if err := rows.Scan(&id, &parent, &col, &to); err != nil {
			tb.Fatal(err)
		}
		if id != last {
			fks = append(fks, foreignKey{parent: parent})
			last = id
		}
		fk := &fks[len(fks)-1]
		fk.cols = append(fk.cols, col)
		fk.parentCols = append(fk.parentCols, to.String)
	}
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	for i, fk := range fks {
		if slices.Contains(fk.parentCols, "") {
			fks[i].parentCols = nil
			for _, c := range primaryKey(columns(tb, tx, fk.parent)) {
				fks[i].parentCols = append(fks[i].parentCols, c.name)
			}
		}
	}
	return fks
}

// isIndexed reports whether cols, in any order, are the leading columns of
// an index on table, or are its INTEGER PRIMARY KEY, which is the rowid
// and so needs no index.
func isIndexed(tb testing.TB, tx *sqlite.Tx, table string, cols []string) bool {
	tb.Helper()
	want := slices.Sorted(slices.Values(cols))

	pk := primaryKey(columns(tb, tx, table))
	if len(pk) == 1 && pk[0].typ == "INTEGER" && slices.Equal(want, []string{pk[0].name}) {
		return true
	}

	for _, index := range mustQueryStrings(tb, tx, `SELECT name FROM pragma_index_list(?)`, table) {
		indexCols := mustQueryStrings(tb, tx, `SELECT coalesce(name, '') FROM pragma_index_info(?) ORDER BY seqno`, index)
		if len(indexCols) < len(want) {
			continue
		}
		if slices.Equal(want, slices.Sorted(slices.Values(indexCols[:len(want)]))) {
			return true
		}
	}
	return false
}

func mustQueryRow(tb testing.TB, tx *sqlite.Tx, query string, args []any, dest ...any) {
	tb.Helper()
	if err := tx.QueryRow(query, args...).Scan(dest...); err != nil {
		tb.Fatalf("%s: %v", query, err)
	}
}

func mustQueryStrings(tb testing.TB, tx *sqlite.Tx, query string, args ...any) []string {
	tb.Helper()
	rows, err := tx.Query(query, args...)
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
