package sqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestServerService_CreateServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)

		server := &deploykit.Server{ConnectionID: conn.ID, Name: "web-1", Region: "fsn1", Size: "cx22", Status: deploykit.ServerCreating}
		if err := s.CreateServer(ctx, org.ID, server); err != nil {
			t.Fatal(err)
		}
		if server.ID.IsZero() || server.OrganizationID != org.ID || server.CreatedAt.IsZero() || !server.UpdatedAt.Equal(server.CreatedAt) {
			t.Fatalf("server=%+v, want ID, organization and timestamps set", server)
		}
		found, err := s.FindServerByID(ctx, org.ID, server.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(found, server) {
			t.Fatalf("found %+v, want %+v", found, server)
		}
		if found.IPv4.IsValid() || found.IPv6.IsValid() || found.CloudID != "" || found.Problem != nil {
			t.Fatalf("found %+v, want no addresses, cloud ID or problem", found)
		}
	})

	t.Run("ErrConnectionNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		_, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerService(db)

		for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
			err := s.CreateServer(ctx, orgID, &deploykit.Server{ConnectionID: inB.ID, Name: "web-1", Region: "fsn1", Size: "cx22", Status: deploykit.ServerCreating})
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Connection not found." {
				t.Fatalf("org %q: err=%v, want ENOTFOUND, Connection not found.", orgID, err)
			}
		}
		if n := sqlitetest.MustCountRows(t, db, "servers"); n != 0 {
			t.Fatalf("servers=%d, want none", n)
		}
	})

	t.Run("ErrNameTaken", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerService(db)
		mustServer(t, db, a.ID, inA.ID, "web-1")

		err := s.CreateServer(ctx, a.ID, &deploykit.Server{ConnectionID: inA.ID, Name: "web-1", Region: "fsn1", Size: "cx22", Status: deploykit.ServerCreating})
		mustFieldError(t, err, deploykit.ECONFLICT, "name", deploykit.FieldTaken, "Another server in this organization has this name.")

		mustServer(t, db, b.ID, inB.ID, "web-1")
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")

		err := sqlite.NewServerService(db).CreateServer(ctx, org.ID, &deploykit.Server{ConnectionID: conn.ID, Name: "Web_1", Region: "fsn1", Size: "cx22", Status: deploykit.ServerCreating})
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
	})
}

func TestServerService_FindServers(t *testing.T) {
	t.Parallel()

	t.Run("Filter", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, a := mustOrganizationWithConnection(t, db, "jo@example.com")
		b := mustConnection(t, sqlite.NewConnectionService(db, mustSealer(t, deploykit.NewKey())), org.ID, "hetzner", "B")
		s := sqlite.NewServerService(db)
		web1 := mustServer(t, db, org.ID, a.ID, "web-1")
		web2 := mustServer(t, db, org.ID, b.ID, "web-2")
		web3 := mustServer(t, db, org.ID, a.ID, "web-3")
		mustUpdateServer(t, s, org.ID, web3.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerRunning)})

		servers, n, err := s.FindServers(ctx, org.ID, deploykit.ServerFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustServerIDs(t, servers, web1.ID, web2.ID, web3.ID)
		if n != 3 {
			t.Fatalf("n=%d, want 3", n)
		}

		servers, n, err = s.FindServers(ctx, org.ID, deploykit.ServerFilter{ConnectionID: &a.ID})
		if err != nil {
			t.Fatal(err)
		}
		mustServerIDs(t, servers, web1.ID, web3.ID)

		servers, n, err = s.FindServers(ctx, org.ID, deploykit.ServerFilter{Offset: 1, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		mustServerIDs(t, servers, web2.ID)
		if n != 3 {
			t.Fatalf("n=%d, want 3", n)
		}
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerService(db)
		serverA := mustServer(t, db, a.ID, inA.ID, "web-1")
		serverB := mustServer(t, db, b.ID, inB.ID, "web-1")

		if got, err := s.FindServerByID(ctx, a.ID, serverB.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("B's server in A: got %+v, %v; want ENOTFOUND", got, err)
		}
		servers, n, err := s.FindServers(ctx, a.ID, deploykit.ServerFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustServerIDs(t, servers, serverA.ID)
		if n != 1 {
			t.Fatalf("n=%d, want 1", n)
		}
		for _, filter := range []deploykit.ServerFilter{{ID: &serverB.ID}, {ConnectionID: &inB.ID}} {
			if servers, n, err := s.FindServers(ctx, a.ID, filter); err != nil || n != 0 || len(servers) != 0 {
				t.Fatalf("filter %+v in A: servers=%+v n=%d err=%v, want none", filter, servers, n, err)
			}
		}
	})

	t.Run("ZeroOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")
		var zero deploykit.OrganizationID

		for _, filter := range []deploykit.ServerFilter{{}, {ID: &server.ID}, {ConnectionID: &conn.ID}} {
			if servers, n, err := s.FindServers(ctx, zero, filter); err != nil || n != 0 || len(servers) != 0 {
				t.Fatalf("filter %+v: servers=%+v n=%d err=%v, want none", filter, servers, n, err)
			}
		}
		if _, err := s.FindServerByID(ctx, zero, server.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find by ID: err=%v, want ENOTFOUND", err)
		}
		if _, err := s.UpdateServer(ctx, zero, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)}); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("update: err=%v, want ENOTFOUND", err)
		}
		if err := s.DeleteServer(ctx, zero, server.ID, server.Status); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("delete: err=%v, want ENOTFOUND", err)
		}
		mustServerUnchanged(t, s, server)
	})
}

