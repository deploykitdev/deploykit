package deploykit_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/inmem"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
	"github.com/deploykitdev/deploykit/ximage"
)

func TestAvatars_SetAvatar(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		a, db, files, _ := newAvatars(t)
		ctx := context.Background()
		jo := mustAvatarUser(t, db)
		id := jo.ID

		user, err := a.SetAvatar(ctx, jo, bytes.NewReader(mustPicture(t, "image/jpeg", 600, 400)))
		if err != nil {
			t.Fatal(err)
		}
		key := user.AvatarKey
		if !strings.HasPrefix(key, "avatars/"+id.String()+"/") || !strings.HasSuffix(key, ".jpg") || deploykit.ValidateFileKey(key) != nil {
			t.Fatalf("AvatarKey=%q, want a valid key under avatars/%s/, ending .jpg", key, id)
		}
		if want := mustFileURL(t, files, key); user.AvatarURL != want {
			t.Fatalf("AvatarURL=%q, want the store's URL %q", user.AvatarURL, want)
		}
		mustStoredAvatar(t, files, key, "image/jpeg")

		found, err := sqlite.NewUserService(db).FindUserByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if found.AvatarKey != key || found.AvatarURL != user.AvatarURL {
			t.Fatalf("stored AvatarKey=%q AvatarURL=%q, want %q and %q", found.AvatarKey, found.AvatarURL, key, user.AvatarURL)
		}
	})

	t.Run("Transparent", func(t *testing.T) {
		a, db, files, _ := newAvatars(t)
		user, err := a.SetAvatar(context.Background(), mustAvatarUser(t, db), bytes.NewReader(mustPicture(t, "image/png", 300, 300)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(user.AvatarKey, ".png") {
			t.Fatalf("AvatarKey=%q, want one ending .png", user.AvatarKey)
		}
		mustStoredAvatar(t, files, user.AvatarKey, "image/png")
	})

	t.Run("Replace", func(t *testing.T) {
		a, db, files, _ := newAvatars(t)
		ctx := context.Background()
		first, err := a.SetAvatar(ctx, mustAvatarUser(t, db), bytes.NewReader(mustPicture(t, "image/jpeg", 300, 300)))
		if err != nil {
			t.Fatal(err)
		}

		second, err := a.SetAvatar(ctx, first, bytes.NewReader(mustPicture(t, "image/jpeg", 300, 300)))
		if err != nil {
			t.Fatal(err)
		}
		if second.AvatarKey == first.AvatarKey || second.AvatarURL == first.AvatarURL {
			t.Fatalf("second key=%q URL=%q, want both new", second.AvatarKey, second.AvatarURL)
		}
		mustStoredAvatar(t, files, second.AvatarKey, "image/jpeg")
		mustNoFile(t, files, first.AvatarKey)
	})

	t.Run("ErrTooLarge", func(t *testing.T) {
		a, db, files, encoder := newAvatars(t)
		r := &endless{}
		_, err := a.SetAvatar(context.Background(), mustAvatarUser(t, db), r)
		mustFields(t, err, deploykit.EINVALID, fieldWant{Field: "avatar", Code: deploykit.FieldTooLong, Message: "Use a picture of at most 5 MB."})
		mustParams(t, err, deploykit.Params{"max": 5})
		if got, want := r.n, int64(deploykit.MaxAvatarUploadLen+1); got != want {
			t.Fatalf("read %d bytes, want %d", got, want)
		}
		mustNothingDone(t, files, encoder)
	})

	t.Run("ErrNotPictureAtLimit", func(t *testing.T) {
		a, db, files, encoder := newAvatars(t)
		_, err := a.SetAvatar(context.Background(), mustAvatarUser(t, db), io.LimitReader(&endless{}, deploykit.MaxAvatarUploadLen))
		mustFields(t, err, deploykit.EINVALID, fieldWant{Field: "avatar", Code: deploykit.FieldInvalid, Message: "Use a JPEG, PNG or WebP picture."})
		if n := encoder.encodes.Load(); n != 1 {
			t.Fatalf("encodes=%d, want 1", n)
		}
		if len(files.puts) != 0 {
			t.Fatalf("puts=%q, want none", files.puts)
		}
	})

	t.Run("ErrTooManyPixels", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		a := deploykit.NewAvatars(sqlite.NewUserService(db), sqlite.NewPublicFileStorage(db, "/storage/public"), &ximage.AvatarEncoder{MaxDecodeMemory: 1 << 20}, newStoppedRateLimiter())
		_, err := a.SetAvatar(context.Background(), mustAvatarUser(t, db), bytes.NewReader(mustPicture(t, "image/jpeg", 300, 300)))
		mustFields(t, err, deploykit.EINVALID, fieldWant{Field: "avatar", Code: deploykit.FieldInvalid, Message: "Use a picture with a smaller width and height."})
	})

	t.Run("ErrUpdateUser", func(t *testing.T) {
		a, db, files, _ := newAvatars(t)
		ctx := context.Background()
		jo := mustAvatarUser(t, db)
		if err := sqlite.NewUserService(db).DeleteUser(ctx, jo.ID); err != nil {
			t.Fatal(err)
		}

		_, err := a.SetAvatar(ctx, jo, bytes.NewReader(mustPicture(t, "image/jpeg", 300, 300)))
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q", code, deploykit.ENOTFOUND)
		}
		if len(files.puts) != 1 {
			t.Fatalf("puts=%q, want 1", files.puts)
		}
		mustNoFile(t, files, files.puts[0])
	})
}

