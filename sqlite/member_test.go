package sqlite_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestMemberService_FindMembers(t *testing.T) {
	t.Parallel()

	t.Run("AttachesUser", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleAdmin)
		key, url := "avatars/jo.jpg", "/storage/public/avatars/jo.jpg"
		if _, _, err := sqlite.NewUserService(db).SetUserAvatar(ctx, jo.ID, key, url); err != nil {
			t.Fatal(err)
		}

		members, n, err := sqlite.NewMemberService(db).FindMembers(ctx, org.ID, deploykit.MemberFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 || members[0].Role != deploykit.RoleOwner || members[1].ID != ana.ID {
			t.Fatalf("members=%+v, want the owner then Ana", members)
		}
		if u := members[1].User; u == nil || u.ID != ana.UserID || u.Email != "ana@example.com" || u.CreatedAt.IsZero() {
			t.Fatalf("user=%+v, want Ana's", u)
		}
		if u := members[0].User; u.AvatarURL != url {
			t.Fatalf("AvatarURL=%q, want %q", u.AvatarURL, url)
		}

		role := deploykit.RoleAdmin
		if _, n, err := sqlite.NewMemberService(db).FindMembers(ctx, org.ID, deploykit.MemberFilter{Role: &role}); err != nil || n != 1 {
			t.Fatalf("admins=%d err=%v, want 1", n, err)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		id := deploykit.NewID[deploykit.Member](&deploykit.IDGenerator{}, time.Now())
		_, err := sqlite.NewMemberService(db).FindMemberByID(ctx, org.ID, id)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})

	// Another organization's members are not found, whatever the filter,
	// even for a user who belongs to both.
	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		s := sqlite.NewMemberService(db)
		jo := mustUser(t, db, "jo@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		b := MustCreateOrganization(t, ctx, db, "B", mustUser(t, db, "bo@example.com").ID)
		ana := mustUser(t, db, "ana@example.com")
		anaA := sqlitetest.MustAddMember(t, db, a.ID, ana.ID, deploykit.RoleAdmin)
		anaB := sqlitetest.MustAddMember(t, db, b.ID, ana.ID, deploykit.RoleMember)
		cy := mustAddMember(t, db, b.ID, "cy@example.com", deploykit.RoleMember)

		for _, id := range []deploykit.MemberID{cy.ID, anaB.ID, sqlitetest.MustOwner(t, db, b.ID).ID} {
			got, err := s.FindMemberByID(ctx, a.ID, id)
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
				t.Fatalf("B's member %s in A: got %+v, %v; want ENOTFOUND", id, got, err)
			}
		}

		members, n, err := s.FindMembers(ctx, a.ID, deploykit.MemberFilter{})
		if err != nil {
			t.Fatal(err)
		}
		mustMemberIDs(t, members, sqlitetest.MustOwner(t, db, a.ID).ID, anaA.ID)
		if n != 2 {
			t.Fatalf("n=%d, want 2", n)
		}

		members, n, err = s.FindMembers(ctx, a.ID, deploykit.MemberFilter{UserID: &ana.ID})
		if err != nil {
			t.Fatal(err)
		}
		mustMemberIDs(t, members, anaA.ID)
		if n != 1 || members[0].Role != deploykit.RoleAdmin {
			t.Fatalf("n=%d members=%+v, want Ana's admin membership of A", n, members)
		}

		role := deploykit.RoleMember
		if members, n, err := s.FindMembers(ctx, a.ID, deploykit.MemberFilter{Role: &role}); err != nil || n != 0 || len(members) != 0 {
			t.Fatalf("A's plain members=%+v n=%d err=%v, want none", members, n, err)
		}
		if members, n, err := s.FindMembers(ctx, a.ID, deploykit.MemberFilter{ID: &cy.ID}); err != nil || n != 0 || len(members) != 0 {
			t.Fatalf("Cy by ID in A=%+v n=%d err=%v, want none", members, n, err)
		}
		if members, n, err := s.FindMembers(ctx, b.ID, deploykit.MemberFilter{UserID: &jo.ID}); err != nil || n != 0 || len(members) != 0 {
			t.Fatalf("Jo in B=%+v n=%d err=%v, want none", members, n, err)
		}
	})

	t.Run("ZeroOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		s := sqlite.NewMemberService(db)
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		owner := sqlitetest.MustOwner(t, db, org.ID)

		for _, filter := range []deploykit.MemberFilter{{}, {UserID: &jo.ID}, {ID: &owner.ID}} {
			if members, n, err := s.FindMembers(ctx, deploykit.OrganizationID{}, filter); err != nil || n != 0 || len(members) != 0 {
				t.Fatalf("filter %+v: members=%+v n=%d err=%v, want none", filter, members, n, err)
			}
		}
		if _, err := s.FindMemberByID(ctx, deploykit.OrganizationID{}, owner.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find by ID: err=%v, want ENOTFOUND", err)
		}
	})
}

