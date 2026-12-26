package deploykit_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/mock"
)

func TestClouds_Connect(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		orgID := newOrgID()
		var verified deploykit.Credentials
		var created *deploykit.Connection
		var createdCreds deploykit.Credentials
		cloud := &mock.ServerCloud{VerifyFn: func(ctx context.Context) error { return nil }}
		connections := &mock.ConnectionService{
			CreateConnectionFn: func(ctx context.Context, gotOrg deploykit.OrganizationID, conn *deploykit.Connection, creds deploykit.Credentials) error {
				if gotOrg != orgID {
					t.Fatalf("orgID=%v, want %v", gotOrg, orgID)
				}
				created, createdCreds = conn, creds
				return nil
			},
		}
		provider := testProvider(cloud)
		connect := provider.ConnectFn
		provider.ConnectFn = func(creds deploykit.Credentials) deploykit.Cloud {
			verified = creds
			return connect(creds)
		}
		c := deploykit.NewClouds(deploykit.NewProviders(provider), connections, nil, nil, nil)

		conn := &deploykit.Connection{Provider: "test", Name: "  Client A  "}
		if err := c.Connect(context.Background(), orgID, conn, testCreds()); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(verified, testCreds()) {
			t.Fatalf("verified creds=%v, want %v", verified, testCreds())
		}
		if created != conn {
			t.Fatal("connection not stored")
		}
		if got, want := created.Name, "Client A"; got != want {
			t.Fatalf("Name=%q, want %q", got, want)
		}
		if !maps.Equal(createdCreds, testCreds()) {
			t.Fatalf("stored creds=%v, want %v", createdCreds, testCreds())
		}
	})

	t.Run("ErrAll", func(t *testing.T) {
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(&mock.ServerCloud{})), &mock.ConnectionService{}, nil, nil, nil)
		err := c.Connect(context.Background(), newOrgID(), &deploykit.Connection{Provider: "test", Name: "  "}, deploykit.Credentials{"token": "", "region": "x"})
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."},
			fieldWant{Field: "credentials.token", Code: deploykit.FieldRequired, Message: "Enter a value."},
			fieldWant{Field: "credentials", Code: deploykit.FieldInvalid, Message: "Send only the credentials this provider asks for."},
		)
	})

	t.Run("ErrUnknownProvider", func(t *testing.T) {
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(&mock.ServerCloud{})), &mock.ConnectionService{}, nil, nil, nil)
		err := c.Connect(context.Background(), newOrgID(), &deploykit.Connection{Provider: "nope", Name: ""}, testCreds())
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."},
			fieldWant{Field: "provider", Code: deploykit.FieldInvalid, Message: "Choose a provider this install can connect to."},
		)
	})

	t.Run("ErrProviderRequired", func(t *testing.T) {
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(&mock.ServerCloud{})), &mock.ConnectionService{}, nil, nil, nil)
		err := c.Connect(context.Background(), newOrgID(), &deploykit.Connection{Name: "Client A"}, testCreds())
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "provider", Code: deploykit.FieldRequired, Message: "Choose a provider."},
		)
	})

	t.Run("ErrVerify", func(t *testing.T) {
		cloud := &mock.ServerCloud{VerifyFn: func(ctx context.Context) error {
			return deploykit.Errorf(deploykit.EINVALID, "The provider refused these credentials.")
		}}
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(cloud)), &mock.ConnectionService{}, nil, nil, nil)
		err := c.Connect(context.Background(), newOrgID(), &deploykit.Connection{Provider: "test", Name: "Client A"}, testCreds())
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
		if got, want := deploykit.ErrorMessage(err), "The provider refused these credentials."; got != want {
			t.Fatalf("message=%q, want %q", got, want)
		}
	})
}

