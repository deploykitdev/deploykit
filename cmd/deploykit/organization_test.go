package main

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

const password = "correct horse battery staple"

func TestOrganizationRoutes_Access(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, multipassEnv(mustFakeMultipass(t)), "--catalog-url", mustCatalogURL(t, "../../catalog/testdata"))
	outsider := mustLogIn(t, o.url, "eve@example.com", password)
	member := mustLogIn(t, o.url, "cy@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()
	admin := base + "/members/" + o.admin.ID.String()

	owner := mustLogIn(t, o.url, "jo@example.com", password)
	mustDo(t, owner, http.MethodPost, base+"/connections", `{"provider":"multipass","name":"Laptop"}`)
	conn := mustConnection(t, o, "Laptop")
	connection := base + "/connections/" + conn.ID.String()
	var created serverBody
	mustDecode(t, mustDo(t, owner, http.MethodPost, base+"/servers", `{"connectionId":"`+conn.ID.String()+`","name":"web-1","region":"local","size":"small"}`), &created)
	server := base + "/servers/" + created.ID.String()
	install := `{"serverId":"` + created.ID.String() + `","template":"uptime-kuma","name":"Status","domains":[{"name":"web","host":"10.0.0.5","hostPort":3001}]}`
	var installed appBody
	mustDecode(t, mustDo(t, owner, http.MethodPost, base+"/apps", install), &installed)
	app := base + "/apps/" + installed.ID.String()
	newServer := `{"connectionId":"` + conn.ID.String() + `","name":"web-2","region":"local","size":"small"}`

	for _, tt := range []struct {
		method, url, body string
		forbidden         string
	}{
		{http.MethodGet, base, "", ""},
		{http.MethodPatch, base, `{"name":"Taken"}`, "Only owners and admins can change the organization."},
		{http.MethodGet, base + "/members", "", ""},
		{http.MethodPatch, admin, `{"role":"member"}`, "You can't change this member."},
		{http.MethodDelete, admin, "", "You can't remove this member."},
		{http.MethodGet, base + "/connections", "", ""},
		{http.MethodPost, base + "/connections", `{"provider":"multipass","name":"Other"}`, "Only owners and admins can change connections."},
		{http.MethodGet, connection, "", ""},
		{http.MethodPatch, connection, `{"name":"Taken"}`, "Only owners and admins can change connections."},
		{http.MethodDelete, connection, "", "Only owners and admins can change connections."},
		{http.MethodGet, connection + "/server-options", "", "Only owners and admins can make and delete servers."},
		{http.MethodGet, base + "/servers", "", ""},
		{http.MethodPost, base + "/servers", newServer, "Only owners and admins can make and delete servers."},
		{http.MethodGet, server, "", ""},
		{http.MethodPatch, server, `{"securityUpdates":false}`, "Only owners and admins can change a server's settings."},
		{http.MethodDelete, server, "", "Only owners and admins can make and delete servers."},
		{http.MethodPost, server + "/forget", "", "Only owners and admins can make and delete servers."},
		{http.MethodPost, server + "/join", "", "Only owners and admins can install and upgrade agents."},
		{http.MethodPost, server + "/upgrade", "", "Only owners and admins can install and upgrade agents."},
		{http.MethodGet, server + "/agent", "", ""},
		{http.MethodGet, server + "/metrics", "", ""},
		{http.MethodGet, server + "/metrics?from=2026-12-22T09:30:00Z", "", ""},
		{http.MethodGet, server + "/upkeep", "", ""},
		{http.MethodPost, server + "/updates", "", "Only owners and admins can update and reboot servers."},
		{http.MethodPost, server + "/reboot", "", "Only owners and admins can update and reboot servers."},
		{http.MethodGet, server + "/jobs", "", ""},
		{http.MethodGet, base + "/jobs/job_01m9v8b92xe71atb8rm422yxhq", "", ""},
		{http.MethodGet, base + "/apps", "", ""},
		{http.MethodPost, base + "/apps", install, ""},
		{http.MethodGet, app, "", ""},
		{http.MethodPatch, app, `{"name":"Taken"}`, ""},
		{http.MethodDelete, app, "", "Only owners and admins can remove apps."},
		{http.MethodPost, app + "/forget", "", "Only owners and admins can remove apps."},
		{http.MethodGet, app + "/settings", "", ""},
		{http.MethodGet, app + "/first-steps", "", ""},
		{http.MethodGet, app + "/logs", "", ""},
		{http.MethodGet, app + "/deployments", "", ""},
		{http.MethodPost, app + "/deployments", `{"after":"` + installed.DeploymentID.String() + `"}`, ""},
		{http.MethodGet, app + "/deployments/" + installed.DeploymentID.String(), "", ""},
	} {
		t.Run(tt.method+" "+tt.url[len(o.url):], func(t *testing.T) {
			mustError(t, mustDo(t, newClient(t), tt.method, tt.url, tt.body), http.StatusUnauthorized, "You must be logged in.")
			mustError(t, mustDo(t, outsider, tt.method, tt.url, tt.body), http.StatusNotFound, "Organization not found.")
			if tt.forbidden != "" {
				mustError(t, mustDo(t, member, tt.method, tt.url, tt.body), http.StatusForbidden, tt.forbidden)
			}
		})
	}

	t.Run("Unchanged", func(t *testing.T) {
		org, err := sqlite.NewOrganizationService(o.db).FindOrganizationByID(context.Background(), o.org.ID)
		if err != nil {
			t.Fatal(err)
		}
		if org.Name != "Acme" {
			t.Fatalf("name=%q, want Acme", org.Name)
		}
		mustMemberRole(t, o, o.admin.ID, deploykit.RoleAdmin)
		if c := mustConnection(t, o, "Laptop"); c.ID != conn.ID {
			t.Fatalf("connection=%+v", c)
		}
		servers, _, err := sqlite.NewServerService(o.db).FindServers(context.Background(), o.org.ID, deploykit.ServerFilter{})
		if err != nil || len(servers) != 1 || servers[0].Status == deploykit.ServerDeleting {
			t.Fatalf("servers=%v, %v", servers, err)
		}
		apps, _, err := sqlite.NewAppService(o.db, nil).FindApps(context.Background(), o.org.ID, deploykit.AppFilter{})
		if err != nil || len(apps) != 1 || apps[0].Name != "Status" || apps[0].Want != deploykit.WantRunning || apps[0].DeploymentID != installed.DeploymentID {
			t.Fatalf("apps=%v, %v", apps, err)
		}
	})

	t.Run("NotFound", func(t *testing.T) {
		mustError(t, mustDo(t, newClient(t), http.MethodGet, base+"/nope", ""), http.StatusUnauthorized, "You must be logged in.")
		mustError(t, mustDo(t, outsider, http.MethodGet, base+"/nope", ""), http.StatusNotFound, "Organization not found.")
		mustError(t, mustDo(t, member, http.MethodGet, base+"/nope", ""), http.StatusNotFound, "Not found.")
	})

	t.Run("ErrInvalidID", func(t *testing.T) {
		resp := mustDo(t, member, http.MethodGet, o.url+"/api/organizations/user_01m9v8b92xe71atb8rm422yxhq", "")
		mustError(t, resp, http.StatusBadRequest, "Invalid ID: want org_ followed by 26 characters.")
	})
}

