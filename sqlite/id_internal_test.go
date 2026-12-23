package sqlite

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

type server struct{}

func (server) IDPrefix() string { return "srv" }

type site struct{}

func (site) IDPrefix() string { return "site" }

const idTables = `
	CREATE TABLE test_servers (
		id TEXT PRIMARY KEY CHECK (id GLOB 'srv_*' AND length(id) = 30)
	) STRICT;
	CREATE TABLE test_sites (
		id        TEXT PRIMARY KEY CHECK (id GLOB 'site_*' AND length(id) = 31),
		server_id TEXT REFERENCES test_servers (id) CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30)
	) STRICT;
`

func TestNullID(t *testing.T) {
	t.Parallel()

	t.Run("RoundTrip", func(t *testing.T) {
		tx := mustBeginTx(t, idTables)
		srv, st := newID[server](tx), newID[site](tx)
		mustExec(t, tx, `INSERT INTO test_servers (id) VALUES (?)`, nullID(&srv))
		mustExec(t, tx, `INSERT INTO test_sites (id, server_id) VALUES (?, ?)`, nullID(&st), nullID(&srv))

		var gotSite deploykit.ID[site]
		var gotServer deploykit.ID[server]
		var stored, typ string
		if err := tx.QueryRow(`SELECT id, server_id, server_id, typeof(server_id) FROM test_sites`).Scan(nullID(&gotSite), nullID(&gotServer), &stored, &typ); err != nil {
			t.Fatal(err)
		}
		if gotSite != st || gotServer != srv {
			t.Fatalf("got %s %s, want %s %s", gotSite, gotServer, st, srv)
		}
		if stored != srv.String() || typ != "text" {
			t.Fatalf("stored %q as %s, want %q as text", stored, typ, srv.String())
		}
	})

	t.Run("ZeroIsNull", func(t *testing.T) {
		tx := mustBeginTx(t, idTables)
		st := newID[site](tx)
		var none deploykit.ID[server]
		mustExec(t, tx, `INSERT INTO test_sites (id, server_id) VALUES (?, ?)`, nullID(&st), nullID(&none))

		var isNull bool
		got := newID[server](tx)
		if err := tx.QueryRow(`SELECT server_id IS NULL, server_id FROM test_sites`).Scan(&isNull, nullID(&got)); err != nil {
			t.Fatal(err)
		}
		if !isNull || !got.IsZero() {
			t.Fatalf("null=%v id=%s, want NULL and zero", isNull, got)
		}
	})

	// A create helper that forgets newID inserts the zero ID, which is
	// NULL; a STRICT table's primary key refuses it.
	t.Run("ErrPrimaryKeyZero", func(t *testing.T) {
		tx := mustBeginTx(t, idTables)
		var none deploykit.ID[server]
		_, err := tx.Exec(`INSERT INTO test_servers (id) VALUES (?)`, nullID(&none))
		if err == nil || !strings.Contains(err.Error(), "NOT NULL constraint failed: test_servers.id") {
			t.Fatalf("err=%v, want NOT NULL constraint", err)
		}
	})

	t.Run("CheckRejectsOtherKind", func(t *testing.T) {
		tx := mustBeginTx(t, idTables)
		st := newID[site](tx)
		_, err := tx.Exec(`INSERT INTO test_servers (id) VALUES (?)`, nullID(&st))
		if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Fatalf("err=%v, want CHECK constraint", err)
		}
	})

	t.Run("ErrScanOtherKind", func(t *testing.T) {
		tx := mustBeginTx(t, idTables)
		st := newID[site](tx)
		var got deploykit.ID[server]
		err := tx.QueryRow(`SELECT ?`, st.String()).Scan(nullID(&got))
		if err == nil || !strings.Contains(err.Error(), "scan id") {
			t.Fatalf("err=%v, want scan error", err)
		}
		if code := deploykit.ErrorCode(err); code != deploykit.EINTERNAL {
			t.Fatalf("code=%q, want %q", code, deploykit.EINTERNAL)
		}
	})
}

func TestNewID_TxNow(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	db.Now = func() time.Time { return now }
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	first, second := newID[server](tx), newID[server](tx)
	if second.String() <= first.String() {
		t.Fatalf("%s after %s, want later", second, first)
	}
	var b [8]byte
	copy(b[2:], first[:6])
	if got, want := int64(binary.BigEndian.Uint64(b[:])), now.UnixMilli(); got != want {
		t.Fatalf("timestamp=%d, want the transaction's now %d", got, want)
	}
}

func mustBeginTx(tb testing.TB, schema string) *Tx {
	tb.Helper()
	tx, err := mustOpenEmptyDB(tb).BeginTx(context.Background(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { tx.Rollback() })
	mustExec(tb, tx, schema)
	return tx
}

func mustExec(tb testing.TB, tx *Tx, query string, args ...any) {
	tb.Helper()
	if _, err := tx.Exec(query, args...); err != nil {
		tb.Fatalf("%s: %v", query, err)
	}
}
