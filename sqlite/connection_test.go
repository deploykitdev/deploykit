package sqlite_test

import (
	"bytes"
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

const credentialsPurpose = "connection credentials"

func TestConnectionService_CreateConnection(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))

		conn := &deploykit.Connection{Provider: "hetzner", Name: "  Hetzner, client A  "}
		creds := deploykit.Credentials{"token": "secret-token"}
		if err := s.CreateConnection(ctx, org.ID, conn, creds); err != nil {
			t.Fatal(err)
		}
		if conn.ID.IsZero() || conn.OrganizationID != org.ID || conn.Name != "Hetzner, client A" || conn.CreatedAt.IsZero() || !conn.UpdatedAt.Equal(conn.CreatedAt) {
			t.Fatalf("conn=%+v, want ID, organization, trimmed name and timestamps set", conn)
		}

		found, err := s.FindConnectionByID(ctx, org.ID, conn.ID)
		if err != nil {
			t.Fatal(err)
		}
		if *found != *conn {
			t.Fatalf("found %+v, want %+v", found, conn)
		}
		got, err := s.FindConnectionCredentials(ctx, org.ID, conn.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got, creds) {
			t.Fatalf("credentials=%v, want %v", got, creds)
		}
	})

	t.Run("ErrOrganizationNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))

		for _, orgID := range []deploykit.OrganizationID{{}, deploykit.NewID[deploykit.Organization](&deploykit.IDGenerator{}, time.Now())} {
			conn := &deploykit.Connection{Provider: "hetzner", Name: "Hetzner"}
			err := s.CreateConnection(ctx, orgID, conn, deploykit.Credentials{"token": "t"})
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Organization not found." {
				t.Fatalf("org %q: err=%v, want ENOTFOUND, Organization not found.", orgID, err)
			}
		}
		if n := sqlitetest.MustCountRows(t, db, "connections"); n != 0 {
			t.Fatalf("connections=%d, want none", n)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))

		err := s.CreateConnection(ctx, org.ID, &deploykit.Connection{Provider: "hetzner", Name: "   "}, nil)
		mustFieldError(t, err, deploykit.EINVALID, "name", deploykit.FieldRequired, "Enter a name.")
	})
}