func TestClouds_UpdateConnection(t *testing.T) {
	t.Parallel()

	t.Run("OKName", func(t *testing.T) {
		orgID, conn := newOrgID(), newTestConnection()
		name := "Client B"
		connections := &mock.ConnectionService{
			UpdateConnectionFn: func(ctx context.Context, gotOrg deploykit.OrganizationID, id deploykit.ConnectionID, upd deploykit.ConnectionUpdate) (*deploykit.Connection, error) {
				if gotOrg != orgID || id != conn.ID {
					t.Fatalf("UpdateConnection(%v, %v), want (%v, %v)", gotOrg, id, orgID, conn.ID)
				}
				if upd.Name == nil || *upd.Name != name || upd.Credentials != nil {
					t.Fatalf("upd=%+v", upd)
				}
				return conn, nil
			},
		}
		provider := &mock.Provider{InfoFn: testInfo}
		c := deploykit.NewClouds(deploykit.NewProviders(provider), connections, nil, nil, nil)
		if _, err := c.UpdateConnection(context.Background(), orgID, conn.ID, deploykit.ConnectionUpdate{Name: &name}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("OKCredentials", func(t *testing.T) {
		conn := newTestConnection()
		made := newTestServer(conn, deploykit.ServerRunning)
		made.CloudID = "42"
		unmade := newTestServer(conn, deploykit.ServerCreating)
		var found []deploykit.ServerID
		var updated bool
		cloud := &mock.ServerCloud{
			VerifyFn: func(ctx context.Context) error { return nil },
			FindServerFn: func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				found = append(found, id)
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			},
		}
		connections := findingConnection(conn)
		connections.UpdateConnectionFn = func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID, upd deploykit.ConnectionUpdate) (*deploykit.Connection, error) {
			if !maps.Equal(upd.Credentials, deploykit.Credentials{"token": "new"}) {
				t.Fatalf("Credentials=%v", upd.Credentials)
			}
			updated = true
			return conn, nil
		}
		servers := &mock.ServerService{
			FindServersFn: func(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
				if orgID != conn.OrganizationID || filter.ConnectionID == nil || *filter.ConnectionID != conn.ID {
					t.Fatalf("FindServers(%v, %+v)", orgID, filter)
				}
				return []*deploykit.Server{made, unmade}, 2, nil
			},
		}
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(cloud)), connections, servers, nil, nil)

		_, err := c.UpdateConnection(context.Background(), conn.OrganizationID, conn.ID, deploykit.ConnectionUpdate{Credentials: deploykit.Credentials{"token": "new"}})
		if err != nil {
			t.Fatal(err)
		}
		if !updated {
			t.Fatal("connection not updated")
		}
		if want := []deploykit.ServerID{made.ID}; !slices.Equal(found, want) {
			t.Fatalf("found=%v, want %v", found, want)
		}
	})

	t.Run("ErrCredentials", func(t *testing.T) {
		conn := newTestConnection()
		provider := &mock.Provider{InfoFn: testInfo}
		c := deploykit.NewClouds(deploykit.NewProviders(provider), findingConnection(conn), nil, nil, nil)
		_, err := c.UpdateConnection(context.Background(), conn.OrganizationID, conn.ID, deploykit.ConnectionUpdate{Credentials: deploykit.Credentials{"token": ""}})
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "credentials.token", Code: deploykit.FieldRequired, Message: "Enter a value."},
		)
	})

	t.Run("ErrVerify", func(t *testing.T) {
		conn := newTestConnection()
		cloud := &mock.ServerCloud{VerifyFn: func(ctx context.Context) error {
			return deploykit.Errorf(deploykit.EINVALID, "The provider refused these credentials.")
		}}
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(cloud)), findingConnection(conn), nil, nil, nil)
		_, err := c.UpdateConnection(context.Background(), conn.OrganizationID, conn.ID, deploykit.ConnectionUpdate{Credentials: testCreds()})
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
	})

	// A failed or deleting server may still be billed, and credentials for
	// another account would delete it as though it were gone.
	for _, status := range []deploykit.ServerStatus{deploykit.ServerRunning, deploykit.ServerFailed, deploykit.ServerDeleting} {
		t.Run("ErrServerUnreachable/"+string(status), func(t *testing.T) {
			conn := newTestConnection()
			server := newTestServer(conn, status)
			server.CloudID = "42"
			cloud := &mock.ServerCloud{
				VerifyFn: func(ctx context.Context) error { return nil },
				FindServerFn: func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
					return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
				},
			}
			servers := &mock.ServerService{
				FindServersFn: func(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
					return []*deploykit.Server{server}, 1, nil
				},
			}
			c := deploykit.NewClouds(deploykit.NewProviders(testProvider(cloud)), findingConnection(conn), servers, nil, nil)

			_, err := c.UpdateConnection(context.Background(), conn.OrganizationID, conn.ID, deploykit.ConnectionUpdate{Credentials: testCreds()})
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
			}
			if got, want := deploykit.ErrorMessage(err), "These credentials don't reach the server web-1, made with the ones they replace."; got != want {
				t.Fatalf("message=%q, want %q", got, want)
			}
		})
	}

	t.Run("ErrProviderGone", func(t *testing.T) {
		conn := newTestConnection()
		conn.Provider = "gone"
		c := deploykit.NewClouds(deploykit.NewProviders(&mock.Provider{InfoFn: testInfo}), findingConnection(conn), nil, nil, nil)
		_, err := c.UpdateConnection(context.Background(), conn.OrganizationID, conn.ID, deploykit.ConnectionUpdate{Credentials: testCreds()})
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
		if got, want := deploykit.ErrorMessage(err), "This install can't connect to gone."; got != want {
			t.Fatalf("message=%q, want %q", got, want)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		conn := newTestConnection()
		c := deploykit.NewClouds(deploykit.NewProviders(&mock.Provider{InfoFn: testInfo}), findingConnection(conn), nil, nil, nil)
		_, err := c.UpdateConnection(context.Background(), newOrgID(), conn.ID, deploykit.ConnectionUpdate{Credentials: testCreds()})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestClouds_ServerOptions(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		conn := newTestConnection()
		var connected deploykit.Credentials
		provider := testProvider(optionsCloud())
		connect := provider.ConnectFn
		provider.ConnectFn = func(creds deploykit.Credentials) deploykit.Cloud {
			connected = creds
			return connect(creds)
		}
		c := deploykit.NewClouds(deploykit.NewProviders(provider), findingConnection(conn), nil, nil, nil)

		opts, err := c.ServerOptions(context.Background(), conn.OrganizationID, conn.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := len(opts.Regions), 2; got != want {
			t.Fatalf("len(Regions)=%d, want %d", got, want)
		}
		if !maps.Equal(connected, testCreds()) {
			t.Fatalf("connected with %v, want the stored %v", connected, testCreds())
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		conn := newTestConnection()
		c := deploykit.NewClouds(deploykit.NewProviders(&mock.Provider{InfoFn: testInfo}), findingConnection(conn), nil, nil, nil)
		_, err := c.ServerOptions(context.Background(), newOrgID(), conn.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	t.Run("ErrNoServers", func(t *testing.T) {
		conn := newTestConnection()
		provider := &mock.Provider{InfoFn: func() deploykit.ProviderInfo {
			info := testInfo()
			info.Capabilities = nil
			return info
		}}
		c := deploykit.NewClouds(deploykit.NewProviders(provider), findingConnection(conn), nil, nil, nil)
		_, err := c.ServerOptions(context.Background(), conn.OrganizationID, conn.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
		if got, want := deploykit.ErrorMessage(err), "This connection can't make servers."; got != want {
			t.Fatalf("message=%q, want %q", got, want)
		}
	})
}

func TestClouds_CreateServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			conn := newTestConnection()
			ticks := make(chan struct{}, 10)
			var stored *deploykit.Server
			servers := &mock.ServerService{
				FindServersInProgressFn: func(ctx context.Context) ([]*deploykit.Server, error) {
					ticks <- struct{}{}
					return nil, nil
				},
			}
			agents := &mock.AgentService{
				CreateServerFn: func(ctx context.Context, orgID deploykit.OrganizationID, server *deploykit.Server) error {
					if orgID != conn.OrganizationID {
						t.Fatalf("orgID=%v, want %v", orgID, conn.OrganizationID)
					}
					stored = server
					return nil
				},
			}
			c := deploykit.NewClouds(deploykit.NewProviders(testProvider(optionsCloud())), findingConnection(conn), servers, agents, nil)
			c.PollInterval = time.Hour
			mustOpenClouds(t, c)
			mustReceive(t, ticks, "the first tick")

			server := &deploykit.Server{
				ConnectionID: conn.ID,
				Name:         "  web-1 ",
				Region:       "fsn1",
				Size:         "cx22",
				Status:       deploykit.ServerRunning,
				CloudID:      "42",
				IPv4:         netip.MustParseAddr("192.0.2.1"),
				IPv6:         netip.MustParseAddr("2001:db8::1"),
				SSHPort:      2222,
				ListenPort:   8722,
				Problem:      deploykit.Errorf(deploykit.EINTERNAL, "Internal error."),
			}
			if err := c.CreateServer(context.Background(), conn.OrganizationID, server); err != nil {
				t.Fatal(err)
			}
			if stored != server {
				t.Fatal("server not stored")
			}
			if got, want := stored.Name, "web-1"; got != want {
				t.Fatalf("Name=%q, want %q", got, want)
			}
			if got, want := stored.Status, deploykit.ServerCreating; got != want {
				t.Fatalf("Status=%q, want %q", got, want)
			}
			if stored.CloudID != "" || stored.IPv4.IsValid() || stored.IPv6.IsValid() || stored.Problem != nil {
				t.Fatalf("cloud fields not cleared: CloudID=%q IPv4=%v IPv6=%v Problem=%v", stored.CloudID, stored.IPv4, stored.IPv6, stored.Problem)
			}
			if stored.SSHPort != 22 || stored.ListenPort != 0 {
				t.Fatalf("SSHPort=%d ListenPort=%d, want 22 and 0", stored.SSHPort, stored.ListenPort)
			}
			mustReceive(t, ticks, "a tick woken by the new server")
		})
	})

	t.Run("OKBrought", func(t *testing.T) {
		orgID := newOrgID()
		var stored *deploykit.Server
		agents := &mock.AgentService{
			CreateServerFn: func(ctx context.Context, gotOrg deploykit.OrganizationID, server *deploykit.Server) error {
				if gotOrg != orgID {
					t.Fatalf("orgID=%v, want %v", gotOrg, orgID)
				}
				stored = server
				return nil
			},
		}
		c := deploykit.NewClouds(deploykit.NewProviders(), nil, nil, agents, nil)
		server := &deploykit.Server{
			Name:       " db-1 ",
			Region:     "fsn1",
			Size:       "cx22",
			Status:     deploykit.ServerFailed,
			CloudID:    "42",
			IPv4:       netip.MustParseAddr("192.0.2.1"),
			SSHPort:    2222,
			ListenPort: 8722,
			Problem:    deploykit.Errorf(deploykit.EINTERNAL, "Internal error."),
		}
		if err := c.CreateServer(context.Background(), orgID, server); err != nil {
			t.Fatal(err)
		}
		if stored != server {
			t.Fatal("server not stored")
		}
		if stored.Name != "db-1" || stored.Status != deploykit.ServerRunning {
			t.Fatalf("Name=%q Status=%q, want db-1 running", stored.Name, stored.Status)
		}
		if stored.Region != "" || stored.Size != "" || stored.CloudID != "" || stored.Problem != nil {
			t.Fatalf("provider fields not cleared: %+v", stored)
		}
		if stored.IPv4 != netip.MustParseAddr("192.0.2.1") || stored.SSHPort != 2222 || stored.ListenPort != 8722 {
			t.Fatalf("IPv4=%v SSHPort=%d ListenPort=%d, want as given", stored.IPv4, stored.SSHPort, stored.ListenPort)
		}
	})

	t.Run("ErrBrought", func(t *testing.T) {
		c := deploykit.NewClouds(deploykit.NewProviders(), nil, nil, &mock.AgentService{}, nil)
		err := c.CreateServer(context.Background(), newOrgID(), &deploykit.Server{Name: "Web 1", SSHPort: 70000, ListenPort: -1})
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "name", Code: deploykit.FieldInvalid, Message: "Use lower-case letters, digits and hyphens, starting and ending with a letter or digit."},
			fieldWant{Field: "sshPort", Code: deploykit.FieldInvalid, Message: "Use a port from 1 to 65535."},
			fieldWant{Field: "listenPort", Code: deploykit.FieldInvalid, Message: "Use a port from 1 to 65535."},
		)
	})

	t.Run("ErrAll", func(t *testing.T) {
		c := deploykit.NewClouds(deploykit.NewProviders(&mock.Provider{InfoFn: testInfo}), &mock.ConnectionService{}, &mock.ServerService{}, nil, nil)
		conn := newTestConnection()
		err := c.CreateServer(context.Background(), conn.OrganizationID, &deploykit.Server{ConnectionID: conn.ID, Name: " "})
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "name", Code: deploykit.FieldRequired, Message: "Enter a name."},
			fieldWant{Field: "region", Code: deploykit.FieldRequired, Message: "Choose a region."},
			fieldWant{Field: "size", Code: deploykit.FieldRequired, Message: "Choose a size."},
		)
	})

	t.Run("ErrName", func(t *testing.T) {
		for _, name := range []string{"Web-1", "web_1", "-web", "web-", strings.Repeat("a", 64)} {
			t.Run(name, func(t *testing.T) {
				conn := newTestConnection()
				c := deploykit.NewClouds(deploykit.NewProviders(&mock.Provider{InfoFn: testInfo}), &mock.ConnectionService{}, &mock.ServerService{}, nil, nil)
				err := c.CreateServer(context.Background(), conn.OrganizationID, &deploykit.Server{ConnectionID: conn.ID, Name: name, Region: "fsn1", Size: "cx22"})
				if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
					t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
				}
				fields := deploykit.ErrorFields(err)
				if len(fields) == 0 || fields[0].Field != "name" {
					t.Fatalf("fields=%+v, want an error on name", fields)
				}
			})
		}
	})

	t.Run("ErrRegion", func(t *testing.T) {
		conn := newTestConnection()
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(optionsCloud())), findingConnection(conn), &mock.ServerService{}, nil, nil)
		err := c.CreateServer(context.Background(), conn.OrganizationID, &deploykit.Server{ConnectionID: conn.ID, Name: "web-1", Region: "nyc1", Size: "cx22"})
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "region", Code: deploykit.FieldInvalid, Message: "Choose a region from the list."},
		)
	})

	t.Run("ErrSize", func(t *testing.T) {
		conn := newTestConnection()
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(optionsCloud())), findingConnection(conn), &mock.ServerService{}, nil, nil)
		for _, tt := range []struct{ region, size string }{{"hel1", "cx22"}, {"fsn1", "cx99"}} {
			err := c.CreateServer(context.Background(), conn.OrganizationID, &deploykit.Server{ConnectionID: conn.ID, Name: "web-1", Region: tt.region, Size: tt.size})
			mustFields(t, err, deploykit.EINVALID,
				fieldWant{Field: "size", Code: deploykit.FieldInvalid, Message: "Choose a size offered in this region."},
			)
		}
	})

	t.Run("ErrSoldOut", func(t *testing.T) {
		conn := newTestConnection()
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(optionsCloud())), findingConnection(conn), &mock.ServerService{}, nil, nil)
		err := c.CreateServer(context.Background(), conn.OrganizationID, &deploykit.Server{ConnectionID: conn.ID, Name: "web-1", Region: "fsn1", Size: "cx42"})
		mustFields(t, err, deploykit.EINVALID,
			fieldWant{Field: "size", Code: deploykit.FieldInvalid, Message: "This size is out of stock in this region right now. Choose another."},
		)
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		conn := newTestConnection()
		c := deploykit.NewClouds(deploykit.NewProviders(testProvider(optionsCloud())), findingConnection(conn), &mock.ServerService{}, nil, nil)
		err := c.CreateServer(context.Background(), newOrgID(), &deploykit.Server{ConnectionID: conn.ID, Name: "web-1", Region: "fsn1", Size: "cx22"})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestClouds_DeleteServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			conn := newTestConnection()
			server := newTestServer(conn, deploykit.ServerRunning)
			ticks := make(chan struct{}, 10)
			servers := &mock.ServerService{
				FindServersInProgressFn: func(ctx context.Context) ([]*deploykit.Server, error) {
					ticks <- struct{}{}
					return nil, nil
				},
				UpdateServerFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
					if orgID != conn.OrganizationID || id != server.ID {
						t.Fatalf("UpdateServer(%v, %v), want (%v, %v)", orgID, id, conn.OrganizationID, server.ID)
					}
					if upd.Status == nil || *upd.Status != deploykit.ServerDeleting {
						t.Fatalf("Status=%v, want deleting", upd.Status)
					}
					s := *server
					s.Status = deploykit.ServerDeleting
					return &s, nil
				},
			}
			c := deploykit.NewClouds(deploykit.NewProviders(), &mock.ConnectionService{}, servers, nil, nil)
			c.PollInterval = time.Hour
			mustOpenClouds(t, c)
			mustReceive(t, ticks, "the first tick")

			got, err := c.DeleteServer(context.Background(), conn.OrganizationID, server.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := got.Status, deploykit.ServerDeleting; got != want {
				t.Fatalf("Status=%q, want %q", got, want)
			}
			mustReceive(t, ticks, "a tick woken by the deletion")
		})
	})

	t.Run("ErrRefused", func(t *testing.T) {
		servers := &mock.ServerService{
			UpdateServerFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
				return nil, deploykit.Errorf(deploykit.ECONFLICT, "Remove the server's apps first.")
			},
		}
		c := deploykit.NewClouds(deploykit.NewProviders(), &mock.ConnectionService{}, servers, nil, nil)
		_, err := c.DeleteServer(context.Background(), newOrgID(), newServerID())
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
	})
}