func TestMemberService_UpdateMember(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleMember)
		s := sqlite.NewMemberService(db)

		role := deploykit.RoleAdmin
		got, err := s.UpdateMember(ctx, org.ID, jo.ID, ana.ID, deploykit.MemberUpdate{Role: &role})
		if err != nil {
			t.Fatal(err)
		}
		if got.Role != deploykit.RoleAdmin {
			t.Fatalf("Role=%q, want admin", got.Role)
		}
		if found, err := s.FindMemberByID(ctx, org.ID, ana.ID); err != nil || found.Role != deploykit.RoleAdmin {
			t.Fatalf("found %+v, %v; want admin stored", found, err)
		}
	})

	t.Run("Roles", func(t *testing.T) {
		for _, tt := range []struct {
			name         string
			actor        deploykit.Role
			target, role deploykit.Role
			allowed      bool
		}{
			{"AdminPromotesMember", deploykit.RoleAdmin, deploykit.RoleMember, deploykit.RoleAdmin, true},
			{"AdminPromotesToOwner", deploykit.RoleAdmin, deploykit.RoleMember, deploykit.RoleOwner, false},
			{"AdminDemotesOwner", deploykit.RoleAdmin, deploykit.RoleOwner, deploykit.RoleAdmin, false},
		} {
			t.Run(tt.name, func(t *testing.T) {
				db := sqlitetest.MustOpenDB(t)
				org, actor, target := mustActorAndTarget(t, db, tt.actor, tt.target)

				role := tt.role
				got, err := sqlite.NewMemberService(db).UpdateMember(context.Background(), org, actor.UserID, target.ID, deploykit.MemberUpdate{Role: &role})
				if tt.allowed {
					if err != nil {
						t.Fatal(err)
					}
					mustMemberRole(t, db, org, target.ID, tt.role)
					return
				}
				if deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "You can't change this member." || got != nil {
					t.Fatalf("got %+v, %v; want EFORBIDDEN, You can't change this member.", got, err)
				}
				mustMemberRole(t, db, org, target.ID, tt.target)
			})
		}
	})

	t.Run("ErrPromoteSelf", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleMember)

		role := deploykit.RoleAdmin
		_, err := sqlite.NewMemberService(db).UpdateMember(ctx, org.ID, ana.UserID, ana.ID, deploykit.MemberUpdate{Role: &role})
		if code := deploykit.ErrorCode(err); code != deploykit.EFORBIDDEN {
			t.Fatalf("code=%q, want %q", code, deploykit.EFORBIDDEN)
		}
		mustMemberRole(t, db, org.ID, ana.ID, deploykit.RoleMember)
	})

	t.Run("ErrLastOwner", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		owner := sqlitetest.MustOwner(t, db, org.ID)

		role := deploykit.RoleAdmin
		got, err := sqlite.NewMemberService(db).UpdateMember(ctx, org.ID, jo.ID, owner.ID, deploykit.MemberUpdate{Role: &role})
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
		if got == nil || got.Role != deploykit.RoleAdmin {
			t.Fatalf("got %+v, want the rejected state", got)
		}
		if found := sqlitetest.MustOwner(t, db, org.ID); found.ID != owner.ID {
			t.Fatal("owner changed")
		}
	})

	t.Run("OtherOwner", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		owner := sqlitetest.MustOwner(t, db, org.ID)
		mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleOwner)

		role := deploykit.RoleMember
		if _, err := sqlite.NewMemberService(db).UpdateMember(ctx, org.ID, jo.ID, owner.ID, deploykit.MemberUpdate{Role: &role}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrRoleInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleMember)

		role := deploykit.Role("root")
		_, err := sqlite.NewMemberService(db).UpdateMember(ctx, org.ID, jo.ID, ana.ID, deploykit.MemberUpdate{Role: &role})
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
	})

	// Another organization's member is not found, even by an owner of
	// both, through the other organization.
	t.Run("ErrOtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		b := MustCreateOrganization(t, ctx, db, "B", jo.ID)
		cy := mustAddMember(t, db, b.ID, "cy@example.com", deploykit.RoleMember)

		role := deploykit.RoleAdmin
		got, err := sqlite.NewMemberService(db).UpdateMember(ctx, a.ID, jo.ID, cy.ID, deploykit.MemberUpdate{Role: &role})
		if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Member not found." || got != nil {
			t.Fatalf("got %+v, %v; want ENOTFOUND, Member not found.", got, err)
		}
		mustMemberRole(t, db, b.ID, cy.ID, deploykit.RoleMember)
	})

	t.Run("ErrNotMember", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a := MustCreateOrganization(t, ctx, db, "A", mustUser(t, db, "jo@example.com").ID)
		bo := mustUser(t, db, "bo@example.com")
		MustCreateOrganization(t, ctx, db, "B", bo.ID)
		ana := mustAddMember(t, db, a.ID, "ana@example.com", deploykit.RoleMember)

		role := deploykit.RoleAdmin
		for _, by := range []deploykit.UserID{bo.ID, {}} {
			got, err := sqlite.NewMemberService(db).UpdateMember(ctx, a.ID, by, ana.ID, deploykit.MemberUpdate{Role: &role})
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Organization not found." || got != nil {
				t.Fatalf("by %q: got %+v, %v; want ENOTFOUND, Organization not found.", by, got, err)
			}
		}
		mustMemberRole(t, db, a.ID, ana.ID, deploykit.RoleMember)
	})

	t.Run("ErrPersonalOwnerWithOtherOwner", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := mustPersonalOrganization(t, db, "jo@example.com")
		jo := sqlitetest.MustOwner(t, db, org.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleOwner)
		s := sqlite.NewMemberService(db)

		role := deploykit.RoleAdmin
		for _, by := range []deploykit.UserID{ana.UserID, jo.UserID} {
			_, err := s.UpdateMember(ctx, org.ID, by, jo.ID, deploykit.MemberUpdate{Role: &role})
			if deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "The person a personal organization belongs to stays its owner." {
				t.Fatalf("by %s: err=%v, want EFORBIDDEN, The person a personal organization belongs to stays its owner.", by, err)
			}
		}
		mustMemberRole(t, db, org.ID, jo.ID, deploykit.RoleOwner)

		if _, err := s.UpdateMember(ctx, org.ID, jo.UserID, ana.ID, deploykit.MemberUpdate{Role: &role}); err != nil {
			t.Fatalf("demote another owner: %v", err)
		}
	})

	// Two owners stepping down at once: one must stay.
	t.Run("Race", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		jo := sqlitetest.MustOwner(t, db, org.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleOwner)
		s := sqlite.NewMemberService(db)

		role := deploykit.RoleMember
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, m := range []*deploykit.Member{jo, ana} {
			wg.Go(func() {
				_, errs[i] = s.UpdateMember(ctx, org.ID, m.UserID, m.ID, deploykit.MemberUpdate{Role: &role})
			})
		}
		wg.Wait()
		owner := deploykit.RoleOwner
		if _, n, err := s.FindMembers(ctx, org.ID, deploykit.MemberFilter{Role: &owner}); err != nil || n != 1 {
			t.Fatalf("owners=%d err=%v (updates: %v), want 1", n, err, errs)
		}
	})
}