func TestServerService_FindServersInProgress(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	s := sqlite.NewServerService(db)
	creating := mustServer(t, db, a.ID, inA.ID, "creating")
	starting := mustServer(t, db, b.ID, inB.ID, "starting")
	running := mustServer(t, db, a.ID, inA.ID, "running")
	failed := mustServer(t, db, b.ID, inB.ID, "failed")
	deleting := mustServer(t, db, a.ID, inA.ID, "deleting")
	mustUpdateServer(t, s, b.ID, starting.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerStarting)})
	mustUpdateServer(t, s, a.ID, running.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerRunning)})
	mustUpdateServer(t, s, b.ID, failed.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerFailed), Problem: deploykit.Errorf(deploykit.EINVALID, "Refused.")})
	mustUpdateServer(t, s, a.ID, deleting.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})

	servers, err := s.FindServersInProgress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustServerIDs(t, servers, creating.ID, starting.ID, deleting.ID)
	if servers[1].OrganizationID != b.ID {
		t.Fatalf("OrganizationID=%q, want B's", servers[1].OrganizationID)
	}
}

func TestServerService_UpdateServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")
		db.Now = func() time.Time { return server.CreatedAt.Add(time.Minute) }

		ipv4, ipv6 := netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("2001:db8::1")
		got, err := s.UpdateServer(ctx, org.ID, server.ID, deploykit.ServerUpdate{
			IfStatus: ptr(deploykit.ServerCreating),
			Status:   ptr(deploykit.ServerRunning),
			CloudID:  ptr("4711"),
			IPv4:     &ipv4,
			IPv6:     &ipv6,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != deploykit.ServerRunning || got.CloudID != "4711" || got.IPv4 != ipv4 || got.IPv6 != ipv6 || !got.UpdatedAt.Equal(server.CreatedAt.Add(time.Minute)) {
			t.Fatalf("got %+v, want running at 4711 with both addresses", got)
		}
		mustServerUnchanged(t, s, got)

		var none netip.Addr
		got, err = s.UpdateServer(ctx, org.ID, server.ID, deploykit.ServerUpdate{IPv6: &none})
		if err != nil {
			t.Fatal(err)
		}
		if got.IPv4 != ipv4 || got.IPv6.IsValid() {
			t.Fatalf("IPv4=%v IPv6=%v, want only IPv6 cleared", got.IPv4, got.IPv6)
		}
		mustServerUnchanged(t, s, got)
	})

	t.Run("Attempts", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")
		next := server.CreatedAt.Add(40 * time.Second)

		got := mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Attempts: ptr(2), NextAttemptAt: &next})
		if got.Attempts != 2 || !got.NextAttemptAt.Equal(next) {
			t.Fatalf("Attempts=%d NextAttemptAt=%v, want 2 at %v", got.Attempts, got.NextAttemptAt, next)
		}
		mustServerUnchanged(t, s, got)

		got = mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerCreating), CloudID: ptr("4711")})
		if got.Attempts != 2 || !got.NextAttemptAt.Equal(next) {
			t.Fatalf("Attempts=%d NextAttemptAt=%v under the same status, want kept", got.Attempts, got.NextAttemptAt)
		}

		got = mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})
		if got.Attempts != 0 || !got.NextAttemptAt.IsZero() {
			t.Fatalf("Attempts=%d NextAttemptAt=%v after a new status, want reset", got.Attempts, got.NextAttemptAt)
		}
		mustServerUnchanged(t, s, got)
	})

	// The worker updates with IfStatus, so a request to delete the server
	// made meanwhile is never overwritten.
	t.Run("ErrIfStatus", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")
		server = mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})

		got, err := s.UpdateServer(ctx, org.ID, server.ID, deploykit.ServerUpdate{
			IfStatus: ptr(deploykit.ServerCreating),
			Status:   ptr(deploykit.ServerStarting),
			CloudID:  ptr("4711"),
		})
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
		if got == nil || got.Status != deploykit.ServerDeleting {
			t.Fatalf("got %+v, want the server's current state", got)
		}
		mustServerUnchanged(t, s, server)
	})

	t.Run("Problem", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")

		problem := deploykit.Errorf(deploykit.EINVALID, "The size {size} has {n, plural, one {# server} other {# servers}} too many.",
			deploykit.Params{"size": deploykit.Verbatim("cx22"), "n": 2})
		problem.Fields = []deploykit.FieldError{{Field: "size", Code: deploykit.FieldInvalid, Text: "Ignored."}}
		got := mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerFailed), Problem: problem})

		found, err := s.FindServerByID(ctx, org.ID, server.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := &deploykit.Error{Code: deploykit.EINVALID, Text: problem.Text, Params: deploykit.Params{"size": deploykit.Verbatim("cx22"), "n": int64(2)}}
		if !reflect.DeepEqual(found.Problem, want) {
			t.Fatalf("Problem=%#v, want %#v", found.Problem, want)
		}
		if msg, want := found.Problem.Message(), "The size cx22 has 2 servers too many."; msg != want {
			t.Fatalf("message=%q, want %q", msg, want)
		}
		if got.Status != deploykit.ServerFailed {
			t.Fatalf("Status=%q, want failed", got.Status)
		}

		got = mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})
		if got.Problem != nil {
			t.Fatalf("Problem=%v, want cleared once not failed", got.Problem)
		}
		mustServerUnchanged(t, s, got)

		got = mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{Problem: problem})
		if got.Problem != nil {
			t.Fatalf("Problem=%v, want none kept on a server that isn't failed", got.Problem)
		}
	})

	t.Run("ErrFailedWithoutProblem", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")

		if _, err := s.UpdateServer(ctx, org.ID, server.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerFailed)}); err == nil {
			t.Fatal("expected error")
		}
		mustServerUnchanged(t, s, server)
	})

	// The problem column's CHECK holds the rule however a row is written.
	t.Run("ErrProblemCheck", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		server := mustServer(t, db, org.ID, conn.ID, "web-1")

		for _, query := range []string{
			`UPDATE servers SET status = 'failed' WHERE id = ?`,
			`UPDATE servers SET problem = '{"code":"invalid","text":"Refused."}' WHERE id = ?`,
			`UPDATE servers SET status = 'failed', problem = 'not json' WHERE id = ?`,
		} {
			if err := execTx(db, query, server.ID.String()); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
				t.Fatalf("%s: err=%v, want a CHECK constraint", query, err)
			}
		}
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerService(db)
		serverB := mustServer(t, db, b.ID, inB.ID, "web-1")

		got, err := s.UpdateServer(ctx, a.ID, serverB.ID, deploykit.ServerUpdate{Status: ptr(deploykit.ServerDeleting)})
		if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("got %+v, %v; want ENOTFOUND", got, err)
		}
		mustServerUnchanged(t, s, serverB)
	})
}