func TestClouds_ForgetServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		conn := newTestConnection()
		server := newTestServer(conn, deploykit.ServerFailed)
		var deleted bool
		servers := &mock.ServerService{
			FindServerByIDFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
				s := *server
				return &s, nil
			},
			DeleteServerFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, status deploykit.ServerStatus) error {
				if orgID != conn.OrganizationID || id != server.ID || status != deploykit.ServerFailed {
					t.Fatalf("DeleteServer(%v, %v, %q), want (%v, %v, failed)", orgID, id, status, conn.OrganizationID, server.ID)
				}
				deleted = true
				return nil
			},
		}
		var disconnected bool
		agents := &mock.AgentService{DisconnectFn: func(orgID deploykit.OrganizationID, id deploykit.ServerID) {
			if !deleted || orgID != conn.OrganizationID || id != server.ID {
				t.Fatalf("Disconnect(%v, %v) with deleted=%v", orgID, id, deleted)
			}
			disconnected = true
		}}
		// No connection service: forgetting never asks the provider.
		c := deploykit.NewClouds(deploykit.NewProviders(), nil, servers, agents, deploykit.NewServerSender(nil, nil))
		if err := c.ForgetServer(context.Background(), conn.OrganizationID, server.ID); err != nil {
			t.Fatal(err)
		}
		if !deleted || !disconnected {
			t.Fatalf("deleted=%v disconnected=%v, want both", deleted, disconnected)
		}
	})

	t.Run("TellsTheOthers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			conn := newTestConnection()
			server := newTestServer(conn, deploykit.ServerFailed)
			servers := &mock.ServerService{
				FindServerByIDFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.Server, error) {
					return server, nil
				},
				DeleteServerFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID, deploykit.ServerStatus) error {
					return nil
				},
			}
			n := newNeighbour(t, conn.OrganizationID)
			c := deploykit.NewClouds(deploykit.NewProviders(), nil, servers, n.agents, n.sender)
			if err := c.ForgetServer(t.Context(), conn.OrganizationID, server.ID); err != nil {
				t.Fatal(err)
			}
			n.mustHaveBeenToldAgain(t)
		})
	})

	t.Run("ErrNotFailed", func(t *testing.T) {
		for _, status := range []deploykit.ServerStatus{deploykit.ServerCreating, deploykit.ServerStarting, deploykit.ServerRunning, deploykit.ServerDeleting} {
			t.Run(string(status), func(t *testing.T) {
				conn := newTestConnection()
				servers := &mock.ServerService{
					FindServerByIDFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
						return newTestServer(conn, status), nil
					},
				}
				c := deploykit.NewClouds(deploykit.NewProviders(), nil, servers, nil, nil)
				err := c.ForgetServer(context.Background(), conn.OrganizationID, newServerID())
				if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
					t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
				}
			})
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		servers := &mock.ServerService{
			FindServerByIDFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			},
		}
		c := deploykit.NewClouds(deploykit.NewProviders(), nil, servers, nil, nil)
		err := c.ForgetServer(context.Background(), newOrgID(), newServerID())
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestClouds_Worker(t *testing.T) {
	t.Parallel()

	t.Run("Creates", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := newTestServer(w.conn, deploykit.ServerCreating)
			s.CreatedAt = w.clock.now()
			s.JoinNonce = []byte("nonce")
			w.servers.put(s)
			w.agents.InstallFn = func(server *deploykit.Server, url string) (*deploykit.AgentInstall, error) {
				if server.ID != s.ID || url != "" {
					t.Errorf("Install(%v, %q), want (%v, \"\")", server.ID, url, s.ID)
				}
				return &deploykit.AgentInstall{CloudInit: "#cloud-config\n", RootKey: "ssh-ed25519 AAAA"}, nil
			}
			var req deploykit.ServerRequest
			var mu sync.Mutex
			var made *deploykit.CloudServer
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				mu.Lock()
				defer mu.Unlock()
				if made == nil {
					return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
				}
				return made, nil
			}
			w.cloud.CreateServerFn = func(ctx context.Context, r deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				mu.Lock()
				defer mu.Unlock()
				req = r
				made = &deploykit.CloudServer{CloudID: "42", IPv4: netip.MustParseAddr("192.0.2.1"), IPv6: netip.MustParseAddr("2001:db8::1")}
				return made, nil
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "started", hasStatus(deploykit.ServerStarting))
			if got.CloudID != "42" || got.IPv4 != netip.MustParseAddr("192.0.2.1") || got.IPv6 != netip.MustParseAddr("2001:db8::1") {
				t.Fatalf("CloudID=%q IPv4=%v IPv6=%v, want the provider's", got.CloudID, got.IPv4, got.IPv6)
			}
			w.close()
			if want := (deploykit.ServerRequest{ID: s.ID, Name: s.Name, Region: s.Region, Size: s.Size, UserData: "#cloud-config\n", RootKey: "ssh-ed25519 AAAA"}); req != want {
				t.Fatalf("request=%+v, want %+v", req, want)
			}
			w.mustLogNothing(t)
		})
	})

	t.Run("CreatesWithoutJoin", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			var userData atomic.Value
			w.cloud.CreateServerFn = func(ctx context.Context, r deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				userData.Store(r.UserData)
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			}
			w.open(t)

			w.servers.waitFor(t, s.ID, "running", hasStatus(deploykit.ServerRunning))
			w.close()
			if got := userData.Load(); got != "" {
				t.Fatalf("UserData=%q, want none", got)
			}
			w.mustLogNothing(t)
		})
	})

	t.Run("ReadyIfConnected", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := newTestServer(w.conn, deploykit.ServerStarting)
			s.ConnectedAt = w.clock.now()
			w.servers.put(s)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			}
			w.open(t)

			w.servers.waitFor(t, s.ID, "ready", hasStatus(deploykit.ServerReady))
			w.close()
			w.mustLogNothing(t)
		})
	})

	t.Run("ReadyIfConnectedMeanwhile", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			w.cloud.CreateServerFn = func(ctx context.Context, r deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				now := w.clock.now()
				if _, err := w.servers.UpdateServer(ctx, s.OrganizationID, s.ID, deploykit.ServerUpdate{ConnectedAt: &now}); err != nil {
					t.Error(err)
				}
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			}
			w.open(t)

			w.servers.waitFor(t, s.ID, "ready", hasStatus(deploykit.ServerReady))
			w.close()
			w.mustLogNothing(t)
		})
	})

	t.Run("RunsWithoutAgent", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerStarting)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			}
			w.open(t)

			w.servers.waitFor(t, s.ID, "running", hasStatus(deploykit.ServerRunning))
			w.clock.add(24 * time.Hour)
			n := w.servers.ticks()
			w.servers.waitTicks(t, n+3)
			w.close()
			if got, _ := w.servers.get(s.ID); got.Status != deploykit.ServerRunning {
				t.Fatalf("Status=%q, want %q", got.Status, deploykit.ServerRunning)
			}
			w.mustLogNothing(t)
		})
	})

	t.Run("ResumesConflict", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			var mu sync.Mutex
			looks := 0
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				mu.Lock()
				defer mu.Unlock()
				if looks++; looks == 1 {
					return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
				}
				return &deploykit.CloudServer{CloudID: "42"}, nil
			}
			w.cloud.CreateServerFn = func(ctx context.Context, r deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ECONFLICT, "Hetzner already has a server made for this one.")
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "started", hasStatus(deploykit.ServerStarting))
			if got.CloudID != "42" {
				t.Fatalf("CloudID=%q, want 42", got.CloudID)
			}
			w.close()
		})
	})

	t.Run("FailsConflict", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			w.cloud.CreateServerFn = func(ctx context.Context, r deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ECONFLICT, "The Hetzner project already has a server with this name.")
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "failed", hasStatus(deploykit.ServerFailed))
			if got.Problem == nil || got.Problem.Code != deploykit.ECONFLICT {
				t.Fatalf("Problem=%v, want the provider's conflict", got.Problem)
			}
			w.close()
		})
	})

	t.Run("ResumesCreated", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "running", hasStatus(deploykit.ServerRunning))
			if got, want := got.CloudID, "42"; got != want {
				t.Fatalf("CloudID=%q, want %q", got, want)
			}
			w.close()
			w.mustLogNothing(t)
		})
	})

	t.Run("Runs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerStarting)
			var running atomic.Bool
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return &deploykit.CloudServer{CloudID: "42", Running: running.Load(), IPv4: netip.MustParseAddr("192.0.2.1")}, nil
			}
			w.open(t)

			w.servers.waitTicks(t, 3)
			if got, _ := w.servers.get(s.ID); got.Status != deploykit.ServerStarting {
				t.Fatalf("Status=%q while not running, want %q", got.Status, deploykit.ServerStarting)
			}
			running.Store(true)
			got := w.servers.waitFor(t, s.ID, "running", hasStatus(deploykit.ServerRunning))
			if got, want := got.IPv4, netip.MustParseAddr("192.0.2.1"); got != want {
				t.Fatalf("IPv4=%v, want %v", got, want)
			}
			w.close()
			w.mustLogNothing(t)
		})
	})

	t.Run("FailsStartTimeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerStarting)
			w.clock.add(w.clouds.StartTimeout + time.Second)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return &deploykit.CloudServer{CloudID: "42"}, nil
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "failed", hasStatus(deploykit.ServerFailed))
			mustProblem(t, got, deploykit.EINTERNAL, "The server didn't start in time.")
		})
	})

	t.Run("FailsGoneAtProvider", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerStarting)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "failed", hasStatus(deploykit.ServerFailed))
			mustProblem(t, got, deploykit.ENOTFOUND, "The server was deleted at the provider.")
		})
	})

	t.Run("FailsRefused", func(t *testing.T) {
		for _, code := range []string{deploykit.EINVALID, deploykit.EFORBIDDEN} {
			t.Run(code, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorker(t)
					s := w.add(deploykit.ServerCreating)
					w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
						return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
					}
					w.cloud.CreateServerFn = func(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
						return nil, deploykit.Errorf(code, "The provider has no more of this size.")
					}
					w.open(t)

					got := w.servers.waitFor(t, s.ID, "failed", hasStatus(deploykit.ServerFailed))
					mustProblem(t, got, code, "The provider has no more of this size.")
				})
			})
		}
	})

	t.Run("RetriesUntilStartTimeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			var creates atomic.Int64
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			w.cloud.CreateServerFn = func(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				creates.Add(1)
				return nil, errors.New("connection reset by peer")
			}
			w.open(t)

			start := w.clock.now()
			got := w.servers.waitFor(t, s.ID, "retried", hasAttempts(1))
			if got.Status != deploykit.ServerCreating || !got.NextAttemptAt.Equal(start.Add(5*time.Second)) {
				t.Fatalf("Status=%q NextAttemptAt=%v, want creating in 5s", got.Status, got.NextAttemptAt)
			}
			ticks := w.servers.ticks()
			w.servers.waitTicks(t, ticks+3)
			if n := creates.Load(); n != 1 {
				t.Fatalf("%d attempts before the next is due, want 1", n)
			}

			w.clock.add(5 * time.Second)
			got = w.servers.waitFor(t, s.ID, "retried again", hasAttempts(2))
			if want := start.Add(5*time.Second + 10*time.Second); !got.NextAttemptAt.Equal(want) {
				t.Fatalf("NextAttemptAt=%v, want %v: the wait doubles", got.NextAttemptAt, want)
			}

			w.clock.add(w.clouds.StartTimeout)
			got = w.servers.waitFor(t, s.ID, "failed", hasStatus(deploykit.ServerFailed))
			mustProblem(t, got, deploykit.EINTERNAL, "The server didn't start in time.")
			if got.Attempts != 0 || !got.NextAttemptAt.IsZero() {
				t.Fatalf("Attempts=%d NextAttemptAt=%v once failed, want reset", got.Attempts, got.NextAttemptAt)
			}
			w.close()
			if !strings.Contains(w.log.String(), "connection reset by peer") {
				t.Fatalf("log=%q, want the transient error", w.log.String())
			}
		})
	})

	t.Run("RetriesAfterProvider", func(t *testing.T) {
		for _, tt := range []struct {
			name       string
			retryAfter time.Duration
			want       time.Duration
		}{
			{"Asked", 40 * time.Second, 40 * time.Second},
			{"Capped", time.Hour, 5 * time.Minute},
		} {
			t.Run(tt.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorker(t)
					s := w.add(deploykit.ServerStarting)
					w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
						return nil, deploykit.TooManyRequests(tt.retryAfter)
					}
					w.open(t)

					got := w.servers.waitFor(t, s.ID, "retried", hasAttempts(1))
					if want := w.clock.now().Add(tt.want); !got.NextAttemptAt.Equal(want) {
						t.Fatalf("NextAttemptAt=%v, want %v", got.NextAttemptAt, want)
					}
					w.close()
				})
			})
		}
	})

	t.Run("DeletesAtOnceWhileWaiting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, errors.New("connection reset by peer")
			}
			var deleted atomic.Bool
			w.cloud.DeleteServerFn = func(ctx context.Context, id deploykit.ServerID) error {
				deleted.Store(true)
				return nil
			}
			w.open(t)
			w.servers.waitFor(t, s.ID, "retried", hasAttempts(1))

			if _, err := w.clouds.DeleteServer(context.Background(), s.OrganizationID, s.ID); err != nil {
				t.Fatal(err)
			}
			w.servers.waitFor(t, s.ID, "forgotten", forgotten)
			if !deleted.Load() {
				t.Fatal("not deleted at the provider")
			}
			w.close()
		})
	})

	t.Run("MaxSteps", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			w.clouds.MaxSteps = 1
			first := w.add(deploykit.ServerCreating)
			second := w.add(deploykit.ServerCreating)
			var running, most atomic.Int64
			release := make(chan struct{})
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				if n := running.Add(1); n > most.Load() {
					most.Store(n)
				}
				defer running.Add(-1)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return &deploykit.CloudServer{CloudID: "42", Running: true}, nil
			}
			w.open(t)

			mustWait(t, "a step", func() bool { return running.Load() > 0 })
			w.servers.waitTicks(t, w.servers.ticks()+3)
			close(release)
			w.servers.waitFor(t, first.ID, "running", hasStatus(deploykit.ServerRunning))
			w.servers.waitFor(t, second.ID, "running", hasStatus(deploykit.ServerRunning))
			w.close()
			if n := most.Load(); n != 1 {
				t.Fatalf("%d steps at once, want 1", n)
			}
		})
	})

	t.Run("Deletes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerDeleting)
			var deleted atomic.Bool
			w.cloud.DeleteServerFn = func(ctx context.Context, id deploykit.ServerID) error {
				if id != s.ID {
					t.Errorf("DeleteServer(%v), want %v", id, s.ID)
				}
				if _, ok := w.servers.get(id); !ok {
					t.Error("row forgotten before the server was deleted at the provider")
				}
				deleted.Store(true)
				return nil
			}
			w.open(t)

			w.servers.waitFor(t, s.ID, "forgotten", forgotten)
			if !deleted.Load() {
				t.Fatal("not deleted at the provider")
			}
			w.close()
			w.mustDisconnected(t, s.ID)
			w.mustLogNothing(t)
		})
	})

	t.Run("DeletingTellsTheOthers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			w.cloud.DeleteServerFn = func(context.Context, deploykit.ServerID) error { return nil }
			n := newNeighbour(t, w.conn.OrganizationID)
			w.clouds = deploykit.NewClouds(deploykit.NewProviders(testProvider(w.cloud)), findingConnection(w.conn), w.servers, n.agents, n.sender)
			s := w.add(deploykit.ServerDeleting)
			w.open(t)

			w.servers.waitFor(t, s.ID, "forgotten", forgotten)
			w.close()
			n.mustHaveBeenToldAgain(t)
		})
	})

	t.Run("DeletesBroughtWithoutAskingTheProvider", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := newTestServer(w.conn, deploykit.ServerDeleting)
			s.ConnectionID, s.Region, s.Size = deploykit.ConnectionID{}, "", ""
			w.servers.put(s)
			w.open(t)

			w.servers.waitFor(t, s.ID, "forgotten", forgotten)
			w.close()
			w.mustDisconnected(t, s.ID)
			w.mustLogNothing(t)
		})
	})

	t.Run("DeletesGoneAtProvider", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerDeleting)
			w.cloud.DeleteServerFn = func(ctx context.Context, id deploykit.ServerID) error {
				return deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			w.open(t)

			w.servers.waitFor(t, s.ID, "forgotten", forgotten)
			w.close()
			w.mustLogNothing(t)
		})
	})

	t.Run("FailsDeleteRefused", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerDeleting)
			w.cloud.DeleteServerFn = func(ctx context.Context, id deploykit.ServerID) error {
				return deploykit.Errorf(deploykit.ECONFLICT, "The server is protected from deletion.")
			}
			w.open(t)

			got := w.servers.waitFor(t, s.ID, "failed", hasStatus(deploykit.ServerFailed))
			mustProblem(t, got, deploykit.ECONFLICT, "The server is protected from deletion.")
		})
	})

	// Deleting has no deadline: giving up would leave a server billing at
	// the provider with no record of it.
	t.Run("RetriesDeletePastStartTimeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerDeleting)
			w.clock.add(w.clouds.StartTimeout + time.Hour)
			var deletes atomic.Int64
			w.cloud.DeleteServerFn = func(ctx context.Context, id deploykit.ServerID) error {
				deletes.Add(1)
				return errors.New("connection reset by peer")
			}
			w.open(t)

			for n := range int64(3) {
				mustWait(t, "another attempt", func() bool { return deletes.Load() > n })
				w.servers.waitFor(t, s.ID, "retried", hasAttempts(int(n)+1))
				w.clock.add(w.clouds.MaxRetryDelay)
			}
			w.close()
			if got, _ := w.servers.get(s.ID); got.Status != deploykit.ServerDeleting {
				t.Fatalf("Status=%q, want %q", got.Status, deploykit.ServerDeleting)
			}
		})
	})

	t.Run("DeletedWhileCreating", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			entered, proceed := make(chan struct{}, 1), make(chan struct{})
			var mu sync.Mutex
			var made *deploykit.CloudServer
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				mu.Lock()
				defer mu.Unlock()
				if made == nil {
					return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
				}
				return made, nil
			}
			w.cloud.CreateServerFn = func(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				signal(entered)
				select {
				case <-proceed:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				mu.Lock()
				defer mu.Unlock()
				made = &deploykit.CloudServer{CloudID: "42"}
				return made, nil
			}
			w.cloud.DeleteServerFn = func(ctx context.Context, id deploykit.ServerID) error {
				mu.Lock()
				defer mu.Unlock()
				if made == nil {
					t.Error("deleted at the provider before it was made there")
				}
				made = nil
				return nil
			}
			w.open(t)

			mustReceive(t, entered, "CreateServer")
			if _, err := w.clouds.DeleteServer(context.Background(), s.OrganizationID, s.ID); err != nil {
				t.Fatal(err)
			}
			close(proceed)
			w.servers.waitFor(t, s.ID, "forgotten", forgotten)
			w.close()
			w.mustLogNothing(t)
		})
	})

	t.Run("OneStepPerServer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			var finds, creates atomic.Int64
			entered, proceed := make(chan struct{}, 1), make(chan struct{})
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				if finds.Add(1) == 1 {
					return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
				}
				return &deploykit.CloudServer{CloudID: "42"}, nil
			}
			w.cloud.CreateServerFn = func(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				creates.Add(1)
				signal(entered)
				select {
				case <-proceed:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return &deploykit.CloudServer{CloudID: "42"}, nil
			}
			w.open(t)

			mustReceive(t, entered, "CreateServer")
			ticks := w.servers.ticks()
			w.servers.waitTicks(t, ticks+5)
			if got := finds.Load(); got != 1 {
				t.Fatalf("FindServer called %d times while CreateServer ran, want 1", got)
			}
			close(proceed)
			w.servers.waitFor(t, s.ID, "started", hasStatus(deploykit.ServerStarting))
			w.close()
			if got := creates.Load(); got != 1 {
				t.Fatalf("CreateServer called %d times, want 1", got)
			}
			w.mustLogNothing(t)
		})
	})

	t.Run("CloseCancelsSteps", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorker(t)
			s := w.add(deploykit.ServerCreating)
			entered := make(chan struct{})
			var returnedWithoutLock bool
			w.cloud.FindServerFn = func(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
			}
			w.cloud.CreateServerFn = func(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
				close(entered)
				<-ctx.Done()
				returnedWithoutLock = true
				return nil, ctx.Err()
			}
			w.open(t)

			mustReceive(t, entered, "CreateServer")
			w.close()
			if !returnedWithoutLock {
				t.Fatal("Close returned before the step it cancelled")
			}
			if got, _ := w.servers.get(s.ID); got.Status != deploykit.ServerCreating {
				t.Fatalf("Status=%q after Close, want %q to resume", got.Status, deploykit.ServerCreating)
			}
			w.mustLogNothing(t)
		})
	})
}