func TestAvatars_RemoveAvatar(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		a, db, files, _ := newAvatars(t)
		set, err := a.SetAvatar(context.Background(), mustAvatarUser(t, db), bytes.NewReader(mustPicture(t, "image/jpeg", 300, 300)))
		if err != nil {
			t.Fatal(err)
		}

		user, err := a.RemoveAvatar(context.Background(), set)
		if err != nil {
			t.Fatal(err)
		}
		if user.AvatarKey != "" || user.AvatarURL != "" {
			t.Fatalf("user=%+v, want no avatar", user)
		}
		found, err := sqlite.NewUserService(db).FindUserByID(context.Background(), user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if found.AvatarKey != "" || found.AvatarURL != "" {
			t.Fatalf("stored %+v, want no avatar", found)
		}
		mustNoFile(t, files, set.AvatarKey)
	})

	t.Run("None", func(t *testing.T) {
		a, db, _, _ := newAvatars(t)
		created := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		now := created
		db.Now = func() time.Time { return now }
		ctx := context.Background()
		jo := mustAvatarUser(t, db)

		now = created.Add(time.Hour)
		user, err := a.RemoveAvatar(ctx, jo)
		if err != nil {
			t.Fatal(err)
		}
		if user != jo {
			t.Fatalf("user=%+v, want the user given", user)
		}
		found, err := sqlite.NewUserService(db).FindUserByID(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !found.UpdatedAt.Equal(created) {
			t.Fatalf("UpdatedAt=%v, want %v: nothing written", found.UpdatedAt, created)
		}
	})
}