func TestServerService_DeleteServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")

		if err := s.DeleteServer(ctx, org.ID, server.ID, deploykit.ServerCreating); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FindServerByID(ctx, org.ID, server.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find after delete: %v, want ENOTFOUND", err)
		}
		if err := s.DeleteServer(ctx, org.ID, server.ID, deploykit.ServerCreating); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("second delete: %v, want ENOTFOUND", err)
		}
	})

	t.Run("ErrStatusChanged", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		server := mustServer(t, db, org.ID, conn.ID, "web-1")

		if err := s.DeleteServer(ctx, org.ID, server.ID, deploykit.ServerFailed); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("err=%v, want ECONFLICT", err)
		}
		mustServerUnchanged(t, s, server)
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerService(db)
		serverB := mustServer(t, db, b.ID, inB.ID, "web-1")

		if err := s.DeleteServer(ctx, a.ID, serverB.ID, serverB.Status); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("err=%v, want ENOTFOUND", err)
		}
		mustServerUnchanged(t, s, serverB)
	})
}

// A server's connection belongs to its organization, whatever writes the
// row.
func TestServerService_ConnectionOfAnotherOrganization(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
	_, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	server := mustServer(t, db, a.ID, inA.ID, "web-1")

	err := execTx(db, `UPDATE servers SET connection_id = ? WHERE id = ?`, inB.ID.String(), server.ID.String())
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		t.Fatalf("err=%v, want a FOREIGN KEY constraint", err)
	}
}