type neighbour struct {
	agents *mock.AgentService
	sender *deploykit.ServerSender
	told   atomic.Int32
}

func newNeighbour(t *testing.T, orgID deploykit.OrganizationID) *neighbour {
	t.Helper()
	n := &neighbour{}
	n.agents = &mock.AgentService{
		AppsFn: func(deploykit.OrganizationID, deploykit.ServerID) deploykit.AppRunner {
			return &mock.AppRunner{ApplyFn: func(context.Context, *deploykit.ServerSpec) error {
				n.told.Add(1)
				return nil
			}}
		},
		WatchBaselineFn: func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ func([]*deploykit.BaselineReport) error) error {
			<-ctx.Done()
			return ctx.Err()
		},
		WatchNetworkFn: func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ func(*deploykit.NetworkReport) error) error {
			<-ctx.Done()
			return ctx.Err()
		},
		DisconnectFn: func(deploykit.OrganizationID, deploykit.ServerID) {},
	}
	n.sender = deploykit.NewServerSender(n.agents, &mock.ServerAppService{
		FindServerSpecFn: func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.ServerSpec, error) {
			return &deploykit.ServerSpec{}, nil
		},
	})
	n.sender.ResendInterval = 1000 * time.Hour
	go n.sender.ServeSession(t.Context(), orgID, newServerID())
	synctest.Wait()
	return n
}