func TestConnectionService_FindConnections(t *testing.T) {
	t.Parallel()

	t.Run("Filter", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		a := mustConnection(t, s, org.ID, "hetzner", "A")
		b := mustConnection(t, s, org.ID, "digitalocean", "B")
		c := mustConnection(t, s, org.ID, "hetzner", "C")

		conns, n, err := s.FindConnections(ctx, org.ID, deploykit.ConnectionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustConnectionIDs(t, conns, a.ID, b.ID, c.ID)
		if n != 3 {
			t.Fatalf("n=%d, want 3", n)
		}

		conns, n, err = s.FindConnections(ctx, org.ID, deploykit.ConnectionFilter{Offset: 1, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		mustConnectionIDs(t, conns, b.ID)
		if n != 3 {
			t.Fatalf("n=%d, want 3", n)
		}
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		b := MustCreateOrganization(t, ctx, db, "B", jo.ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		inA := mustConnection(t, s, a.ID, "hetzner", "A")
		inB := mustConnection(t, s, b.ID, "hetzner", "B")

		if got, err := s.FindConnectionByID(ctx, a.ID, inB.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("B's connection in A: got %+v, %v; want ENOTFOUND", got, err)
		}
		if got, err := s.FindConnectionCredentials(ctx, a.ID, inB.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("B's credentials in A: got %v, %v; want ENOTFOUND", got, err)
		}
		conns, n, err := s.FindConnections(ctx, a.ID, deploykit.ConnectionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustConnectionIDs(t, conns, inA.ID)
		if n != 1 {
			t.Fatalf("n=%d, want 1", n)
		}
		if conns, n, err := s.FindConnections(ctx, a.ID, deploykit.ConnectionFilter{ID: &inB.ID}); err != nil || n != 0 || len(conns) != 0 {
			t.Fatalf("B's connection by ID in A=%+v n=%d err=%v, want none", conns, n, err)
		}
	})

	t.Run("ZeroOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		conn := mustConnection(t, s, org.ID, "hetzner", "A")
		var zero deploykit.OrganizationID

		for _, filter := range []deploykit.ConnectionFilter{{}, {ID: &conn.ID}} {
			if conns, n, err := s.FindConnections(ctx, zero, filter); err != nil || n != 0 || len(conns) != 0 {
				t.Fatalf("filter %+v: conns=%+v n=%d err=%v, want none", filter, conns, n, err)
			}
		}
		if _, err := s.FindConnectionByID(ctx, zero, conn.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find by ID: err=%v, want ENOTFOUND", err)
		}
		if _, err := s.FindConnectionCredentials(ctx, zero, conn.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find credentials: err=%v, want ENOTFOUND", err)
		}
		name := "Renamed"
		if _, err := s.UpdateConnection(ctx, zero, conn.ID, deploykit.ConnectionUpdate{Name: &name}); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("update: err=%v, want ENOTFOUND", err)
		}
		if err := s.DeleteConnection(ctx, zero, conn.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("delete: err=%v, want ENOTFOUND", err)
		}
		if found, err := s.FindConnectionByID(ctx, org.ID, conn.ID); err != nil || found.Name != "A" {
			t.Fatalf("found %+v, %v; want A unchanged", found, err)
		}
	})
}

func TestConnectionService_UpdateConnection(t *testing.T) {
	t.Parallel()

	t.Run("Name", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		conn := mustConnection(t, s, org.ID, "hetzner", "A")

		name := "  Client B "
		got, err := s.UpdateConnection(ctx, org.ID, conn.ID, deploykit.ConnectionUpdate{Name: &name})
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "Client B" {
			t.Fatalf("Name=%q, want trimmed", got.Name)
		}
		if found, err := s.FindConnectionByID(ctx, org.ID, conn.ID); err != nil || *found != *got {
			t.Fatalf("found %+v, %v; want %+v", found, err, got)
		}
		mustCredentials(t, s, org.ID, conn.ID, deploykit.Credentials{"token": "A"})
	})

	t.Run("Credentials", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		conn := mustConnection(t, s, org.ID, "hetzner", "A")

		creds := deploykit.Credentials{"token": "new"}
		got, err := s.UpdateConnection(ctx, org.ID, conn.ID, deploykit.ConnectionUpdate{Credentials: creds})
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "A" {
			t.Fatalf("Name=%q, want unchanged", got.Name)
		}
		mustCredentials(t, s, org.ID, conn.ID, creds)
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		conn := mustConnection(t, s, org.ID, "hetzner", "A")

		name := ""
		got, err := s.UpdateConnection(ctx, org.ID, conn.ID, deploykit.ConnectionUpdate{Name: &name, Credentials: deploykit.Credentials{"token": "new"}})
		mustFieldError(t, err, deploykit.EINVALID, "name", deploykit.FieldRequired, "Enter a name.")
		if got == nil || got.Name != "" {
			t.Fatalf("got %+v, want the rejected state", got)
		}
		mustCredentials(t, s, org.ID, conn.ID, deploykit.Credentials{"token": "A"})
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		b := MustCreateOrganization(t, ctx, db, "B", jo.ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		inB := mustConnection(t, s, b.ID, "hetzner", "B")

		name := "Taken over"
		got, err := s.UpdateConnection(ctx, a.ID, inB.ID, deploykit.ConnectionUpdate{Name: &name, Credentials: deploykit.Credentials{"token": "mine"}})
		if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("got %+v, %v; want ENOTFOUND", got, err)
		}
		if found, err := s.FindConnectionByID(ctx, b.ID, inB.ID); err != nil || *found != *inB {
			t.Fatalf("found %+v, %v; want %+v unchanged", found, err, inB)
		}
		mustCredentials(t, s, b.ID, inB.ID, deploykit.Credentials{"token": "B"})
	})
}

