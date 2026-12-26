package sqlite

import (
	"context"
	"fmt"
	"io/fs"
	"net/netip"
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

		rows, err := db.write.Query(`SELECT name FROM migrations ORDER BY name`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if got, want := names, []string{"0001_a.sql", "0002_b.sql"}; !slices.Equal(got, want) {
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

func TestDB_migrate_SessionActivity(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0006")); err != nil {
		t.Fatal(err)
	}
	g := &deploykit.IDGenerator{}
	created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	expires := created.Add(30 * 24 * time.Hour)
	userID := deploykit.NewID[deploykit.User](g, created)
	sessionID := deploykit.NewID[deploykit.Session](g, created)
	token := deploykit.NewSessionToken()
	if _, err := db.write.Exec(`
		INSERT INTO users (id, name, email, created_at, updated_at) VALUES (?1, 'Jo', 'jo@example.com', ?2, ?2);
		INSERT INTO sessions (id, user_id, token_hash, created_at, expires_at) VALUES (?3, ?1, ?4, ?2, ?5);
	`, userID.String(), created.Format(timeFormat), sessionID.String(), deploykit.HashToken(token), expires.Format(timeFormat)); err != nil {
		t.Fatal(err)
	}

	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	db.Now = func() time.Time { return created.Add(time.Hour) }
	session, err := NewSessionService(db).FindSessionByToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if session.ID != sessionID || session.User == nil || session.User.ID != userID {
		t.Fatalf("session=%+v, want %s of %s", session, sessionID, userID)
	}
	if session.Client != "" || session.UserAgent != "" {
		t.Fatalf("Client=%q UserAgent=%q, want both empty", session.Client, session.UserAgent)
	}
	if !session.CreatedAt.Equal(created) || !session.ActiveAt.Equal(created) || !session.ExpiresAt.Equal(expires) {
		t.Fatalf("CreatedAt=%v ActiveAt=%v ExpiresAt=%v, want %v, %v and %v", session.CreatedAt, session.ActiveAt, session.ExpiresAt, created, created, expires)
	}
}

func TestDB_migrate_UserAvatar(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0007")); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	userID := deploykit.NewID[deploykit.User](&deploykit.IDGenerator{}, created)
	if _, err := db.write.Exec(`
		INSERT INTO users (id, name, email, created_at, updated_at) VALUES (?1, 'Jo', 'jo@example.com', ?2, ?2);
	`, userID.String(), created.Format(timeFormat)); err != nil {
		t.Fatal(err)
	}

	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	user, err := NewUserService(db).FindUserByID(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "Jo" || user.AvatarKey != "" || user.AvatarURL != "" {
		t.Fatalf("user=%+v, want Jo without an avatar", user)
	}
}

func migrationsBefore(tb testing.TB, name string) fstest.MapFS {
	tb.Helper()
	names, err := fs.Glob(migrationFS, "migration/*.sql")
	if err != nil {
		tb.Fatal(err)
	}
	fsys := fstest.MapFS{}
	for _, n := range names {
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

func TestDB_migrate_OrganizationPersonalUser(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0008")); err != nil {
		t.Fatal(err)
	}
	g := &deploykit.IDGenerator{}
	created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	jo := deploykit.NewID[deploykit.User](g, created)
	ana := deploykit.NewID[deploykit.User](g, created)
	personal := deploykit.NewID[deploykit.Organization](g, created)
	shared := deploykit.NewID[deploykit.Organization](g, created)
	if _, err := db.write.Exec(`
		INSERT INTO users (id, name, email, created_at, updated_at) VALUES (?1, 'Jo', 'jo@example.com', ?5, ?5), (?2, 'Ana', 'ana@example.com', ?5, ?5);
		INSERT INTO organizations (id, name, type, created_at, updated_at) VALUES (?3, 'Jo', 'personal', ?5, ?5), (?4, 'Acme', 'shared', ?5, ?5);
		INSERT INTO members (id, organization_id, user_id, role, created_at, updated_at) VALUES
			(?6, ?3, ?1, 'owner', ?5, ?5), (?7, ?3, ?2, 'member', ?5, ?5), (?8, ?4, ?2, 'owner', ?5, ?5);
	`, jo.String(), ana.String(), personal.String(), shared.String(), created.Format(timeFormat),
		deploykit.NewID[deploykit.Member](g, created).String(), deploykit.NewID[deploykit.Member](g, created).String(), deploykit.NewID[deploykit.Member](g, created).String()); err != nil {
		t.Fatal(err)
	}

	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	s := NewOrganizationService(db)
	for _, tt := range []struct {
		id   deploykit.OrganizationID
		want deploykit.UserID
	}{{personal, jo}, {shared, deploykit.UserID{}}} {
		org, err := s.FindOrganizationByID(context.Background(), tt.id)
		if err != nil {
			t.Fatal(err)
		}
		if org.PersonalUserID != tt.want {
			t.Fatalf("%s: PersonalUserID=%q, want %q", org.Name, org.PersonalUserID, tt.want)
		}
	}
	if _, n, err := NewMemberService(db).FindMembers(context.Background(), personal, deploykit.MemberFilter{}); err != nil || n != 2 {
		t.Fatalf("members=%d err=%v, want both kept", n, err)
	}
}

func TestDB_migrate_ServerAgents(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0013")); err != nil {
		t.Fatal(err)
	}
	g := &deploykit.IDGenerator{}
	created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	next := created.Add(40 * time.Second)
	orgA := deploykit.NewID[deploykit.Organization](g, created)
	orgB := deploykit.NewID[deploykit.Organization](g, created)
	connA := deploykit.NewID[deploykit.Connection](g, created)
	connB := deploykit.NewID[deploykit.Connection](g, created)
	running := deploykit.NewID[deploykit.Server](g, created)
	failed := deploykit.NewID[deploykit.Server](g, created)
	if _, err := db.write.Exec(`
		INSERT INTO organizations (id, name, type, created_at, updated_at) VALUES (?1, 'Acme', 'shared', ?5, ?5), (?2, 'Other', 'shared', ?5, ?5);
		INSERT INTO connections (id, organization_id, provider, name, credentials, credentials_key_id, created_at, updated_at) VALUES
			(?3, ?1, 'hetzner', 'Hetzner', x'00', '0123456789abcdef', ?5, ?5),
			(?4, ?2, 'hetzner', 'Hetzner', x'00', '0123456789abcdef', ?5, ?5);
		INSERT INTO servers (id, organization_id, connection_id, name, region, size, status, cloud_id, ipv4, ipv6, problem, attempts, next_attempt_at, created_at, updated_at) VALUES
			(?6, ?1, ?3, 'web-1', 'fsn1', 'cx22', 'running', '4711', '203.0.113.7', '2001:db8::1', NULL, 0, NULL, ?5, ?5),
			(?7, ?1, ?3, 'web-2', 'fsn1', 'cx22', 'failed', '', NULL, NULL, '{"code":"invalid","text":"Refused."}', 2, ?8, ?5, ?5);
	`, orgA.String(), orgB.String(), connA.String(), connB.String(), created.Format(timeFormat),
		running.String(), failed.String(), next.Format(timeFormat)); err != nil {
		t.Fatal(err)
	}

	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := NewServerService(db)
	servers, n, err := s.FindServers(ctx, orgA, deploykit.ServerFilter{ConnectionID: &connA})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("servers=%d, want both kept", n)
	}
	want := []*deploykit.Server{
		{
			ID: running, OrganizationID: orgA, ConnectionID: connA, Name: "web-1", Region: "fsn1", Size: "cx22",
			Status: deploykit.ServerRunning, CloudID: "4711", SecurityUpdates: true,
			IPv4: netip.MustParseAddr("203.0.113.7"), IPv6: netip.MustParseAddr("2001:db8::1"),
			NetworkAddress: netip.MustParseAddr("10.93.0.1"),
			CreatedAt:      created, UpdatedAt: created,
		},
		{
			ID: failed, OrganizationID: orgA, ConnectionID: connA, Name: "web-2", Region: "fsn1", Size: "cx22",
			Status: deploykit.ServerFailed, Problem: &deploykit.Error{Code: deploykit.EINVALID, Text: "Refused."},
			Attempts: 2, NextAttemptAt: next, SecurityUpdates: true,
			NetworkAddress: netip.MustParseAddr("10.93.0.2"),
			CreatedAt:      created, UpdatedAt: created,
		},
	}
	if !reflect.DeepEqual(servers, want) {
		t.Fatalf("servers=%+v, want %+v", servers, want)
	}

	var indexes []string
	rows, err := db.write.Query(`SELECT name FROM pragma_index_list('servers') WHERE origin = 'c' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		indexes = append(indexes, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"servers_agent_key", "servers_connection_id", "servers_network_address", "servers_network_key", "servers_status"}; !slices.Equal(indexes, want) {
		t.Fatalf("indexes=%q, want %q", indexes, want)
	}

	if _, err := db.write.Exec(`UPDATE servers SET connection_id = ? WHERE id = ?`, connB.String(), running.String()); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		t.Fatalf("err=%v, want the connection's foreign key kept", err)
	}
	if _, err := db.write.Exec(`UPDATE servers SET name = 'web-1' WHERE id = ?`, failed.String()); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("err=%v, want names kept unique", err)
	}
	if err := s.CreateServer(ctx, orgA, &deploykit.Server{Name: "brought", Status: deploykit.ServerRunning}); err != nil {
		t.Fatal(err)
	}
}

func TestDB_migrate_ServerNetworkAddresses(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0024")); err != nil {
		t.Fatal(err)
	}
	g := &deploykit.IDGenerator{}
	created := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	want := map[deploykit.ServerID]string{}
	var orgs []deploykit.OrganizationID
	for range 2 {
		orgs = append(orgs, deploykit.NewID[deploykit.Organization](g, created))
		if _, err := db.write.Exec(`INSERT INTO organizations (id, name, type, created_at, updated_at) VALUES (?1, 'Acme', 'shared', ?2, ?2)`, orgs[len(orgs)-1].String(), created.Format(timeFormat)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.write.Exec(`BEGIN`); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 300; n++ {
		for _, orgID := range orgs {
			id := deploykit.NewID[deploykit.Server](g, created)
			if _, err := db.write.Exec(`INSERT INTO servers (id, organization_id, name, region, size, status, cloud_id, created_at, updated_at) VALUES (?1, ?2, ?3, '', '', 'running', '', ?4, ?4)`, id.String(), orgID.String(), fmt.Sprint("web-", n), created.Format(timeFormat)); err != nil {
				t.Fatal(err)
			}
			want[id] = fmt.Sprintf("10.93.%d.%d", n/256, n%256)
		}
	}
	if _, err := db.write.Exec(`COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	for _, orgID := range orgs {
		servers, _, err := NewServerService(db).FindServers(t.Context(), orgID, deploykit.ServerFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(servers) != 300 {
			t.Fatalf("%d servers, want 300", len(servers))
		}
		for _, s := range servers {
			if s.NetworkAddress.String() != want[s.ID] {
				t.Errorf("%s is at %s, want %s", s.Name, s.NetworkAddress, want[s.ID])
			}
		}
	}
}

func TestDB_migrate_ForgetsHostKeys(t *testing.T) {
	t.Parallel()

	db := mustOpenEmptyDB(t)
	if err := db.migrate(migrationsBefore(t, "0019")); err != nil {
		t.Fatal(err)
	}
	g := &deploykit.IDGenerator{}
	created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	orgID := deploykit.NewID[deploykit.Organization](g, created)
	serverID := deploykit.NewID[deploykit.Server](g, created)
	if _, err := db.write.Exec(`
		INSERT INTO organizations (id, name, type, created_at, updated_at) VALUES (?1, 'Acme', 'shared', ?3, ?3);
		INSERT INTO servers (id, organization_id, name, region, size, status, cloud_id, ssh_host_key, ssh_host_key_verified, created_at, updated_at)
		VALUES (?2, ?1, 'web-1', '', '', 'running', '', 'ssh-ed25519 AAAA', 1, ?3, ?3);
	`, orgID.String(), serverID.String(), created.Format(timeFormat)); err != nil {
		t.Fatal(err)
	}

	if err := db.migrate(migrationFS); err != nil {
		t.Fatal(err)
	}
	server, err := NewServerService(db).FindServerByID(context.Background(), orgID, serverID)
	if err != nil {
		t.Fatal(err)
	}
	if server.Name != "web-1" || server.SSHHostKey != "" {
		t.Fatalf("server=%+v, want web-1 trusting no host key", server)
	}
}