func (n *neighbour) mustHaveBeenToldAgain(t *testing.T) {
	t.Helper()
	synctest.Wait()
	if told := n.told.Load(); told != 2 {
		t.Fatalf("told what to run %d times, want again after the other server was gone", told)
	}
}

type worker struct {
	clouds  *deploykit.Clouds
	cloud   *mock.ServerCloud
	agents  *mock.AgentService
	servers *memServers

	mu           sync.Mutex
	disconnected []deploykit.ServerID
	clock        *testClock
	log          *syncBuffer
	conn         *deploykit.Connection
}

func newWorker(tb testing.TB) *worker {
	tb.Helper()
	w := &worker{
		cloud:   &mock.ServerCloud{},
		servers: newMemServers(),
		clock:   &testClock{t: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)},
		log:     &syncBuffer{},
		conn:    newTestConnection(),
	}
	w.agents = &mock.AgentService{DisconnectFn: func(orgID deploykit.OrganizationID, id deploykit.ServerID) {
		if _, ok := w.servers.get(id); ok {
			tb.Errorf("Disconnect(%v) before its row was deleted", id)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.disconnected = append(w.disconnected, id)
	}}
	w.clouds = deploykit.NewClouds(deploykit.NewProviders(testProvider(w.cloud)), findingConnection(w.conn), w.servers, w.agents, deploykit.NewServerSender(nil, nil))
	w.clouds.PollInterval = time.Millisecond
	w.clouds.Now = w.clock.now
	w.clouds.Logger = slog.New(slog.NewTextHandler(w.log, nil))
	return w
}