func mustOrganizationWithConnection(tb testing.TB, db *sqlite.DB, email string) (*deploykit.Organization, *deploykit.Connection) {
	tb.Helper()
	org := MustCreateOrganization(tb, context.Background(), db, email, mustUser(tb, db, email).ID)
	return org, mustConnection(tb, sqlite.NewConnectionService(db, mustSealer(tb, deploykit.NewKey())), org.ID, "hetzner", "Hetzner")
}

func mustServer(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID, connID deploykit.ConnectionID, name string) *deploykit.Server {
	tb.Helper()
	server := &deploykit.Server{ConnectionID: connID, Name: name, Region: "fsn1", Size: "cx22", Status: deploykit.ServerCreating}
	if err := sqlite.NewServerService(db).CreateServer(context.Background(), orgID, server); err != nil {
		tb.Fatal(err)
	}
	return server
}

func mustUpdateServer(tb testing.TB, s *sqlite.ServerService, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) *deploykit.Server {
	tb.Helper()
	server, err := s.UpdateServer(context.Background(), orgID, id, upd)
	if err != nil {
		tb.Fatal(err)
	}
	return server
}

func mustServerUnchanged(tb testing.TB, s *sqlite.ServerService, want *deploykit.Server) {
	tb.Helper()
	found, err := s.FindServerByID(context.Background(), want.OrganizationID, want.ID)
	if err != nil {
		tb.Fatal(err)
	}
	if !reflect.DeepEqual(found, want) {
		tb.Fatalf("stored %+v, want %+v", found, want)
	}
}

func mustServerIDs(tb testing.TB, servers []*deploykit.Server, want ...deploykit.ServerID) {
	tb.Helper()
	var got []string
	for _, s := range servers {
		got = append(got, s.ID.String())
	}
	var w []string
	for _, id := range want {
		w = append(w, id.String())
	}
	if strings.Join(got, ",") != strings.Join(w, ",") {
		tb.Fatalf("servers=%v, want %v", got, w)
	}
}

func ptr[T any](v T) *T { return &v }