func TestOrganizationIndex(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)

	t.Run("OK", func(t *testing.T) {
		second := &deploykit.Organization{Name: "Second", Type: deploykit.OrganizationShared}
		if err := sqlite.NewOrganizationService(o.db).CreateOrganization(context.Background(), second, o.owner.UserID); err != nil {
			t.Fatal(err)
		}

		var list struct {
			Organizations []*deploykit.Organization `json:"organizations"`
			N             int                       `json:"n"`
		}
		mustDecode(t, mustDo(t, mustLogIn(t, o.url, "jo@example.com", password), http.MethodGet, o.url+"/api/organizations", ""), &list)
		if list.N != 2 || len(list.Organizations) != 2 || list.Organizations[0].ID != o.org.ID || list.Organizations[1].ID != second.ID {
			t.Fatalf("organizations=%+v, want Acme then Second, and not Eve's", list.Organizations)
		}
	})

	t.Run("None", func(t *testing.T) {
		mustAddUserWithPassword(t, o.db, "bo@example.com", password)
		body := mustBody(t, mustDo(t, mustLogIn(t, o.url, "bo@example.com", password), http.MethodGet, o.url+"/api/organizations", ""))
		if want := "{\"organizations\":[],\"n\":0}\n"; body != want {
			t.Fatalf("body=%q, want %q", body, want)
		}
	})
}