func (w *worker) add(status deploykit.ServerStatus) *deploykit.Server {
	s := newTestServer(w.conn, status)
	s.CreatedAt = w.clock.now()
	w.servers.put(s)
	return s
}

// open starts the worker once the test has set the cloud's functions,
// and closes it when the test ends.
func (w *worker) open(tb testing.TB) {
	tb.Helper()
	mustOpenClouds(tb, w.clouds)
}

func (w *worker) close() {
	synctest.Wait()
	w.clouds.Close()
}

func (w *worker) mustDisconnected(tb testing.TB, id deploykit.ServerID) {
	tb.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.disconnected, []deploykit.ServerID{id}) {
		tb.Fatalf("disconnected=%v, want %v", w.disconnected, id)
	}
}

func (w *worker) mustLogNothing(tb testing.TB) {
	tb.Helper()
	if s := w.log.String(); s != "" {
		tb.Fatalf("logged:\n%s", s)
	}
}

// memServers is a ServerService in memory, with the IfStatus rule
// storage keeps. Methods the worker never calls panic.
type memServers struct {
	mock.ServerService

	mu      sync.Mutex
	servers map[deploykit.ServerID]*deploykit.Server
	nTicks  int
	changed chan struct{} // closed and replaced on every change and tick
}

func newMemServers() *memServers {
	return &memServers{servers: map[deploykit.ServerID]*deploykit.Server{}, changed: make(chan struct{})}
}