func TestServerService_BroughtServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerService(db)
		made := mustServer(t, db, org.ID, conn.ID, "made")
		now := storedNow()

		server := &deploykit.Server{
			Name:               "brought",
			Status:             deploykit.ServerRunning,
			IPv4:               netip.MustParseAddr("203.0.113.7"),
			SSHPort:            22,
			ListenPort:         7443,
			AgentVersion:       "1.2.3",
			FailedAgentVersion: "1.2.4",
			ConnectedAt:        now,
			Via:                deploykit.CarrierSSH,
			Carriers:           []deploykit.CarrierStatus{{Carrier: deploykit.CarrierDirect, Available: true}},
			AgentPins:          []string{"0123456789abcdef"},
			JoinNonce:          []byte("nonce"),
			JoinExpiresAt:      now.Add(time.Hour),
			SSHHostKey:         "ssh-ed25519 AAAA",
		}
		if err := s.CreateServer(ctx, org.ID, server); err != nil {
			t.Fatal(err)
		}
		mustServerUnchanged(t, s, server)

		var connID sql.NullString
		mustQueryRowTx(t, db, `SELECT connection_id FROM servers WHERE id = ?`, []any{server.ID.String()}, &connID)
		if connID.Valid {
			t.Fatalf("connection_id=%q, want NULL", connID.String)
		}

		servers, _, err := s.FindServers(ctx, org.ID, deploykit.ServerFilter{ConnectionID: &conn.ID})
		if err != nil {
			t.Fatal(err)
		}
		mustServerIDs(t, servers, made.ID)
		var none deploykit.ConnectionID
		if servers, n, err := s.FindServers(ctx, org.ID, deploykit.ServerFilter{ConnectionID: &none}); err != nil || n != 0 || len(servers) != 0 {
			t.Fatalf("zero connection: servers=%+v n=%d err=%v, want none", servers, n, err)
		}
	})

	t.Run("ErrAgentKeyTaken", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, _ := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerService(db)
		if err := s.CreateServer(ctx, a.ID, &deploykit.Server{Name: "web-1", Status: deploykit.ServerRunning, AgentKey: "ssh-ed25519 AAAA"}); err != nil {
			t.Fatal(err)
		}

		err := s.CreateServer(ctx, b.ID, &deploykit.Server{Name: "web-1", Status: deploykit.ServerRunning, AgentKey: "ssh-ed25519 AAAA"})
		if deploykit.ErrorCode(err) != deploykit.ECONFLICT || deploykit.ErrorMessage(err) != "Another server's agent has this key." {
			t.Fatalf("err=%v, want ECONFLICT on the agent key", err)
		}
		if n := sqlitetest.MustCountRows(t, db, "servers"); n != 1 {
			t.Fatalf("servers=%d, want 1", n)
		}
	})
}