func TestConnectionService_DeleteConnection(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		conn := mustConnection(t, s, org.ID, "hetzner", "A")

		if err := s.DeleteConnection(ctx, org.ID, conn.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FindConnectionByID(ctx, org.ID, conn.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find after delete: %v, want ENOTFOUND", err)
		}
		if err := s.DeleteConnection(ctx, org.ID, conn.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("second delete: %v, want ENOTFOUND", err)
		}
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		b := MustCreateOrganization(t, ctx, db, "B", jo.ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		inB := mustConnection(t, s, b.ID, "hetzner", "B")

		if err := s.DeleteConnection(ctx, a.ID, inB.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("err=%v, want ENOTFOUND", err)
		}
		if _, err := s.FindConnectionByID(ctx, b.ID, inB.ID); err != nil {
			t.Fatalf("find after refused delete: %v", err)
		}
	})

	t.Run("ErrServers", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		conn := mustConnection(t, s, org.ID, "hetzner", "A")
		server := mustServer(t, db, org.ID, conn.ID, "web-1")

		err := s.DeleteConnection(ctx, org.ID, conn.ID)
		if deploykit.ErrorCode(err) != deploykit.ECONFLICT || deploykit.ErrorMessage(err) != "Delete the servers made with this connection first." {
			t.Fatalf("err=%v, want ECONFLICT", err)
		}
		if _, err := s.FindConnectionByID(ctx, org.ID, conn.ID); err != nil {
			t.Fatalf("find after refused delete: %v", err)
		}

		if err := sqlite.NewServerService(db).DeleteServer(ctx, org.ID, server.ID, deploykit.ServerCreating); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteConnection(ctx, org.ID, conn.ID); err != nil {
			t.Fatal(err)
		}
	})
}

func TestConnectionService_Credentials(t *testing.T) {
	t.Parallel()

	t.Run("Sealed", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		key := deploykit.NewKey()
		s := sqlite.NewConnectionService(db, mustSealer(t, key))
		conn := &deploykit.Connection{Provider: "hetzner", Name: "A"}
		if err := s.CreateConnection(ctx, org.ID, conn, deploykit.Credentials{"token": "plain-secret-token"}); err != nil {
			t.Fatal(err)
		}

		keyID, sealed := mustStoredCredentials(t, db, conn.ID)
		if keyID != key.ID() {
			t.Fatalf("key ID=%q, want the current key's %q", keyID, key.ID())
		}
		if bytes.Contains(sealed, []byte("plain-secret-token")) || bytes.Contains(sealed, []byte("token")) {
			t.Fatalf("stored credentials %q hold the plaintext", sealed)
		}
	})

	// Sealed credentials copied into another connection's row, as someone
	// with the database but not the key might, don't open there.
	t.Run("ErrCopiedToAnotherRow", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		a := mustConnection(t, s, org.ID, "hetzner", "A")
		b := mustConnection(t, s, org.ID, "hetzner", "B")

		keyID, sealed := mustStoredCredentials(t, db, a.ID)
		mustExecTx(t, db, `UPDATE connections SET credentials = ?, credentials_key_id = ? WHERE id = ?`, sealed, keyID, b.ID.String())

		if creds, err := s.FindConnectionCredentials(ctx, org.ID, b.ID); err == nil {
			t.Fatalf("credentials=%v, want an error", creds)
		}
		mustCredentials(t, s, org.ID, a.ID, deploykit.Credentials{"token": "A"})
	})

	t.Run("ErrKeyNotGiven", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
		conn := mustConnection(t, sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey())), org.ID, "hetzner", "A")

		s := sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey()))
		if creds, err := s.FindConnectionCredentials(ctx, org.ID, conn.ID); deploykit.ErrorCode(err) != deploykit.EINTERNAL {
			t.Fatalf("credentials=%v err=%v, want an internal error", creds, err)
		}
	})
}