func TestMemberService_DeleteMember(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleAdmin)
		s := sqlite.NewMemberService(db)

		if err := s.DeleteMember(ctx, org.ID, jo.ID, ana.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FindMemberByID(ctx, org.ID, ana.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find after delete: %v, want ENOTFOUND", err)
		}
	})

	t.Run("Roles", func(t *testing.T) {
		for _, tt := range []struct {
			name          string
			actor, target deploykit.Role
			allowed       bool
		}{
			{"AdminRemovesMember", deploykit.RoleAdmin, deploykit.RoleMember, true},
			{"MemberRemovesMember", deploykit.RoleMember, deploykit.RoleMember, false},
			{"AdminRemovesOwner", deploykit.RoleAdmin, deploykit.RoleOwner, false},
		} {
			t.Run(tt.name, func(t *testing.T) {
				db := sqlitetest.MustOpenDB(t)
				org, actor, target := mustActorAndTarget(t, db, tt.actor, tt.target)
				s := sqlite.NewMemberService(db)

				err := s.DeleteMember(context.Background(), org, actor.UserID, target.ID)
				if tt.allowed {
					if err != nil {
						t.Fatal(err)
					}
					if _, err := s.FindMemberByID(context.Background(), org, target.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
						t.Fatalf("find after delete: %v, want ENOTFOUND", err)
					}
					return
				}
				if deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "You can't remove this member." {
					t.Fatalf("err=%v, want EFORBIDDEN, You can't remove this member.", err)
				}
				mustMemberRole(t, db, org, target.ID, tt.target)
			})
		}
	})

	t.Run("Leave", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleMember)
		s := sqlite.NewMemberService(db)

		if err := s.DeleteMember(ctx, org.ID, ana.UserID, ana.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FindMemberByID(ctx, org.ID, ana.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find after leaving: %v, want ENOTFOUND", err)
		}
	})

	t.Run("ErrPersonalOwnerWithOtherOwner", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := mustPersonalOrganization(t, db, "jo@example.com")
		jo := sqlitetest.MustOwner(t, db, org.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleOwner)
		s := sqlite.NewMemberService(db)

		for _, by := range []deploykit.UserID{ana.UserID, jo.UserID} {
			err := s.DeleteMember(ctx, org.ID, by, jo.ID)
			if deploykit.ErrorCode(err) != deploykit.EFORBIDDEN || deploykit.ErrorMessage(err) != "The person a personal organization belongs to can't leave it or be removed." {
				t.Fatalf("by %s: err=%v, want EFORBIDDEN, The person a personal organization belongs to can't leave it or be removed.", by, err)
			}
		}
		mustMemberRole(t, db, org.ID, jo.ID, deploykit.RoleOwner)

		if err := s.DeleteMember(ctx, org.ID, jo.UserID, ana.ID); err != nil {
			t.Fatalf("remove another owner: %v", err)
		}
	})

	t.Run("ErrLastOwner", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		org := MustCreateOrganization(t, ctx, db, "Jo", jo.ID)
		mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleAdmin)
		owner := sqlitetest.MustOwner(t, db, org.ID)

		err := sqlite.NewMemberService(db).DeleteMember(ctx, org.ID, jo.ID, owner.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q", code, deploykit.ECONFLICT)
		}
		if found := sqlitetest.MustOwner(t, db, org.ID); found.ID != owner.ID {
			t.Fatal("owner changed")
		}
	})

	t.Run("Race", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		jo := sqlitetest.MustOwner(t, db, org.ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleOwner)
		s := sqlite.NewMemberService(db)

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, m := range []*deploykit.Member{jo, ana} {
			wg.Go(func() {
				errs[i] = s.DeleteMember(ctx, org.ID, m.UserID, m.ID)
			})
		}
		wg.Wait()
		owner := deploykit.RoleOwner
		if _, n, err := s.FindMembers(ctx, org.ID, deploykit.MemberFilter{Role: &owner}); err != nil || n != 1 {
			t.Fatalf("owners=%d err=%v (deletes: %v), want 1", n, err, errs)
		}
	})

	t.Run("ErrOtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		jo := mustUser(t, db, "jo@example.com")
		a := MustCreateOrganization(t, ctx, db, "A", jo.ID)
		b := MustCreateOrganization(t, ctx, db, "B", jo.ID)
		cy := mustAddMember(t, db, b.ID, "cy@example.com", deploykit.RoleMember)

		err := sqlite.NewMemberService(db).DeleteMember(ctx, a.ID, jo.ID, cy.ID)
		if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Member not found." {
			t.Fatalf("err=%v, want ENOTFOUND, Member not found.", err)
		}
		mustMemberRole(t, db, b.ID, cy.ID, deploykit.RoleMember)
	})

	t.Run("ErrNotMember", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a := MustCreateOrganization(t, ctx, db, "A", mustUser(t, db, "jo@example.com").ID)
		bo := mustUser(t, db, "bo@example.com")
		MustCreateOrganization(t, ctx, db, "B", bo.ID)
		ana := mustAddMember(t, db, a.ID, "ana@example.com", deploykit.RoleMember)

		for _, by := range []deploykit.UserID{bo.ID, {}} {
			err := sqlite.NewMemberService(db).DeleteMember(ctx, a.ID, by, ana.ID)
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Organization not found." {
				t.Fatalf("by %q: err=%v, want ENOTFOUND, Organization not found.", by, err)
			}
		}
		mustMemberRole(t, db, a.ID, ana.ID, deploykit.RoleMember)
	})

	t.Run("UserDeleted", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org := MustCreateOrganization(t, ctx, db, "Jo", mustUser(t, db, "jo@example.com").ID)
		ana := mustAddMember(t, db, org.ID, "ana@example.com", deploykit.RoleMember)

		MustDeleteUser(t, ctx, db, ana.UserID)
		if _, err := sqlite.NewMemberService(db).FindMemberByID(ctx, org.ID, ana.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("find after user delete: %v, want ENOTFOUND", err)
		}
	})
}