func TestAvatars_UploadLimit(t *testing.T) {
	t.Parallel()

	picture := func(tb testing.TB) io.Reader { return bytes.NewReader(mustPicture(tb, "image/jpeg", 64, 64)) }

	t.Run("ErrLimit", func(t *testing.T) {
		a, db, encoder, _ := newLimitedAvatars(t)
		ctx := context.Background()
		jo := mustAvatarUser(t, db)
		for i := range 2 {
			if _, err := a.SetAvatar(ctx, jo, picture(t)); err != nil {
				t.Fatalf("upload %d: %v", i+1, err)
			}
		}

		encoder.encodes.Store(0)
		r := &endless{}
		_, err := a.SetAvatar(ctx, jo, r)
		var e *deploykit.Error
		if !errors.As(err, &e) || e.Code != deploykit.ETOOMANYREQUESTS || e.Message() != "Too many attempts. Try again in 60 seconds." || e.RetryAfter != time.Minute {
			t.Fatalf("err=%v, want ETOOMANYREQUESTS, 60 seconds", err)
		}
		if r.n != 0 {
			t.Fatalf("read %d bytes, want 0", r.n)
		}
		if n := encoder.encodes.Load(); n != 0 {
			t.Fatalf("encodes=%d, want 0", n)
		}
	})

	t.Run("ErrLimitInvalid", func(t *testing.T) {
		a, db, _, _ := newLimitedAvatars(t)
		ctx := context.Background()
		jo := mustAvatarUser(t, db)
		for range 2 {
			_, err := a.SetAvatar(ctx, jo, strings.NewReader("not a picture"))
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
			}
		}
		_, err := a.SetAvatar(ctx, jo, picture(t))
		if code := deploykit.ErrorCode(err); code != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("code=%q, want %q", code, deploykit.ETOOMANYREQUESTS)
		}
	})

	t.Run("UsersSeparate", func(t *testing.T) {
		a, db, _, _ := newLimitedAvatars(t)
		ctx := context.Background()
		jo := mustAvatarUser(t, db)
		for range 3 {
			a.SetAvatar(ctx, jo, picture(t))
		}
		ana := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
		if _, err := a.SetAvatar(ctx, ana, picture(t)); err != nil {
			t.Fatalf("another user: %v", err)
		}
	})

	t.Run("RemovalNotLimited", func(t *testing.T) {
		a, db, _, _ := newLimitedAvatars(t)
		ctx := context.Background()
		user := mustAvatarUser(t, db)
		for range 2 {
			user, _ = a.SetAvatar(ctx, user, picture(t))
		}
		if _, err := a.SetAvatar(ctx, user, picture(t)); deploykit.ErrorCode(err) != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("err=%v, want ETOOMANYREQUESTS", err)
		}
		for range 3 {
			if _, err := a.RemoveAvatar(ctx, user); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("Refills", func(t *testing.T) {
		a, db, _, limiter := newLimitedAvatars(t)
		now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
		limiter.Now = func() time.Time { return now }
		ctx := context.Background()
		jo := mustAvatarUser(t, db)
		for range 3 {
			a.SetAvatar(ctx, jo, picture(t))
		}

		now = now.Add(time.Minute)
		if _, err := a.SetAvatar(ctx, jo, picture(t)); err != nil {
			t.Fatalf("after a minute: %v", err)
		}
		_, err := a.SetAvatar(ctx, jo, picture(t))
		if code := deploykit.ErrorCode(err); code != deploykit.ETOOMANYREQUESTS {
			t.Fatalf("code=%q, want %q", code, deploykit.ETOOMANYREQUESTS)
		}
	})
}

func newLimitedAvatars(tb testing.TB) (*deploykit.Avatars, *sqlite.DB, *countingEncoder, *inmem.RateLimiter) {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	encoder := &countingEncoder{AvatarEncoder: ximage.NewAvatarEncoder()}
	limiter := newStoppedRateLimiter()
	a := deploykit.NewAvatars(sqlite.NewUserService(db), sqlite.NewPublicFileStorage(db, "/storage/public"), encoder, limiter)
	a.UploadLimit = deploykit.Limit{Burst: 2, Every: time.Minute}
	return a, db, encoder, limiter
}

// Whatever step of a change the client hangs up at, or fails at, the
// store holds the users' avatars and nothing else. Jo starts with an
// avatar, so each upload has one to replace.
func TestAvatars_Steps(t *testing.T) {
	t.Parallel()

	failed := errors.New("disk on fire")
	cancelAt := func(at string, cancel context.CancelFunc) atStep {
		return func(step string) error {
			if strings.HasPrefix(step, at) {
				cancel()
			}
			return nil
		}
	}
	failAt := func(at string) atStep {
		return func(step string) error {
			if strings.HasPrefix(step, at) {
				return failed
			}
			return nil
		}
	}

	t.Run("CancelledBeforePut", func(t *testing.T) {
		a, db, files := newSteppedAvatars(t)
		before := mustUserWithAvatar(t, a, db)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		_, err := a.SetAvatar(withSteps(ctx, cancelAt("url", cancel)), before, strings.NewReader("picture"))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v, want context.Canceled", err)
		}
		mustAvatarKey(t, db, before.ID, before.AvatarKey)
		mustOneFilePerAvatar(t, db, files)
	})

	// From the file being stored on, hanging up changes nothing: the
	// upload ends as if the client had waited for it.
	for _, at := range []string{"put done", "swap", "swap done", "delete avatars/"} {
		t.Run("Cancelled at "+at, func(t *testing.T) {
			a, db, files := newSteppedAvatars(t)
			before := mustUserWithAvatar(t, a, db)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			user, err := a.SetAvatar(withSteps(ctx, cancelAt(at, cancel)), before, strings.NewReader("picture"))
			if err != nil {
				t.Fatal(err)
			}
			if user.AvatarKey == before.AvatarKey {
				t.Fatal("the avatar didn't change")
			}
			mustAvatarKey(t, db, before.ID, user.AvatarKey)
			mustOneFilePerAvatar(t, db, files)
		})
	}
	for _, at := range []string{"swap", "swap done", "delete avatars/"} {
		t.Run("Removal cancelled at "+at, func(t *testing.T) {
			a, db, files := newSteppedAvatars(t)
			before := mustUserWithAvatar(t, a, db)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			if _, err := a.RemoveAvatar(withSteps(ctx, cancelAt(at, cancel)), before); err != nil {
				t.Fatal(err)
			}
			mustAvatarKey(t, db, before.ID, "")
			mustOneFilePerAvatar(t, db, files)
		})
	}

	t.Run("ErrSwap", func(t *testing.T) {
		a, db, files := newSteppedAvatars(t)
		ctx := context.Background()
		before := mustUserWithAvatar(t, a, db)

		_, err := a.SetAvatar(withSteps(ctx, failAt("swap")), before, strings.NewReader("picture"))
		if !errors.Is(err, failed) {
			t.Fatalf("err=%v, want %v", err, failed)
		}
		mustAvatarKey(t, db, before.ID, before.AvatarKey)
		mustOneFilePerAvatar(t, db, files)

		_, err = a.RemoveAvatar(withSteps(ctx, failAt("swap")), before)
		if !errors.Is(err, failed) {
			t.Fatalf("remove: err=%v, want %v", err, failed)
		}
		mustAvatarKey(t, db, before.ID, before.AvatarKey)
		mustOneFilePerAvatar(t, db, files)
	})

	// A store that fails to delete the avatar replaced is the one way a
	// file outlives it: the user has the new avatar, and the old file is
	// the only one too many.
	t.Run("ErrDelete", func(t *testing.T) {
		a, db, files := newSteppedAvatars(t)
		ctx := context.Background()
		before := mustUserWithAvatar(t, a, db)

		_, err := a.SetAvatar(withSteps(ctx, failAt("delete "+before.AvatarKey)), before, strings.NewReader("picture"))
		if !errors.Is(err, failed) {
			t.Fatalf("err=%v, want %v", err, failed)
		}
		after, err := sqlite.NewUserService(db).FindUserByID(context.Background(), before.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.AvatarKey == before.AvatarKey {
			t.Fatal("the avatar didn't change")
		}
		mustOpen(t, files, after.AvatarKey)
		mustOpen(t, files, before.AvatarKey)
		if n := countFiles(t, db); n != 2 {
			t.Fatalf("files=%d, want 2: the avatar and the one it replaced", n)
		}
	})
}

// Two changes for one user, stepped by hand, each pausing where it has
// stored its file, if it uploads, and not yet swapped it in.
func TestAvatars_Interleaved(t *testing.T) {
	t.Parallel()

	upload := func(a *deploykit.Avatars) change {
		return func(ctx context.Context, user *deploykit.User) (string, error) {
			user, err := a.SetAvatar(ctx, user, strings.NewReader("picture"))
			if err != nil {
				return "", err
			}
			return user.AvatarKey, nil
		}
	}
	remove := func(a *deploykit.Avatars) change {
		return func(ctx context.Context, user *deploykit.User) (string, error) {
			user, err := a.RemoveAvatar(ctx, user)
			if err != nil {
				return "", err
			}
			return user.AvatarKey, nil
		}
	}
	for _, tt := range []struct {
		name string
		// first and second are the changes, paused in that order; between
		// runs one to its end, if any, while both are paused; firstOn
		// says whether first goes on before second.
		first, second func(*deploykit.Avatars) change
		between       func(*deploykit.Avatars) change
		firstOn       bool
		want          string // "first" or "second": whose avatar is left, or "" for none
	}{
		{name: "UploadsSwapInOrder", first: upload, second: upload, firstOn: true, want: "second"},
		{name: "UploadsSwapInReverse", first: upload, second: upload, firstOn: false, want: "first"},
		{name: "UploadBetweenUpload", first: upload, between: upload, want: "first"},
		{name: "UploadAndRemovalUploadFirst", first: upload, second: remove, firstOn: true, want: ""},
		{name: "UploadAndRemovalRemovalFirst", first: upload, second: remove, firstOn: false, want: "first"},
		{name: "RemovalBetweenUpload", first: upload, between: remove, want: "first"},
		{name: "UploadBetweenRemoval", first: remove, between: upload, want: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, db, files := newSteppedAvatars(t)
			before := mustUserWithAvatar(t, a, db)

			first := pause(t, mustCurrentUser(t, db, before.ID), "swap", tt.first(a))
			second := func() (string, error) { return "", nil }
			if tt.second != nil {
				second = pause(t, mustCurrentUser(t, db, before.ID), "swap", tt.second(a))
			}
			if tt.between != nil {
				if _, err := tt.between(a)(context.Background(), mustCurrentUser(t, db, before.ID)); err != nil {
					t.Fatal(err)
				}
			}
			keys := map[string]string{}
			order := []string{"first", "second"}
			if !tt.firstOn {
				order = []string{"second", "first"}
			}
			for _, name := range order {
				resume := map[string]func() (string, error){"first": first, "second": second}[name]
				key, err := resume()
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				keys[name] = key
			}

			want := keys[tt.want]
			if tt.want != "" && (want == "" || want == before.AvatarKey) {
				t.Fatalf("the %s change left AvatarKey=%q, want a new one", tt.want, want)
			}
			mustAvatarKey(t, db, before.ID, want)
			mustOneFilePerAvatar(t, db, files)
		})
	}
}