func TestOrganizationCreate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	jo := mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)
	client := mustLogIn(t, url, "jo@example.com", password)

	t.Run("ErrInvalid", func(t *testing.T) {
		e := mustError(t, mustDo(t, client, http.MethodPost, url+"/api/organizations", `{"name":""}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldRequired}})
	})

	t.Run("OK", func(t *testing.T) {
		var org organizationBody
		resp := mustDo(t, client, http.MethodPost, url+"/api/organizations", `{"name":" Acme "}`)
		mustDecode(t, resp, &org)
		if resp.StatusCode != http.StatusCreated || org.ID.IsZero() || org.Name != "Acme" || org.Type != deploykit.OrganizationShared || org.Role != deploykit.RoleOwner {
			t.Fatalf("status=%d organization=%+v, want Acme, shared, owned by the caller", resp.StatusCode, org)
		}
		db := sqlitetest.MustOpen(t, filepath.Join(dataDir, "deploykit.db"))
		list, _, err := sqlite.NewMemberService(db).FindMembers(context.Background(), org.ID, deploykit.MemberFilter{})
		if err != nil || len(list) != 1 || list[0].UserID != jo.ID || list[0].Role != deploykit.RoleOwner {
			t.Fatalf("members=%+v, %v; want Jo as owner", list, err)
		}
	})
}

func TestOrganizationView(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)
	for _, tt := range []struct {
		name, email string
		role        deploykit.Role
	}{
		{"Owner", "jo@example.com", deploykit.RoleOwner},
		{"Member", "cy@example.com", deploykit.RoleMember},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var org organizationBody
			resp := mustDo(t, mustLogIn(t, o.url, tt.email, password), http.MethodGet, o.url+"/api/organizations/"+o.org.ID.String(), "")
			mustDecode(t, resp, &org)
			if resp.StatusCode != http.StatusOK || org.ID != o.org.ID || org.Name != "Acme" || org.Type != deploykit.OrganizationShared || org.Role != tt.role {
				t.Fatalf("status=%d organization=%+v, want Acme with role %s", resp.StatusCode, org, tt.role)
			}
		})
	}
}

func TestOrganizationUpdate(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)

	t.Run("ErrInvalid", func(t *testing.T) {
		client := mustLogIn(t, o.url, "jo@example.com", password)
		url := o.url + "/api/organizations/" + o.org.ID.String()

		e := mustError(t, mustDo(t, client, http.MethodPatch, url, `{"name":" "}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldRequired}})
		mustError(t, mustDo(t, client, http.MethodPatch, url, `{"name":`), http.StatusBadRequest, "Invalid JSON body.")
	})

	t.Run("OK", func(t *testing.T) {
		client := mustLogIn(t, o.url, "ana@example.com", password)

		var org organizationBody
		resp := mustDo(t, client, http.MethodPatch, o.url+"/api/organizations/"+o.org.ID.String(), `{"name":" Acme Labs "}`)
		mustDecode(t, resp, &org)
		if resp.StatusCode != http.StatusOK || org.Name != "Acme Labs" || org.Role != deploykit.RoleAdmin {
			t.Fatalf("status=%d organization=%+v, want Acme Labs seen by an admin", resp.StatusCode, org)
		}
	})
}

