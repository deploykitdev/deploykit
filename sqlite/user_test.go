package sqlite_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestUserService_CreateUser(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		now := time.Date(2026, 12, 15, 9, 30, 0, 123_000_000, time.UTC)
		db.Now = func() time.Time { return now }
		s := sqlite.NewUserService(db)
		ctx := context.Background()

		user := &deploykit.User{Name: " Jo ", Email: " Jo@Example.com\n"}
		if err := s.CreateUser(ctx, user); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(user.ID.String(), "user_") {
			t.Fatalf("ID=%q, want a user_ ID", user.ID)
		}
		if !user.CreatedAt.Equal(now) || !user.UpdatedAt.Equal(now) {
			t.Fatalf("CreatedAt=%v UpdatedAt=%v, want %v", user.CreatedAt, user.UpdatedAt, now)
		}

		got, err := s.FindUserByID(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != user.ID {
			t.Fatalf("ID=%s, want %s", got.ID, user.ID)
		}
		if got, want := got.Name, "Jo"; got != want {
			t.Fatalf("Name=%q, want %q", got, want)
		}
		if got, want := got.Email, "Jo@Example.com"; got != want {
			t.Fatalf("Email=%q, want %q", got, want)
		}
		if !got.CreatedAt.Equal(now) || !got.UpdatedAt.Equal(now) {
			t.Fatalf("CreatedAt=%v UpdatedAt=%v, want %v", got.CreatedAt, got.UpdatedAt, now)
		}
	})

	t.Run("ErrEmailInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		err := sqlite.NewUserService(db).CreateUser(context.Background(), &deploykit.User{Name: "Jo", Email: "jo"})
		mustFieldError(t, err, deploykit.EINVALID, "email", deploykit.FieldInvalid, "Enter an email address, like you@company.com.")
	})

	t.Run("ErrEmailTaken", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		err := sqlite.NewUserService(db).CreateUser(ctx, &deploykit.User{Name: "Other Jo", Email: "JO@EXAMPLE.COM"})
		mustFieldError(t, err, deploykit.ECONFLICT, "email", deploykit.FieldTaken, "This email address already has an account.")
	})
}

func TestUserService_CreateFirstUser(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	s := sqlite.NewUserService(db)
	ctx := context.Background()

	first := &deploykit.User{Name: "Jo", Email: "jo@example.com"}
	if err := s.CreateFirstUser(ctx, first); err != nil {
		t.Fatal(err)
	}
	if first.ID.IsZero() {
		t.Fatal("ID not set")
	}
	second := &deploykit.User{Name: "Ana", Email: "ana@example.com"}
	if err := s.CreateFirstUser(ctx, second); deploykit.ErrorCode(err) != deploykit.EFORBIDDEN {
		t.Fatalf("second: err=%v, want EFORBIDDEN", err)
	}
	if _, n, err := s.FindUsers(ctx, deploykit.UserFilter{}); err != nil || n != 1 {
		t.Fatalf("users=%d err=%v, want only the first", n, err)
	}
	if err := s.CreateFirstUser(ctx, &deploykit.User{Name: "", Email: "x@example.com"}); deploykit.ErrorCode(err) != deploykit.EFORBIDDEN {
		t.Fatalf("invalid after first: err=%v, want EFORBIDDEN", err)
	}
}

func TestUserService_CreateFirstUser_Race(t *testing.T) {
	t.Parallel()

	s := sqlite.NewUserService(sqlitetest.MustOpenDB(t))
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := range 10 {
		wg.Go(func() {
			errs <- s.CreateFirstUser(ctx, &deploykit.User{Name: "U", Email: fmt.Sprintf("u%d@example.com", i)})
		})
	}
	wg.Wait()
	close(errs)
	created := 0
	for err := range errs {
		switch deploykit.ErrorCode(err) {
		case "":
			created++
		case deploykit.EFORBIDDEN:
		default:
			t.Fatal(err)
		}
	}
	if created != 1 {
		t.Fatalf("created %d, want 1", created)
	}
}