// Many requests at once for Jo, uploading and removing at random, some
// hanging up at a random step, and some for Ana alongside: in the end,
// each has at most one file, and it is their avatar.
func TestAvatars_Attack(t *testing.T) {
	t.Parallel()

	a, db, files := newSteppedAvatars(t)
	// The upload limit isn't what this tests: these requests are many
	// more than it lets through.
	a.UploadLimit = deploykit.Limit{Burst: 1 << 20, Every: time.Nanosecond}
	jo := MustCreateUser(t, context.Background(), db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
	ana := MustCreateUser(t, context.Background(), db, &deploykit.User{Name: "Ana", Email: "ana@example.com"})
	steps := []string{"url", "put", "put done", "swap", "swap done", "delete"}

	var wg sync.WaitGroup
	for g := range 12 {
		id := jo.ID
		if g%4 == 3 {
			id = ana.ID
		}
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(g), 1))
			for range 25 {
				user, err := sqlite.NewUserService(db).FindUserByID(context.Background(), id)
				if err != nil {
					t.Error(err)
					return
				}
				ctx, cancel := context.WithCancel(context.Background())
				switch r.IntN(4) {
				case 0: // hang up at a step
					at := steps[r.IntN(len(steps))]
					ctx = withSteps(ctx, func(step string) error {
						if strings.HasPrefix(step, at) {
							cancel()
						}
						return nil
					})
				case 1: // hang up at a moment
					time.AfterFunc(time.Duration(r.IntN(2000))*time.Microsecond, cancel)
				}
				if r.IntN(3) == 0 {
					_, err = a.RemoveAvatar(ctx, user)
				} else {
					_, err = a.SetAvatar(ctx, user, strings.NewReader("picture"))
				}
				cancel()
				if err != nil && !errors.Is(err, context.Canceled) {
					t.Errorf("change: %v", err)
				}
			}
		})
	}
	wg.Wait()
	mustOneFilePerAvatar(t, db, files)
}