func TestServerService_UpdateServer_Agent(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
	s := sqlite.NewServerService(db)
	server := mustServer(t, db, org.ID, conn.ID, "web-1")
	connected := server.CreatedAt.Add(time.Minute)

	problem := deploykit.Errorf(deploykit.EINVALID, "Port {port} on {host} is closed.", deploykit.Params{"port": 7443, "host": deploykit.Verbatim("203.0.113.7")})
	got := mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{
		Status:             ptr(deploykit.ServerReady),
		SSHPort:            ptr(2222),
		ListenPort:         ptr(7443),
		AgentVersion:       ptr("1.2.3"),
		FailedAgentVersion: ptr("1.2.4"),
		ConnectedAt:        &connected,
		Via:                ptr(deploykit.CarrierDirect),
		Carriers: &[]deploykit.CarrierStatus{
			{Carrier: deploykit.CarrierDirect, Available: true},
			{Carrier: deploykit.CarrierListen, Problem: problem},
		},
		AgentPins:  &[]string{"0123456789abcdef", "fedcba9876543210"},
		SSHHostKey: ptr("ssh-ed25519 AAAA"),
	})
	if got.Status != deploykit.ServerReady || got.SSHPort != 2222 || got.ListenPort != 7443 || got.AgentVersion != "1.2.3" || got.FailedAgentVersion != "1.2.4" ||
		!got.ConnectedAt.Equal(connected) || got.Via != deploykit.CarrierDirect || len(got.AgentPins) != 2 ||
		got.SSHHostKey != "ssh-ed25519 AAAA" {
		t.Fatalf("got %+v, want every agent field set", got)
	}
	got.Carriers[1].Problem = &deploykit.Error{Code: problem.Code, Text: problem.Text, Params: deploykit.Params{"port": int64(7443), "host": deploykit.Verbatim("203.0.113.7")}}
	mustServerUnchanged(t, s, got)

	var zero time.Time
	got = mustUpdateServer(t, s, org.ID, server.ID, deploykit.ServerUpdate{
		ConnectedAt: &zero,
		Carriers:    &[]deploykit.CarrierStatus{},
		AgentPins:   &[]string{},
		SSHPort:     ptr(0),
	})
	if !got.ConnectedAt.IsZero() || len(got.Carriers) != 0 || len(got.AgentPins) != 0 || got.SSHPort != 0 || got.Via != deploykit.CarrierDirect {
		t.Fatalf("got %+v, want the cleared fields cleared and Via kept", got)
	}
	got.Carriers, got.AgentPins = nil, nil
	mustServerUnchanged(t, s, got)

	if _, err := s.UpdateServer(context.Background(), org.ID, server.ID, deploykit.ServerUpdate{ListenPort: ptr(65536)}); deploykit.ErrorCode(err) != deploykit.EINVALID {
		t.Fatalf("err=%v, want EINVALID", err)
	}
	mustServerUnchanged(t, s, got)
}

func TestServerService_AgentChecks(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
	server := mustServer(t, db, org.ID, conn.ID, "web-1")

	for _, query := range []string{
		`UPDATE servers SET ssh_port = -1 WHERE id = ?`,
		`UPDATE servers SET listen_port = 65536 WHERE id = ?`,
		`UPDATE servers SET via = 'relay' WHERE id = ?`,
		`UPDATE servers SET status = 'gone' WHERE id = ?`,
		`UPDATE servers SET agent_key = '' WHERE id = ?`,
		`UPDATE servers SET carriers = '{}' WHERE id = ?`,
		`UPDATE servers SET join_expires_at = '2026-12-21 10:00:00' WHERE id = ?`,
	} {
		if err := execTx(db, query, server.ID.String()); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Fatalf("%s: err=%v, want a CHECK constraint", query, err)
		}
	}
}

func TestServerAgentService_FindAgentServer(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	_, _ = mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	serverB := mustServer(t, db, b.ID, inB.ID, "web-1")
	s := sqlite.NewServerAgentService(db)

	got, err := s.FindAgentServer(ctx, serverB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, serverB) {
		t.Fatalf("got %+v, want %+v", got, serverB)
	}
	for _, id := range []deploykit.ServerID{{}, deploykit.NewID[deploykit.Server](&deploykit.IDGenerator{}, time.Now())} {
		if got, err := s.FindAgentServer(ctx, id); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("%q: got %+v, %v; want ENOTFOUND", id, got, err)
		}
	}
}

