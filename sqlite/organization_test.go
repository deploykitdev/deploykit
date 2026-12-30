package sqlite_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestOrganizationService_CreateOrganization(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		now := time.Date(2026, 12, 17, 9, 30, 0, 123_000_000, time.UTC)
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		s := sqlite.NewOrganizationService(db)

		org := &deploykit.Organization{Name: " Northwind ", Type: deploykit.OrganizationShared}
		if err := s.CreateOrganization(ctx, org, jo.ID); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(org.ID.String(), "org_") {
			t.Fatalf("ID=%q, want an org_ ID", org.ID)
		}
		if !org.CreatedAt.Equal(now) || !org.UpdatedAt.Equal(now) {
			t.Fatalf("CreatedAt=%v UpdatedAt=%v, want %v", org.CreatedAt, org.UpdatedAt, now)
		}

		got, err := s.FindOrganizationByID(ctx, org.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "Northwind" || got.Type != deploykit.OrganizationShared || !got.PersonalUserID.IsZero() || !got.CreatedAt.Equal(now) {
			t.Fatalf("got %+v, want shared Northwind created at %v", got, now)
		}

		members, _, err := sqlite.NewMemberService(db).FindMembers(ctx, org.ID, deploykit.MemberFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(members) != 1 || members[0].UserID != jo.ID || members[0].Role != deploykit.RoleOwner {
			t.Fatalf("members=%+v, want Jo as the owner", members)
		}
	})

	t.Run("Personal", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		s := sqlite.NewOrganizationService(db)

		org := &deploykit.Organization{Name: "Jo", Type: deploykit.OrganizationPersonal, PersonalUserID: mustUser(t, db, "ana@example.com").ID}
		if err := s.CreateOrganization(ctx, org, jo.ID); err != nil {
			t.Fatal(err)
		}
		if org.PersonalUserID != jo.ID {
			t.Fatalf("PersonalUserID=%q, want the owner %q", org.PersonalUserID, jo.ID)
		}
		got, err := s.FindOrganizationByID(ctx, org.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.PersonalUserID != jo.ID {
			t.Fatalf("found PersonalUserID=%q, want %q", got.PersonalUserID, jo.ID)
		}

		shared := &deploykit.Organization{Name: "Northwind", Type: deploykit.OrganizationShared, PersonalUserID: jo.ID}
		if err := s.CreateOrganization(ctx, shared, jo.ID); err != nil {
			t.Fatal(err)
		}
		if !shared.PersonalUserID.IsZero() {
			t.Fatalf("shared PersonalUserID=%q, want zero", shared.PersonalUserID)
		}
	})

	t.Run("ErrUserNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		ghost := deploykit.NewID[deploykit.User](&deploykit.IDGenerator{}, time.Now())
		s := sqlite.NewOrganizationService(db)
		err := s.CreateOrganization(ctx, &deploykit.Organization{Name: "Northwind", Type: deploykit.OrganizationShared}, ghost)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		if n := sqlitetest.MustCountRows(t, db, "organizations"); n != 0 {
			t.Fatalf("organizations=%d, want none", n)
		}
	})

	t.Run("ErrTypeInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		jo := mustUser(t, db, "jo@example.com")
		err := sqlite.NewOrganizationService(db).CreateOrganization(context.Background(), &deploykit.Organization{Name: "Northwind"}, jo.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
	})

	t.Run("ErrSecondPersonal", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		s := sqlite.NewOrganizationService(db)
		if err := s.CreateOrganization(ctx, &deploykit.Organization{Name: "Jo", Type: deploykit.OrganizationPersonal}, jo.ID); err != nil {
			t.Fatal(err)
		}
		err := s.CreateOrganization(ctx, &deploykit.Organization{Name: "Jo again", Type: deploykit.OrganizationPersonal}, jo.ID)
		if deploykit.ErrorCode(err) != deploykit.ECONFLICT || deploykit.ErrorMessage(err) != "This user already has a personal organization." {
			t.Fatalf("err=%v, want ECONFLICT, This user already has a personal organization.", err)
		}
		MustCreateOrganization(t, ctx, db, "Northwind", jo.ID)

		ana := mustUser(t, db, "ana@example.com")
		if err := s.CreateOrganization(ctx, &deploykit.Organization{Name: "Ana", Type: deploykit.OrganizationPersonal}, ana.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("PersonalWhileOwningAnothers", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		jos := mustPersonalOrganization(t, db, "jo@example.com")
		ana := mustUser(t, db, "ana@example.com")
		sqlitetest.MustAddMember(t, db, jos.ID, ana.ID, deploykit.RoleOwner)

		org := &deploykit.Organization{Name: "Ana", Type: deploykit.OrganizationPersonal}
		if err := sqlite.NewOrganizationService(db).CreateOrganization(context.Background(), org, ana.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrNameRequired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		jo := mustUser(t, db, "jo@example.com")
		err := sqlite.NewOrganizationService(db).CreateOrganization(context.Background(), &deploykit.Organization{Name: "  ", Type: deploykit.OrganizationShared}, jo.ID)
		mustFieldError(t, err, deploykit.EINVALID, "name", deploykit.FieldRequired, "Enter a name.")
	})
}

func TestOrganizationService_FindOrganizations(t *testing.T) {
	t.Parallel()

	t.Run("ByUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		ana := mustUser(t, db, "ana@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		MustCreateOrganization(t, ctx, db, "B", ana.ID)
		c := MustCreateOrganization(t, ctx, db, "C", jo.ID)

		orgs, n, err := sqlite.NewOrganizationService(db).FindOrganizations(ctx, jo.ID, deploykit.OrganizationFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 || len(orgs) != 2 || orgs[0].ID != a.ID || orgs[1].ID != c.ID {
			t.Fatalf("orgs=%+v n=%d, want A then C", orgs, n)
		}
	})

	t.Run("ZeroUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		MustCreateOrganization(t, ctx, db, "A", mustUser(t, db, "jo@example.com").ID)

		orgs, n, err := sqlite.NewOrganizationService(db).FindOrganizations(ctx, deploykit.UserID{}, deploykit.OrganizationFilter{})
		if err != nil || n != 0 || len(orgs) != 0 {
			t.Fatalf("orgs=%+v n=%d err=%v, want none", orgs, n, err)
		}
	})
}