// atStep is a hook a test puts in a change's context. The stand-ins
// around the services call it with the name of each step before the step
// runs: "url", "put", "swap" and "delete" and the key; and with the name
// and " done" after. An error from it fails the step instead of running
// it.
type atStep func(step string) error

type atStepKey struct{}

func withSteps(ctx context.Context, at atStep) context.Context {
	return context.WithValue(ctx, atStepKey{}, at)
}

func step(ctx context.Context, name string) error {
	if at, ok := ctx.Value(atStepKey{}).(atStep); ok {
		return at(name)
	}
	return nil
}

type steppedUsers struct{ deploykit.UserService }

func (s steppedUsers) SetUserAvatar(ctx context.Context, id deploykit.UserID, key, url string) (*deploykit.User, string, error) {
	if err := step(ctx, "swap"); err != nil {
		return nil, "", err
	}
	user, replaced, err := s.UserService.SetUserAvatar(ctx, id, key, url)
	step(ctx, "swap done")
	return user, replaced, err
}

type steppedFiles struct{ deploykit.FileStorage }

func (f steppedFiles) URL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if err := step(ctx, "url"); err != nil {
		return "", err
	}
	return f.FileStorage.URL(ctx, key, ttl)
}

func (f steppedFiles) Put(ctx context.Context, key string, r io.Reader, info deploykit.FileInfo) error {
	if err := step(ctx, "put"); err != nil {
		return err
	}
	err := f.FileStorage.Put(ctx, key, r, info)
	step(ctx, "put done")
	return err
}