func TestServerAgentService_FindAgentServers(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	s := sqlite.NewServerAgentService(db)
	now := storedNow()

	enrolled := mustBroughtServer(t, db, a.ID, "enrolled", []byte("a"), now.Add(time.Hour))
	mustEnrollAgent(t, s, a.ID, enrolled.ID, []byte("a"), "ssh-ed25519 A", now)
	joining := mustBroughtServer(t, db, b.ID, "joining", []byte("b"), now.Add(time.Hour))
	mustBroughtServer(t, db, a.ID, "expired", []byte("c"), now)
	mustServer(t, db, b.ID, inB.ID, "made")

	servers, err := s.FindAgentServers(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	mustServerIDs(t, servers, enrolled.ID, joining.ID)
	if servers[0].AgentKey != "ssh-ed25519 A" || servers[1].OrganizationID != b.ID {
		t.Fatalf("servers=%+v, want each with its agent key and organization", servers)
	}
}

func TestServerAgentService_EnrollAgent(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		server := mustBroughtServer(t, db, org.ID, "web-1", []byte("nonce"), now.Add(time.Hour))

		got := mustEnrollAgent(t, s, org.ID, server.ID, []byte("nonce"), "ssh-ed25519 AAAA", now)
		if got.AgentKey != "ssh-ed25519 AAAA" || got.JoinNonce != nil || !got.JoinExpiresAt.IsZero() {
			t.Fatalf("got %+v, want the key pinned and the join spent", got)
		}
		mustServerUnchanged(t, sqlite.NewServerService(db), got)
	})

	t.Run("ErrRefused", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		joining := mustBroughtServer(t, db, org.ID, "joining", []byte("nonce"), now.Add(time.Hour))
		expired := mustBroughtServer(t, db, org.ID, "expired", []byte("nonce"), now)
		enrolled := mustBroughtServer(t, db, org.ID, "enrolled", []byte("nonce"), now.Add(time.Hour))
		enrolled = mustEnrollAgent(t, s, org.ID, enrolled.ID, []byte("nonce"), "ssh-ed25519 A", now)

		for _, tt := range []struct {
			name   string
			server *deploykit.Server
			nonce  []byte
			key    string
			want   string
		}{
			{"WrongNonce", joining, []byte("other"), "ssh-ed25519 B", "This join token is no longer valid."},
			{"NoNonce", joining, nil, "ssh-ed25519 B", "This join token is no longer valid."},
			{"Expired", expired, []byte("nonce"), "ssh-ed25519 B", "This join token has expired."},
			{"ExpiredWithAnotherNonce", expired, []byte("other"), "ssh-ed25519 B", "This join token is no longer valid."},
			{"Enrolled", enrolled, []byte("nonce"), "ssh-ed25519 B", "This join token is no longer valid."},
			{"KeyTaken", joining, []byte("nonce"), "ssh-ed25519 A", "Another server's agent has this key."},
		} {
			got, err := s.EnrollAgent(ctx, org.ID, tt.server.ID, tt.nonce, tt.key, now)
			if deploykit.ErrorCode(err) != deploykit.ECONFLICT || deploykit.ErrorMessage(err) != tt.want || got != nil {
				t.Fatalf("%s: got %+v, %v; want ECONFLICT, %s", tt.name, got, err, tt.want)
			}
			mustServerUnchanged(t, sqlite.NewServerService(db), tt.server)
		}
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, _ := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		serverB := mustBroughtServer(t, db, b.ID, "web-1", []byte("nonce"), now.Add(time.Hour))

		for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
			if got, err := s.EnrollAgent(ctx, orgID, serverB.ID, []byte("nonce"), "ssh-ed25519 AAAA", now); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
				t.Fatalf("org %q: got %+v, %v; want ENOTFOUND", orgID, got, err)
			}
		}
		mustServerUnchanged(t, sqlite.NewServerService(db), serverB)
	})

	t.Run("Race", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		server := mustBroughtServer(t, db, org.ID, "web-1", []byte("nonce"), now.Add(time.Hour))

		const n = 16
		var wg sync.WaitGroup
		var mu sync.Mutex
		var won []string
		for i := range n {
			wg.Go(func() {
				key := fmt.Sprintf("ssh-ed25519 %d", i)
				_, err := s.EnrollAgent(ctx, org.ID, server.ID, []byte("nonce"), key, now)
				switch deploykit.ErrorCode(err) {
				case "":
					mu.Lock()
					won = append(won, key)
					mu.Unlock()
				case deploykit.ECONFLICT:
				default:
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if len(won) != 1 {
			t.Fatalf("won=%q, want exactly one", won)
		}
		got, err := s.FindAgentServer(ctx, server.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.AgentKey != won[0] {
			t.Fatalf("AgentKey=%q, want the winner's %q", got.AgentKey, won[0])
		}
	})
}

func TestServerAgentService_ReissueJoin(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		server := mustBroughtServer(t, db, org.ID, "web-1", []byte("old"), now.Add(time.Hour))
		mustEnrollAgent(t, s, org.ID, server.ID, []byte("old"), "ssh-ed25519 OLD", now)
		if err := sqlite.NewServerAppService(db, nil).RecordBaseline(ctx, org.ID, server.ID, []*deploykit.BaselineReport{{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineOK}}); err != nil {
			t.Fatal(err)
		}
		if _, err := sqlite.NewServerAppService(db, nil).RecordNetwork(ctx, org.ID, server.ID, &deploykit.NetworkReport{Key: "old"}); err != nil {
			t.Fatal(err)
		}

		got, err := s.ReissueJoin(ctx, org.ID, server.ID, []byte("new"), now.Add(2*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if got.Network != nil || got.NetworkAddress != server.NetworkAddress {
			t.Errorf("network=%+v at %s, want the old machine's key forgotten and the address %s kept", got.Network, got.NetworkAddress, server.NetworkAddress)
		}
		if got.Baseline != nil {
			t.Errorf("baseline=%+v, want what the old machine reported forgotten", got.Baseline)
		}
		if got.AgentKey != "" || string(got.JoinNonce) != "new" || !got.JoinExpiresAt.Equal(now.Add(2*time.Hour)) {
			t.Fatalf("got %+v, want the old agent forgotten and a new join", got)
		}
		mustServerUnchanged(t, sqlite.NewServerService(db), got)

		if _, err := s.EnrollAgent(ctx, org.ID, server.ID, []byte("old"), "ssh-ed25519 OLD", now); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("old nonce: err=%v, want ECONFLICT", err)
		}
		mustServerUnchanged(t, sqlite.NewServerService(db), got)
		if got := mustEnrollAgent(t, s, org.ID, server.ID, []byte("new"), "ssh-ed25519 NEW", now); got.AgentKey != "ssh-ed25519 NEW" {
			t.Fatalf("AgentKey=%q, want the new agent's", got.AgentKey)
		}
	})

	t.Run("BeforeEnrollment", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		server := mustBroughtServer(t, db, org.ID, "web-1", []byte("old"), now.Add(time.Hour))

		got, err := s.ReissueJoin(ctx, org.ID, server.ID, []byte("new"), now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.EnrollAgent(ctx, org.ID, server.ID, []byte("old"), "ssh-ed25519 OLD", now); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("old nonce: err=%v, want ECONFLICT", err)
		}
		mustServerUnchanged(t, sqlite.NewServerService(db), got)
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, _ := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewServerAgentService(db)
		now := storedNow()
		serverB := mustBroughtServer(t, db, b.ID, "web-1", []byte("nonce"), now.Add(time.Hour))
		serverB = mustEnrollAgent(t, s, b.ID, serverB.ID, []byte("nonce"), "ssh-ed25519 AAAA", now)

		for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
			if got, err := s.ReissueJoin(ctx, orgID, serverB.ID, []byte("new"), now.Add(time.Hour)); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
				t.Fatalf("org %q: got %+v, %v; want ENOTFOUND", orgID, got, err)
			}
		}
		mustServerUnchanged(t, sqlite.NewServerService(db), serverB)
	})
}

func storedNow() time.Time {
	return time.Now().UTC().Truncate(time.Millisecond)
}

func mustBroughtServer(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID, name string, nonce []byte, expires time.Time) *deploykit.Server {
	tb.Helper()
	server := &deploykit.Server{Name: name, Status: deploykit.ServerRunning, JoinNonce: nonce, JoinExpiresAt: expires}
	if err := sqlite.NewServerService(db).CreateServer(context.Background(), orgID, server); err != nil {
		tb.Fatal(err)
	}
	return server
}

func mustEnrollAgent(tb testing.TB, s *sqlite.ServerAgentService, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, key string, now time.Time) *deploykit.Server {
	tb.Helper()
	server, err := s.EnrollAgent(context.Background(), orgID, id, nonce, key, now)
	if err != nil {
		tb.Fatal(err)
	}
	return server
}

func mustQueryRowTx(tb testing.TB, db *sqlite.DB, query string, args []any, dest ...any) {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	mustQueryRow(tb, tx, query, args, dest...)
}