func TestOrganizationService_UpdateOrganization(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		other := MustCreateOrganization(t, ctx, db, "Other", jo.ID)
		later := org.CreatedAt.Add(time.Hour)
		db.Now = func() time.Time { return later }
		s := sqlite.NewOrganizationService(db)

		name := " Northwind "
		got, err := s.UpdateOrganization(ctx, org.ID, deploykit.OrganizationUpdate{Name: &name})
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "Northwind" || !got.UpdatedAt.Equal(later) || !got.CreatedAt.Equal(org.CreatedAt) {
			t.Fatalf("got %+v, want Northwind updated at %v", got, later)
		}
		if found, err := s.FindOrganizationByID(ctx, org.ID); err != nil || found.Name != "Northwind" {
			t.Fatalf("found %+v, %v; want the new name stored", found, err)
		}
		mustStored(t, other)(s.FindOrganizationByID(ctx, other.ID))
	})

	// The rejected state comes back, for the form to show.
	t.Run("ErrNameRequired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		name := ""
		got, err := sqlite.NewOrganizationService(db).UpdateOrganization(ctx, org.ID, deploykit.OrganizationUpdate{Name: &name})
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
		if got == nil || got.Name != "" {
			t.Fatalf("got %+v, want the rejected state", got)
		}
	})
}