func (f steppedFiles) Delete(ctx context.Context, key string) error {
	if err := step(ctx, "delete "+key); err != nil {
		return err
	}
	err := f.FileStorage.Delete(ctx, key)
	step(ctx, "delete "+key+" done")
	return err
}

type plainEncoder struct{}

func (plainEncoder) EncodeAvatar(src []byte) ([]byte, string, error) {
	return src, "image/jpeg", nil
}

func newSteppedAvatars(tb testing.TB) (*deploykit.Avatars, *sqlite.DB, deploykit.FileStorage) {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	files := sqlite.NewPublicFileStorage(db, "/storage/public")
	return deploykit.NewAvatars(steppedUsers{sqlite.NewUserService(db)}, steppedFiles{files}, plainEncoder{}, newStoppedRateLimiter()), db, files
}

func mustUserWithAvatar(tb testing.TB, a *deploykit.Avatars, db *sqlite.DB) *deploykit.User {
	tb.Helper()
	user, err := a.SetAvatar(context.Background(), mustAvatarUser(tb, db), strings.NewReader("picture"))
	if err != nil {
		tb.Fatal(err)
	}
	return user
}

func mustCurrentUser(tb testing.TB, db *sqlite.DB, id deploykit.UserID) *deploykit.User {
	tb.Helper()
	user, err := sqlite.NewUserService(db).FindUserByID(context.Background(), id)
	if err != nil {
		tb.Fatal(err)
	}
	return user
}

// change is an avatar change, made as user, that returns the key it
// leaves the user with.
type change func(ctx context.Context, user *deploykit.User) (string, error)

// pause runs change as user in a goroutine and returns once it reaches
// step, where it waits. The function returned lets it go on, waits for it
// to end, and returns what it returned.
func pause(tb testing.TB, user *deploykit.User, at string, change change) func() (string, error) {
	tb.Helper()
	type result struct {
		key string
		err error
	}
	reached, goOn, done := make(chan struct{}), make(chan struct{}), make(chan result, 1)
	ctx := withSteps(context.Background(), func(step string) error {
		if step == at {
			close(reached)
			<-goOn
		}
		return nil
	})
	go func() {
		key, err := change(ctx, user)
		done <- result{key, err}
	}()
	select {
	case <-reached:
	case r := <-done:
		tb.Fatalf("ended before %s: %v", at, r.err)
	}
	return func() (string, error) {
		close(goOn)
		r := <-done
		return r.key, r.err
	}
}

func mustOneFilePerAvatar(tb testing.TB, db *sqlite.DB, files deploykit.FileStorage) {
	tb.Helper()
	users, _, err := sqlite.NewUserService(db).FindUsers(context.Background(), deploykit.UserFilter{})
	if err != nil {
		tb.Fatal(err)
	}
	avatars := 0
	for _, user := range users {
		if user.AvatarKey != "" {
			avatars++
			mustOpen(tb, files, user.AvatarKey)
		}
	}
	if n := countFiles(tb, db); n != avatars {
		tb.Fatalf("files=%d, but %d users have an avatar", n, avatars)
	}
}

// countFiles counts the stored files, as FileStorage can't list them:
// with a read of the files table, as TestSchema reads the schema.
func countFiles(tb testing.TB, db *sqlite.DB) int {
	tb.Helper()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&n); err != nil {
		tb.Fatal(err)
	}
	return n
}