func TestUserService_FindUserByID(t *testing.T) {
	t.Parallel()

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		id, err := deploykit.ParseID[deploykit.User]("user_01m9v8b92xepwrsf3x16q26sv7")
		if err != nil {
			t.Fatal(err)
		}
		_, err = sqlite.NewUserService(db).FindUserByID(context.Background(), id)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestUserService_FindUsers(t *testing.T) {
	t.Parallel()

	t.Run("Email", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		jo := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		email := "JO@example.COM"
		users, n, err := sqlite.NewUserService(db).FindUsers(ctx, deploykit.UserFilter{Email: &email})
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 || len(users) != 1 || users[0].ID != jo.ID {
			t.Fatalf("found %d of %d, want only %s", len(users), n, jo.ID)
		}
	})

	t.Run("OldestFirstPaged", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		var want []deploykit.UserID
		for _, name := range []string{"a", "b", "c", "d"} {
			want = append(want, MustCreateUser(t, ctx, db, &deploykit.User{Name: name, Email: name + "@example.com"}).ID)
		}

		users, n, err := sqlite.NewUserService(db).FindUsers(ctx, deploykit.UserFilter{Offset: 1, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if n != 4 {
			t.Fatalf("total=%d, want 4", n)
		}
		if len(users) != 2 || users[0].ID != want[1] || users[1].ID != want[2] {
			t.Fatalf("page=%v, want %s and %s", users, want[1], want[2])
		}
	})
}

func TestUserService_UpdateUser(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := created
		db.Now = func() time.Time { return now }
		s := sqlite.NewUserService(db)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})

		now = created.Add(time.Hour)
		name, email := " Joanna ", "joanna@example.com"
		got, err := s.UpdateUser(ctx, user.ID, deploykit.UserUpdate{Name: &name, Email: &email})
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "Joanna" || got.Email != email {
			t.Fatalf("got %q %q, want %q %q", got.Name, got.Email, "Joanna", email)
		}
		if !got.CreatedAt.Equal(created) || !got.UpdatedAt.Equal(now) {
			t.Fatalf("CreatedAt=%v UpdatedAt=%v, want %v and %v", got.CreatedAt, got.UpdatedAt, created, now)
		}

		found, err := s.FindUserByID(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if found.Name != "Joanna" || found.Email != email || !found.UpdatedAt.Equal(now) {
			t.Fatalf("stored %q %q %v, want %q %q %v", found.Name, found.Email, found.UpdatedAt, "Joanna", email, now)
		}
	})

	t.Run("OwnEmailOtherCase", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		user := mustUser(t, db, "jo@example.com")

		email := "Jo@Example.com"
		if _, err := sqlite.NewUserService(db).UpdateUser(context.Background(), user.ID, deploykit.UserUpdate{Email: &email}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrEmailTaken", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		MustCreateUser(t, context.Background(), db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		jo := mustUser(t, db, "jo@example.com")

		email := "ANA@example.com"
		got, err := sqlite.NewUserService(db).UpdateUser(context.Background(), jo.ID, deploykit.UserUpdate{Email: &email})
		mustFieldError(t, err, deploykit.ECONFLICT, "email", deploykit.FieldTaken, "This email address already has an account.")
		// The attempted state comes back, so a form can show it again.
		if got == nil || got.Email != email {
			t.Fatalf("got %+v, want the user with email %q", got, email)
		}
	})

	t.Run("ErrNameRequired", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		jo := mustUser(t, db, "jo@example.com")

		name := "  "
		_, err := sqlite.NewUserService(db).UpdateUser(context.Background(), jo.ID, deploykit.UserUpdate{Name: &name})
		mustFieldError(t, err, deploykit.EINVALID, "name", deploykit.FieldRequired, "Enter a name.")
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := mustUser(t, db, "jo@example.com")
		MustDeleteUser(t, ctx, db, user.ID)

		name := "Joanna"
		_, err := sqlite.NewUserService(db).UpdateUser(ctx, user.ID, deploykit.UserUpdate{Name: &name})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func TestUserService_SetUserAvatar(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := created
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		s := sqlite.NewUserService(db)
		id := mustUser(t, db, "jo@example.com").ID

		now = created.Add(time.Hour)
		user, replaced := mustSetUserAvatar(t, ctx, s, id, "avatars/a.jpg", "/storage/public/avatars/a.jpg")
		if replaced != "" || user.AvatarKey != "avatars/a.jpg" || user.AvatarURL != "/storage/public/avatars/a.jpg" || user.Name != "jo" || !user.UpdatedAt.Equal(now) {
			t.Fatalf("user=%+v replaced=%q, want jo with a.jpg, updated now, replacing nothing", user, replaced)
		}
		if _, replaced = mustSetUserAvatar(t, ctx, s, id, "avatars/b.png", "/storage/public/avatars/b.png"); replaced != "avatars/a.jpg" {
			t.Fatalf("replaced=%q, want avatars/a.jpg", replaced)
		}
		found, err := s.FindUserByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if found.AvatarKey != "avatars/b.png" || found.AvatarURL != "/storage/public/avatars/b.png" {
			t.Fatalf("stored AvatarKey=%q AvatarURL=%q, want b.png's", found.AvatarKey, found.AvatarURL)
		}

		name := "Joanna"
		if got, err := s.UpdateUser(ctx, id, deploykit.UserUpdate{Name: &name}); err != nil || got.AvatarKey != "avatars/b.png" {
			t.Fatalf("got %+v, %v; want the avatar kept", got, err)
		}

		if user, replaced = mustSetUserAvatar(t, ctx, s, id, "", ""); replaced != "avatars/b.png" || user.AvatarKey != "" || user.AvatarURL != "" {
			t.Fatalf("user=%+v replaced=%q, want no avatar, replacing b.png", user, replaced)
		}
		if found, err = s.FindUserByID(ctx, id); err != nil || found.AvatarKey != "" || found.AvatarURL != "" {
			t.Fatalf("stored %+v, %v; want no avatar", found, err)
		}
		if _, replaced = mustSetUserAvatar(t, ctx, s, id, "", ""); replaced != "" {
			t.Fatalf("replaced=%q, want nothing", replaced)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		id := mustUser(t, db, "jo@example.com").ID
		MustDeleteUser(t, ctx, db, id)

		_, _, err := sqlite.NewUserService(db).SetUserAvatar(ctx, id, "avatars/a.jpg", "/a.jpg")
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func mustSetUserAvatar(tb testing.TB, ctx context.Context, s *sqlite.UserService, id deploykit.UserID, key, url string) (*deploykit.User, string) {
	tb.Helper()
	user, replaced, err := s.SetUserAvatar(ctx, id, key, url)
	if err != nil {
		tb.Fatal(err)
	}
	return user, replaced
}

func TestUserService_DeleteUser(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		MustDeleteUser(t, ctx, db, user.ID)

		_, err := sqlite.NewUserService(db).FindUserByID(ctx, user.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
		MustDeleteUser(t, ctx, db, user.ID)

		err := sqlite.NewUserService(db).DeleteUser(ctx, user.ID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
	})
}

func MustCreateUser(tb testing.TB, ctx context.Context, db *sqlite.DB, user *deploykit.User) *deploykit.User {
	tb.Helper()
	if err := sqlite.NewUserService(db).CreateUser(ctx, user); err != nil {
		tb.Fatal(err)
	}
	return user
}

func MustDeleteUser(tb testing.TB, ctx context.Context, db *sqlite.DB, id deploykit.UserID) {
	tb.Helper()
	if err := sqlite.NewUserService(db).DeleteUser(ctx, id); err != nil {
		tb.Fatal(err)
	}
}