func TestOrganizationService_DeleteOrganization(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		empty := MustCreateOrganization(t, ctx, db, "Empty", jo.ID)
		withServer, conn := mustOrganizationWithConnection(t, db, "bo@example.com")
		mustServer(t, db, withServer.ID, conn.ID, "web-1")
		s := sqlite.NewOrganizationService(db)

		if err := s.DeleteOrganization(ctx, org.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FindOrganizationByID(ctx, org.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find after delete: %v, want ENOTFOUND", err)
		}
		if _, n, err := sqlite.NewMemberService(db).FindMembers(ctx, org.ID, deploykit.MemberFilter{}); err != nil || n != 0 {
			t.Fatalf("members=%d err=%v, want none", n, err)
		}
		if err := s.DeleteOrganization(ctx, org.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("second delete: %v, want ENOTFOUND", err)
		}
		mustStored(t, empty)(s.FindOrganizationByID(ctx, empty.ID))
		mustStored(t, withServer)(s.FindOrganizationByID(ctx, withServer.ID))
	})

	t.Run("UserDeleted", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		s := sqlite.NewOrganizationService(db)
		personal := mustPersonalOrganization(t, db, "jo@example.com")
		shared := MustCreateOrganization(t, ctx, db, "Northwind", personal.PersonalUserID)
		ana := mustAddMember(t, db, shared.ID, "ana@example.com", deploykit.RoleOwner)
		sqlitetest.MustAddMember(t, db, personal.ID, ana.UserID, deploykit.RoleMember)

		MustDeleteUser(t, ctx, db, personal.PersonalUserID)
		if _, err := s.FindOrganizationByID(ctx, personal.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find personal: %v, want ENOTFOUND", err)
		}
		if _, err := s.FindOrganizationByID(ctx, shared.ID); err != nil {
			t.Fatalf("find shared: %v", err)
		}
		if n := sqlitetest.MustCountRows(t, db, "members"); n != 1 {
			t.Fatalf("members=%d, want only Ana's in Northwind", n)
		}
	})

	t.Run("ErrPersonal", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := &deploykit.Organization{Name: "Jo", Type: deploykit.OrganizationPersonal}
		s := sqlite.NewOrganizationService(db)
		if err := s.CreateOrganization(ctx, org, mustUser(t, db, "jo@example.com").ID); err != nil {
			t.Fatal(err)
		}

		err := s.DeleteOrganization(ctx, org.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.EFORBIDDEN {
			t.Fatalf("code=%q, want %q", code, deploykit.EFORBIDDEN)
		}
		if _, err := s.FindOrganizationByID(ctx, org.ID); err != nil {
			t.Fatalf("find after refused delete: %v", err)
		}
	})
}

// Deleting an organization with servers would forget servers a provider
// still bills for.
func TestOrganizationService_DeleteOrganization_ErrServers(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	s := sqlite.NewOrganizationService(db)
	org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
	server := mustServer(t, db, org.ID, conn.ID, "web-1")

	err := s.DeleteOrganization(ctx, org.ID)
	if deploykit.ErrorCode(err) != deploykit.ECONFLICT || deploykit.ErrorMessage(err) != "Delete the organization's servers first." {
		t.Fatalf("err=%v, want ECONFLICT", err)
	}
	if _, err := s.FindOrganizationByID(ctx, org.ID); err != nil {
		t.Fatalf("find after refused delete: %v", err)
	}

	if err := sqlite.NewServerService(db).DeleteServer(ctx, org.ID, server.ID, deploykit.ServerCreating); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOrganization(ctx, org.ID); err != nil {
		t.Fatal(err)
	}
	if n := sqlitetest.MustCountRows(t, db, "connections"); n != 0 {
		t.Fatalf("connections=%d, want the organization's deleted with it", n)
	}
}

func MustCreateOrganization(tb testing.TB, ctx context.Context, db *sqlite.DB, name string, owner deploykit.UserID) *deploykit.Organization {
	tb.Helper()
	org := &deploykit.Organization{Name: name, Type: deploykit.OrganizationShared}
	if err := sqlite.NewOrganizationService(db).CreateOrganization(ctx, org, owner); err != nil {
		tb.Fatal(err)
	}
	return org
}

func mustUser(tb testing.TB, db *sqlite.DB, email string) *deploykit.User {
	tb.Helper()
	return MustCreateUser(tb, context.Background(), db, &deploykit.User{Name: strings.Split(email, "@")[0], Email: email})
}