// mustActorAndTarget creates an organization owned by Jo, with an actor
// and a target holding the given roles. An owner actor is Jo; an owner
// target is a second owner, so the organization keeps one either way.
func mustActorAndTarget(tb testing.TB, db *sqlite.DB, actor, target deploykit.Role) (deploykit.OrganizationID, *deploykit.Member, *deploykit.Member) {
	tb.Helper()
	org := MustCreateOrganization(tb, context.Background(), db, "Jo", mustUser(tb, db, "jo@example.com").ID)
	a := sqlitetest.MustOwner(tb, db, org.ID)
	if actor != deploykit.RoleOwner {
		a = mustAddMember(tb, db, org.ID, "actor@example.com", actor)
	}
	return org.ID, a, mustAddMember(tb, db, org.ID, "target@example.com", target)
}

func mustPersonalOrganization(tb testing.TB, db *sqlite.DB, email string) *deploykit.Organization {
	tb.Helper()
	org := &deploykit.Organization{Name: "Personal", Type: deploykit.OrganizationPersonal}
	if err := sqlite.NewOrganizationService(db).CreateOrganization(context.Background(), org, mustUser(tb, db, email).ID); err != nil {
		tb.Fatal(err)
	}
	return org
}

func mustAddMember(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID, email string, role deploykit.Role) *deploykit.Member {
	tb.Helper()
	return sqlitetest.MustAddMember(tb, db, orgID, mustUser(tb, db, email).ID, role)
}

func mustMemberRole(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID, id deploykit.MemberID, want deploykit.Role) {
	tb.Helper()
	member, err := sqlite.NewMemberService(db).FindMemberByID(context.Background(), orgID, id)
	if err != nil {
		tb.Fatal(err)
	}
	if member.Role != want {
		tb.Fatalf("Role=%q, want %q", member.Role, want)
	}
}

func mustMemberIDs(tb testing.TB, members []*deploykit.Member, want ...deploykit.MemberID) {
	tb.Helper()
	got := make([]deploykit.MemberID, len(members))
	for i, m := range members {
		got[i] = m.ID
	}
	if !slices.Equal(got, want) {
		tb.Fatalf("members=%v, want %v", got, want)
	}
}