func mustOpen(tb testing.TB, files deploykit.FileStorage, key string) {
	tb.Helper()
	rc, _, err := files.Open(context.Background(), key)
	if err != nil {
		tb.Fatalf("open %s: %v", key, err)
	}
	rc.Close()
}

func mustAvatarKey(tb testing.TB, db *sqlite.DB, id deploykit.UserID, want string) {
	tb.Helper()
	user, err := sqlite.NewUserService(db).FindUserByID(context.Background(), id)
	if err != nil {
		tb.Fatal(err)
	}
	if user.AvatarKey != want {
		tb.Fatalf("AvatarKey=%q, want %q", user.AvatarKey, want)
	}
}

type countingEncoder struct {
	deploykit.AvatarEncoder
	encodes atomic.Int32
}

func (e *countingEncoder) EncodeAvatar(src []byte) ([]byte, string, error) {
	e.encodes.Add(1)
	return e.AvatarEncoder.EncodeAvatar(src)
}

type recordingFiles struct {
	deploykit.FileStorage
	puts []string
}

func (f *recordingFiles) Put(ctx context.Context, key string, r io.Reader, info deploykit.FileInfo) error {
	f.puts = append(f.puts, key)
	return f.FileStorage.Put(ctx, key, r, info)
}

type endless struct{ n int64 }

func (r *endless) Read(p []byte) (int, error) {
	clear(p)
	r.n += int64(len(p))
	return len(p), nil
}

func newAvatars(tb testing.TB) (*deploykit.Avatars, *sqlite.DB, *recordingFiles, *countingEncoder) {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	files := &recordingFiles{FileStorage: sqlite.NewPublicFileStorage(db, "/storage/public")}
	encoder := &countingEncoder{AvatarEncoder: ximage.NewAvatarEncoder()}
	return deploykit.NewAvatars(sqlite.NewUserService(db), files, encoder, newStoppedRateLimiter()), db, files, encoder
}

func mustAvatarUser(tb testing.TB, db *sqlite.DB) *deploykit.User {
	tb.Helper()
	return MustCreateUser(tb, context.Background(), db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
}

func mustPicture(tb testing.TB, contentType string, w, h int) []byte {
	tb.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 200, uint8(255 - 128*(x*2/w))})
		}
	}
	var buf bytes.Buffer
	var err error
	if contentType == "image/png" {
		err = png.Encode(&buf, m)
	} else {
		for i := 3; i < len(m.Pix); i += 4 {
			m.Pix[i] = 255
		}
		err = jpeg.Encode(&buf, m, nil)
	}
	if err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func mustStoredAvatar(tb testing.TB, files deploykit.FileStorage, key, contentType string) {
	tb.Helper()
	rc, info, err := files.Open(context.Background(), key)
	if err != nil {
		tb.Fatal(err)
	}
	defer rc.Close()
	if info.ContentType != contentType {
		tb.Fatalf("ContentType=%q, want %q", info.ContentType, contentType)
	}
	config, format, err := image.DecodeConfig(rc)
	if err != nil {
		tb.Fatal(err)
	}
	if "image/"+format != contentType || config.Width != deploykit.AvatarSize || config.Height != deploykit.AvatarSize {
		tb.Fatalf("stored %s %dx%d, want %s %dx%d", format, config.Width, config.Height, contentType, deploykit.AvatarSize, deploykit.AvatarSize)
	}
}

func mustNoFile(tb testing.TB, files deploykit.FileStorage, key string) {
	tb.Helper()
	_, _, err := files.Open(context.Background(), key)
	if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
		tb.Fatalf("open %s: code=%q, want %q", key, code, deploykit.ENOTFOUND)
	}
}

func mustFileURL(tb testing.TB, files deploykit.FileStorage, key string) string {
	tb.Helper()
	u, err := files.URL(context.Background(), key, 0)
	if err != nil {
		tb.Fatal(err)
	}
	return u
}

func mustNothingDone(tb testing.TB, files *recordingFiles, encoder *countingEncoder) {
	tb.Helper()
	if n := encoder.encodes.Load(); n != 0 {
		tb.Fatalf("encodes=%d, want 0", n)
	}
	if len(files.puts) != 0 {
		tb.Fatalf("puts=%q, want none", files.puts)
	}
}
