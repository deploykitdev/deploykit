package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

func TestCachingConn(t *testing.T) {
	t.Parallel()

	t.Run("KeepsOneStatementPerQuery", func(t *testing.T) {
		conn := mustWriterConn(t)
		for want := range 5 {
			if got := mustSelect(t, conn, `SELECT ?`, want); got != want {
				t.Fatalf("got %d, want %d", got, want)
			}
		}
		if n := cachedStmts(t, conn); n != 1 {
			t.Fatalf("%d statements cached, want 1", n)
		}
	})

	t.Run("SameQueryWhileItsRowsAreRead", func(t *testing.T) {
		conn := mustWriterConn(t)
		const query = `SELECT value FROM json_each(?)`
		rows, err := conn.QueryContext(context.Background(), query, `[1, 2, 3]`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var outer []int
		for rows.Next() {
			var v int
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			outer = append(outer, v)
			if got := mustSelect(t, conn, query, `[9]`); got != 9 {
				t.Fatalf("inner query got %d, want 9", got)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(outer) != "[1 2 3]" {
			t.Fatalf("outer query read %v, want [1 2 3]", outer)
		}
	})

	t.Run("BoundedWhenQueriesVary", func(t *testing.T) {
		conn := mustWriterConn(t)
		for i := range maxCachedStmts * 2 {
			if got := mustSelect(t, conn, fmt.Sprintf(`SELECT ? LIMIT %d`, i+1), i); got != i {
				t.Fatalf("got %d, want %d", got, i)
			}
		}
		if n := cachedStmts(t, conn); n != maxCachedStmts {
			t.Fatalf("%d statements cached, want %d", n, maxCachedStmts)
		}
	})

	t.Run("SchemaChange", func(t *testing.T) {
		conn := mustWriterConn(t)
		mustExecOn(t, conn, `CREATE TABLE things (a INTEGER)`)
		mustExecOn(t, conn, `INSERT INTO things VALUES (?)`, 1)
		const query = `SELECT * FROM things WHERE a = ?`
		mustSelect(t, conn, query, 1)
		mustExecOn(t, conn, `ALTER TABLE things ADD COLUMN b INTEGER DEFAULT 7`)
		var a, b int
		if err := conn.QueryRowContext(context.Background(), query, 1).Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		if a != 1 || b != 7 {
			t.Fatalf("a=%d b=%d, want 1 and 7", a, b)
		}
	})

	t.Run("UsableAfterAnError", func(t *testing.T) {
		conn := mustWriterConn(t)
		mustExecOn(t, conn, `CREATE TABLE things (a INTEGER UNIQUE)`)
		const insert = `INSERT INTO things VALUES (?)`
		mustExecOn(t, conn, insert, 1)
		if _, err := conn.ExecContext(context.Background(), insert, 1); !isUniqueViolation(err) {
			t.Fatalf("err=%v, want a unique violation", err)
		}
		mustExecOn(t, conn, insert, 2)
	})
}

func mustWriterConn(tb testing.TB) *sql.Conn {
	tb.Helper()
	conn, err := mustOpenEmptyDB(tb).write.Conn(context.Background())
	if err != nil {
		tb.Fatal(err)
	}
	err = conn.Raw(func(c any) error {
		for c := c.(*cachingConn); c.evictIdle(); {
		}
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { conn.Close() })
	return conn
}

func cachedStmts(tb testing.TB, conn *sql.Conn) (n int) {
	tb.Helper()
	if err := conn.Raw(func(c any) error { n = len(c.(*cachingConn).stmts); return nil }); err != nil {
		tb.Fatal(err)
	}
	return n
}

func mustSelect(tb testing.TB, conn *sql.Conn, query string, arg any) (v int) {
	tb.Helper()
	if err := conn.QueryRowContext(context.Background(), query, arg).Scan(&v); err != nil {
		tb.Fatal(err)
	}
	return v
}

func mustExecOn(tb testing.TB, conn *sql.Conn, query string, args ...any) {
	tb.Helper()
	if _, err := conn.ExecContext(context.Background(), query, args...); err != nil {
		tb.Fatal(err)
	}
}