func (m *memServers) FindServerByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.servers[id]
	if !ok || s.OrganizationID != orgID {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
	}
	c := *s
	return &c, nil
}

func (m *memServers) FindServersInProgress(ctx context.Context) ([]*deploykit.Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []*deploykit.Server
	for _, s := range m.servers {
		if s.Status.InProgress() {
			c := *s
			list = append(list, &c)
		}
	}
	slices.SortFunc(list, func(a, b *deploykit.Server) int { return a.CreatedAt.Compare(b.CreatedAt) })
	m.nTicks++
	m.notify()
	return list, nil
}

func (m *memServers) UpdateServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.servers[id]
	if !ok || s.OrganizationID != orgID {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
	}
	if upd.IfStatus != nil && *upd.IfStatus != s.Status {
		c := *s
		return &c, deploykit.Errorf(deploykit.ECONFLICT, "The server changed.")
	}
	if upd.Status != nil && *upd.Status != s.Status {
		s.Status = *upd.Status
		s.Attempts, s.NextAttemptAt = 0, time.Time{}
	}
	if upd.Attempts != nil {
		s.Attempts = *upd.Attempts
	}
	if upd.NextAttemptAt != nil {
		s.NextAttemptAt = *upd.NextAttemptAt
	}
	if upd.CloudID != nil {
		s.CloudID = *upd.CloudID
	}
	if upd.IPv4 != nil {
		s.IPv4 = *upd.IPv4
	}
	if upd.IPv6 != nil {
		s.IPv6 = *upd.IPv6
	}
	if upd.ConnectedAt != nil {
		s.ConnectedAt = *upd.ConnectedAt
	}
	s.Problem = nil
	if s.Status == deploykit.ServerFailed {
		s.Problem = upd.Problem
	}
	m.notify()
	c := *s
	return &c, nil
}