func TestConnectionService_Reseal(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	keys := sqlite.NewKeyService(db)
	org := MustCreateOrganization(t, ctx, db, "Acme", mustUser(t, db, "jo@example.com").ID)
	oldKey, newKey := deploykit.NewKey(), deploykit.NewKey()

	MustUseKeys(t, ctx, keys, oldKey.ID())
	old := sqlite.NewConnectionService(db, mustSealer(t, oldKey))
	a := mustConnection(t, old, org.ID, "hetzner", "A")
	b := mustConnection(t, old, org.ID, "hetzner", "B")

	MustUseKeys(t, ctx, keys, newKey.ID(), oldKey.ID())
	if err := keys.UseKeys(ctx, []string{newKey.ID()}); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Fatalf("drop the old key before resealing: err=%v, want ECONFLICT", err)
	}

	s := sqlite.NewConnectionService(db, mustSealer(t, newKey, oldKey))
	mustUpdateCredentials(t, s, org.ID, b.ID, deploykit.Credentials{"token": "B2"})
	n, err := s.Reseal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("resealed %d, want only A: B's new credentials are already under the new key", n)
	}
	if n, err := s.Reseal(ctx); err != nil || n != 0 {
		t.Fatalf("second reseal: n=%d err=%v, want 0", n, err)
	}

	MustUseKeys(t, ctx, keys, newKey.ID())
	only := sqlite.NewConnectionService(db, mustSealer(t, newKey))
	mustCredentials(t, only, org.ID, a.ID, deploykit.Credentials{"token": "A"})
	mustCredentials(t, only, org.ID, b.ID, deploykit.Credentials{"token": "B2"})
}

func mustSealer(tb testing.TB, current deploykit.Key, previous ...deploykit.Key) *deploykit.Sealer {
	tb.Helper()
	s, err := deploykit.NewSealer(deploykit.Keyring{Current: current, Previous: previous}, credentialsPurpose)
	if err != nil {
		tb.Fatal(err)
	}
	return s
}

// mustConnection creates a connection named name whose credentials are
// {"token": name}.
func mustConnection(tb testing.TB, s *sqlite.ConnectionService, orgID deploykit.OrganizationID, provider, name string) *deploykit.Connection {
	tb.Helper()
	conn := &deploykit.Connection{Provider: provider, Name: name}
	if err := s.CreateConnection(context.Background(), orgID, conn, deploykit.Credentials{"token": name}); err != nil {
		tb.Fatal(err)
	}
	return conn
}

func mustUpdateCredentials(tb testing.TB, s *sqlite.ConnectionService, orgID deploykit.OrganizationID, id deploykit.ConnectionID, creds deploykit.Credentials) {
	tb.Helper()
	if _, err := s.UpdateConnection(context.Background(), orgID, id, deploykit.ConnectionUpdate{Credentials: creds}); err != nil {
		tb.Fatal(err)
	}
}

func mustCredentials(tb testing.TB, s *sqlite.ConnectionService, orgID deploykit.OrganizationID, id deploykit.ConnectionID, want deploykit.Credentials) {
	tb.Helper()
	got, err := s.FindConnectionCredentials(context.Background(), orgID, id)
	if err != nil {
		tb.Fatal(err)
	}
	if !maps.Equal(got, want) {
		tb.Fatalf("credentials=%v, want %v", got, want)
	}
}

func mustStoredCredentials(tb testing.TB, db *sqlite.DB, id deploykit.ConnectionID) (keyID string, sealed []byte) {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT credentials_key_id, credentials FROM connections WHERE id = ?`, id.String()).Scan(&keyID, &sealed); err != nil {
		tb.Fatal(err)
	}
	return keyID, sealed
}

// mustExecTx runs query in its own write transaction, as a change made to
// the database behind the services' back.
func mustExecTx(tb testing.TB, db *sqlite.DB, query string, args ...any) {
	tb.Helper()
	if err := execTx(db, query, args...); err != nil {
		tb.Fatal(err)
	}
}

func execTx(db *sqlite.DB, query string, args ...any) error {
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(query, args...); err != nil {
		return err
	}
	return tx.Commit()
}

func mustConnectionIDs(tb testing.TB, conns []*deploykit.Connection, want ...deploykit.ConnectionID) {
	tb.Helper()
	var got []string
	for _, c := range conns {
		got = append(got, c.ID.String())
	}
	var w []string
	for _, id := range want {
		w = append(w, id.String())
	}
	if strings.Join(got, ",") != strings.Join(w, ",") {
		tb.Fatalf("connections=%v, want %v", got, w)
	}
}