func TestMemberIndex(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)
	var list struct {
		Members []*deploykit.Member `json:"members"`
		N       int                 `json:"n"`
	}
	mustDecode(t, mustDo(t, mustLogIn(t, o.url, "cy@example.com", password), http.MethodGet, o.url+"/api/organizations/"+o.org.ID.String()+"/members", ""), &list)
	if list.N != 3 || len(list.Members) != 3 {
		t.Fatalf("n=%d members=%d, want 3 and 3", list.N, len(list.Members))
	}
	for i, want := range []*deploykit.Member{o.owner, o.admin, o.member} {
		got := list.Members[i]
		if got.ID != want.ID || got.Role != want.Role || got.User == nil || got.User.Email != want.User.Email {
			t.Fatalf("member %d=%+v, want %s (%s) with their user", i, got, want.User.Email, want.Role)
		}
	}
}

func TestMemberUpdate(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)

	t.Run("ErrLastOwner", func(t *testing.T) {
		resp := mustDo(t, mustLogIn(t, o.url, "jo@example.com", password), http.MethodPatch, o.memberURL(o.owner.ID), `{"role":"admin"}`)
		mustError(t, resp, http.StatusConflict, "An organization needs an owner. Make another member an owner first.")
		mustMemberRole(t, o, o.owner.ID, deploykit.RoleOwner)
	})

	t.Run("ErrAdminMakesOwner", func(t *testing.T) {
		resp := mustDo(t, mustLogIn(t, o.url, "ana@example.com", password), http.MethodPatch, o.memberURL(o.member.ID), `{"role":"owner"}`)
		mustError(t, resp, http.StatusForbidden, "You can't change this member.")
		mustMemberRole(t, o, o.member.ID, deploykit.RoleMember)
	})

	t.Run("ErrOtherOrganization", func(t *testing.T) {
		resp := mustDo(t, mustLogIn(t, o.url, "jo@example.com", password), http.MethodPatch, o.memberURL(o.outsider.ID), `{"role":"admin"}`)
		mustError(t, resp, http.StatusNotFound, "Member not found.")
		eve, err := sqlite.NewMemberService(o.db).FindMemberByID(context.Background(), o.outsider.OrganizationID, o.outsider.ID)
		if err != nil || eve.Role != deploykit.RoleOwner {
			t.Fatalf("Eve=%+v, %v; want her still owner", eve, err)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		client := mustLogIn(t, o.url, "jo@example.com", password)
		e := mustError(t, mustDo(t, client, http.MethodPatch, o.memberURL(o.member.ID), `{"role":"boss"}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"role": {deploykit.FieldInvalid}})
		resp := mustDo(t, client, http.MethodPatch, o.url+"/api/organizations/"+o.org.ID.String()+"/members/user_01m9v8b92xe71atb8rm422yxhq", `{"role":"admin"}`)
		mustError(t, resp, http.StatusBadRequest, "Invalid ID: want mem_ followed by 26 characters.")
	})

	t.Run("OK", func(t *testing.T) {
		var member deploykit.Member
		resp := mustDo(t, mustLogIn(t, o.url, "ana@example.com", password), http.MethodPatch, o.memberURL(o.member.ID), `{"role":"admin"}`)
		mustDecode(t, resp, &member)
		if resp.StatusCode != http.StatusOK || member.ID != o.member.ID || member.Role != deploykit.RoleAdmin || member.User == nil {
			t.Fatalf("status=%d member=%+v, want Cy as admin, with their user", resp.StatusCode, member)
		}
		mustMemberRole(t, o, o.member.ID, deploykit.RoleAdmin)
	})
}

func TestMemberDelete(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)

	t.Run("ErrLastOwner", func(t *testing.T) {
		resp := mustDo(t, mustLogIn(t, o.url, "jo@example.com", password), http.MethodDelete, o.memberURL(o.owner.ID), "")
		mustError(t, resp, http.StatusConflict, "An organization needs an owner. Make another member an owner first.")
		mustMemberRole(t, o, o.owner.ID, deploykit.RoleOwner)
	})

	t.Run("ErrAdminRemovesOwner", func(t *testing.T) {
		resp := mustDo(t, mustLogIn(t, o.url, "ana@example.com", password), http.MethodDelete, o.memberURL(o.owner.ID), "")
		mustError(t, resp, http.StatusForbidden, "You can't remove this member.")
		mustMemberRole(t, o, o.owner.ID, deploykit.RoleOwner)
	})

	t.Run("Leave", func(t *testing.T) {
		bo := sqlitetest.MustAddMember(t, o.db, o.org.ID, mustAddUserWithPassword(t, o.db, "bo@example.com", password).ID, deploykit.RoleMember)
		client := mustLogIn(t, o.url, "bo@example.com", password)
		resp := mustDo(t, client, http.MethodDelete, o.memberURL(bo.ID), "")
		if got, want := resp.StatusCode, http.StatusNoContent; got != want {
			t.Fatalf("status=%d, want %d: %s", got, want, mustBody(t, resp))
		}
		mustNoMember(t, o, bo.ID)
		mustError(t, mustDo(t, client, http.MethodGet, o.url+"/api/organizations/"+o.org.ID.String(), ""), http.StatusNotFound, "Organization not found.")
	})

	t.Run("OK", func(t *testing.T) {
		resp := mustDo(t, mustLogIn(t, o.url, "ana@example.com", password), http.MethodDelete, o.memberURL(o.member.ID), "")
		if got, want := resp.StatusCode, http.StatusNoContent; got != want {
			t.Fatalf("status=%d, want %d: %s", got, want, mustBody(t, resp))
		}
		mustNoMember(t, o, o.member.ID)
	})
}

type organization struct {
	url                  string
	dataDir              string
	db                   *sqlite.DB
	org                  *deploykit.Organization
	owner, admin, member *deploykit.Member
	outsider             *deploykit.Member
}

func startOrganization(t *testing.T) *organization {
	t.Helper()
	return startOrganizationWith(t, noEnv)
}

func startOrganizationWith(t *testing.T, getenv func(string) string, flags ...string) *organization {
	t.Helper()
	dataDir := newDataDir(t)
	url := startServerIn(t, dataDir, getenv, flags...)
	db := sqlitetest.MustOpen(t, filepath.Join(dataDir, "deploykit.db"))
	jo := mustAddUserWithPassword(t, db, "jo@example.com", password)
	ana := mustAddUserWithPassword(t, db, "ana@example.com", password)
	cy := mustAddUserWithPassword(t, db, "cy@example.com", password)
	eve := mustAddUserWithPassword(t, db, "eve@example.com", password)

	ctx := context.Background()
	organizations := sqlite.NewOrganizationService(db)
	o := &organization{url: url, dataDir: dataDir, db: db, org: &deploykit.Organization{Name: "Acme", Type: deploykit.OrganizationShared}}
	if err := organizations.CreateOrganization(ctx, o.org, jo.ID); err != nil {
		t.Fatal(err)
	}
	evesOrg := &deploykit.Organization{Name: "Eve", Type: deploykit.OrganizationShared}
	if err := organizations.CreateOrganization(ctx, evesOrg, eve.ID); err != nil {
		t.Fatal(err)
	}
	o.owner = sqlitetest.MustOwner(t, db, o.org.ID)
	o.outsider = sqlitetest.MustOwner(t, db, evesOrg.ID)
	o.admin = sqlitetest.MustAddMember(t, db, o.org.ID, ana.ID, deploykit.RoleAdmin)
	o.member = sqlitetest.MustAddMember(t, db, o.org.ID, cy.ID, deploykit.RoleMember)
	return o
}

func (o *organization) memberURL(id deploykit.MemberID) string {
	return o.url + "/api/organizations/" + o.org.ID.String() + "/members/" + id.String()
}

func mustMemberRole(tb testing.TB, o *organization, id deploykit.MemberID, want deploykit.Role) {
	tb.Helper()
	member, err := sqlite.NewMemberService(o.db).FindMemberByID(context.Background(), o.org.ID, id)
	if err != nil {
		tb.Fatal(err)
	}
	if member.Role != want {
		tb.Fatalf("role=%s, want %s", member.Role, want)
	}
}

func mustNoMember(tb testing.TB, o *organization, id deploykit.MemberID) {
	tb.Helper()
	_, err := sqlite.NewMemberService(o.db).FindMemberByID(context.Background(), o.org.ID, id)
	if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
		tb.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
	}
}

type organizationBody struct {
	deploykit.Organization
	Role deploykit.Role `json:"role"`
}