func (m *memServers) DeleteServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, status deploykit.ServerStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.servers[id]
	if !ok || s.OrganizationID != orgID {
		return deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
	}
	if s.Status != status {
		return deploykit.Errorf(deploykit.ECONFLICT, "The server changed.")
	}
	delete(m.servers, id)
	m.notify()
	return nil
}

func (m *memServers) put(s *deploykit.Server) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *s
	m.servers[s.ID] = &c
	m.notify()
}

func (m *memServers) get(id deploykit.ServerID) (*deploykit.Server, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.servers[id]
	if !ok {
		return nil, false
	}
	c := *s
	return &c, true
}

func (m *memServers) ticks() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.nTicks
}

func (m *memServers) notify() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// wait waits until cond, called with m locked, is true.
func (m *memServers) wait(tb testing.TB, what string, cond func() bool) {
	tb.Helper()
	deadline := time.After(5 * time.Second)
	for {
		m.mu.Lock()
		ok, changed := cond(), m.changed
		m.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			tb.Fatalf("timed out waiting for %s", what)
		}
	}
}

// waitFor waits until cond holds for the server with id, given nil once
// it is forgotten, and returns it.
func (m *memServers) waitFor(tb testing.TB, id deploykit.ServerID, what string, cond func(*deploykit.Server) bool) *deploykit.Server {
	tb.Helper()
	var got *deploykit.Server
	m.wait(tb, "the server to be "+what, func() bool {
		got = nil
		if s, ok := m.servers[id]; ok {
			c := *s
			got = &c
		}
		return cond(got)
	})
	return got
}

func (m *memServers) waitTicks(tb testing.TB, n int) {
	tb.Helper()
	m.wait(tb, "ticks", func() bool { return m.nTicks >= n })
}

func hasStatus(status deploykit.ServerStatus) func(*deploykit.Server) bool {
	return func(s *deploykit.Server) bool { return s != nil && s.Status == status }
}

func forgotten(s *deploykit.Server) bool { return s == nil }

func hasAttempts(n int) func(*deploykit.Server) bool {
	return func(s *deploykit.Server) bool { return s != nil && s.Attempts == n }
}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func testInfo() deploykit.ProviderInfo {
	return deploykit.ProviderInfo{
		Name:         "test",
		Title:        "Test",
		Capabilities: []deploykit.Capability{deploykit.CapabilityServers},
		Fields:       []deploykit.CredentialField{{Key: "token", Secret: true}},
	}
}

func testCreds() deploykit.Credentials {
	return deploykit.Credentials{"token": "secret"}
}

func testProvider(cloud *mock.ServerCloud) *mock.Provider {
	return &mock.Provider{
		InfoFn:    testInfo,
		ConnectFn: func(creds deploykit.Credentials) deploykit.Cloud { return cloud },
	}
}

func optionsCloud() *mock.ServerCloud {
	return &mock.ServerCloud{
		ServerOptionsFn: func(ctx context.Context) (*deploykit.ServerOptions, error) {
			return &deploykit.ServerOptions{
				Regions: []deploykit.Region{{ID: "fsn1", Name: "Falkenstein"}, {ID: "hel1", Name: "Helsinki"}},
				Sizes: []deploykit.Size{
					{ID: "cx22", Regions: []deploykit.SizeRegion{{Region: "fsn1"}}},
					{ID: "cx32", Regions: []deploykit.SizeRegion{{Region: "fsn1"}, {Region: "hel1"}}},
					{ID: "cx42", Regions: []deploykit.SizeRegion{{Region: "fsn1", SoldOut: true}}},
				},
			}, nil
		},
	}
}

func findingConnection(conn *deploykit.Connection) *mock.ConnectionService {
	return &mock.ConnectionService{
		FindConnectionByIDFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (*deploykit.Connection, error) {
			if orgID != conn.OrganizationID || id != conn.ID {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Connection not found.")
			}
			c := *conn
			return &c, nil
		},
		FindConnectionCredentialsFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (deploykit.Credentials, error) {
			if orgID != conn.OrganizationID || id != conn.ID {
				return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Connection not found.")
			}
			return testCreds(), nil
		},
	}
}

var testIDs = &deploykit.IDGenerator{}

func newOrgID() deploykit.OrganizationID {
	return deploykit.NewID[deploykit.Organization](testIDs, time.Now())
}

func newServerID() deploykit.ServerID {
	return deploykit.NewID[deploykit.Server](testIDs, time.Now())
}

func newTestConnection() *deploykit.Connection {
	return &deploykit.Connection{
		ID:             deploykit.NewID[deploykit.Connection](testIDs, time.Now()),
		OrganizationID: newOrgID(),
		Provider:       "test",
		Name:           "Client A",
	}
}

func newTestServer(conn *deploykit.Connection, status deploykit.ServerStatus) *deploykit.Server {
	return &deploykit.Server{
		ID:             newServerID(),
		OrganizationID: conn.OrganizationID,
		ConnectionID:   conn.ID,
		Name:           "web-1",
		Region:         "fsn1",
		Size:           "cx22",
		Status:         status,
	}
}

func mustOpenClouds(tb testing.TB, c *deploykit.Clouds) {
	tb.Helper()
	if err := c.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { c.Close() })
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func mustReceive(tb testing.TB, ch <-chan struct{}, what string) {
	tb.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		tb.Fatalf("timed out waiting for %s", what)
	}
}

// mustWait polls cond, for what the worker does outside storage.
func mustWait(tb testing.TB, what string, cond func() bool) {
	tb.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			tb.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func mustProblem(tb testing.TB, s *deploykit.Server, code, message string) {
	tb.Helper()
	if s.Problem == nil {
		tb.Fatal("Problem=nil")
	}
	if s.Problem.Code != code || s.Problem.Message() != message {
		tb.Fatalf("Problem=%q %q, want %q %q", s.Problem.Code, s.Problem.Message(), code, message)
	}
}
