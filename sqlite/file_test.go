package sqlite_test

import (
	"bytes"
	"context"
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestFileStorage_Put(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		MustPutFile(t, ctx, s, "avatars/a.png", "image/png", "png bytes")
		data, info := MustOpenFile(t, ctx, s, "avatars/a.png")
		if data != "png bytes" || info.ContentType != "image/png" || info.Size != 9 {
			t.Fatalf("got %q %+v, want the file put", data, info)
		}
	})

	t.Run("Replaces", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		MustPutFile(t, ctx, s, "a", "text/plain", "first")
		MustPutFile(t, ctx, s, "a", "application/json", "{}")
		if data, info := MustOpenFile(t, ctx, s, "a"); data != "{}" || info.ContentType != "application/json" {
			t.Fatalf("got %q %+v, want the second file", data, info)
		}
	})

	t.Run("Empty", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		if err := s.Put(ctx, "empty", strings.NewReader(""), deploykit.FileInfo{}); err != nil {
			t.Fatal(err)
		}
		if data, info := MustOpenFile(t, ctx, s, "empty"); data != "" || info.Size != 0 || info.ContentType != "application/octet-stream" {
			t.Fatalf("got %q %+v, want an empty application/octet-stream", data, info)
		}
	})

	// A file in one store is not in the other under the same key, so the
	// public store can't serve a private file.
	t.Run("StoresApart", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		public := sqlite.NewPublicFileStorage(db, "/files/public")
		private := sqlite.NewPrivateFileStorage(db, "/files/private", MustNewFileURLSigner(t))
		ctx := context.Background()

		MustPutFile(t, ctx, private, "secret", "text/plain", "private")
		if _, _, err := public.Open(ctx, "secret"); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("public Open=%v, want ENOTFOUND", err)
		}
		MustPutFile(t, ctx, public, "secret", "text/plain", "public")
		if data, _ := MustOpenFile(t, ctx, private, "secret"); data != "private" {
			t.Fatalf("private file=%q after a public Put of its key, want it unchanged", data)
		}
	})

	// The file is read before the write transaction begins, so a slow
	// upload doesn't hold the writer: here, a reader that itself writes
	// would wait for the writer forever, until WriteTimeout.
	t.Run("ReadsBeforeWriting", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		db.WriteTimeout = time.Minute
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		r := &funcReader{r: strings.NewReader("data"), before: func() error {
			return s.Put(ctx, "other", strings.NewReader("x"), deploykit.FileInfo{Size: 1})
		}}
		if err := s.Put(ctx, "a", r, deploykit.FileInfo{Size: 4}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrTooLarge", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		s.MaxSize = 4
		ctx := context.Background()

		err := s.Put(ctx, "a", strings.NewReader("12345"), deploykit.FileInfo{Size: 5})
		if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != "File too large." {
			t.Fatalf("Put=%v, want EINVALID File too large.", err)
		}
		MustPutFile(t, ctx, s, "b", "text/plain", "1234")
	})

	t.Run("ErrSizeMismatch", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		for _, tt := range []struct {
			data string
			want string
		}{
			{"123", "File shorter than its size."},
			{"", "File shorter than its size."},
			{"12345", "File longer than its size."},
		} {
			err := s.Put(ctx, "a", strings.NewReader(tt.data), deploykit.FileInfo{Size: 4})
			if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != tt.want {
				t.Errorf("Put(%q) of size 4=%v, want EINVALID %q", tt.data, err, tt.want)
			}
		}
		if _, _, err := s.Open(ctx, "a"); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("Open=%v, want ENOTFOUND: nothing stored", err)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		if err := s.Put(ctx, "../a", strings.NewReader(""), deploykit.FileInfo{}); deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("Put of a bad key=%v, want EINVALID", err)
		}
		if err := s.Put(ctx, "a", strings.NewReader(""), deploykit.FileInfo{ContentType: "nope"}); deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("Put of a bad content type=%v, want EINVALID", err)
		}
	})
}

func TestFileStorage_Open(t *testing.T) {
	t.Parallel()

	// Open keeps the driver's buffer instead of copying it, so a later
	// Open, on the same connection, must not write over an earlier file.
	t.Run("KeepsEarlierFile", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()
		MustPutFile(t, ctx, s, "a", "text/plain", strings.Repeat("a", 64<<10))
		MustPutFile(t, ctx, s, "b", "text/plain", strings.Repeat("b", 64<<10))

		rc, _, err := s.Open(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		for range 10 {
			MustOpenFile(t, ctx, s, "b")
		}
		data, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != strings.Repeat("a", 64<<10) {
			t.Fatal("file a changed after opening b")
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		_, _, err := sqlite.NewPublicFileStorage(db, "/files").Open(context.Background(), "missing")
		if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "File not found." {
			t.Fatalf("Open=%v, want ENOTFOUND File not found.", err)
		}
	})

	t.Run("ErrInvalidKey", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		_, _, err := sqlite.NewPublicFileStorage(db, "/files").Open(context.Background(), "a/../../b")
		if deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("Open=%v, want EINVALID", err)
		}
	})
}

func TestFileStorage_Delete(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		s := sqlite.NewPublicFileStorage(db, "/files")
		ctx := context.Background()

		MustPutFile(t, ctx, s, "a", "text/plain", "a")
		MustPutFile(t, ctx, s, "b", "text/plain", "b")
		if err := s.Delete(ctx, "a"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Open(ctx, "a"); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("Open after Delete=%v, want ENOTFOUND", err)
		}
		if data, _ := MustOpenFile(t, ctx, s, "b"); data != "b" {
			t.Fatalf("other file=%q, want it kept", data)
		}
	})

	t.Run("Missing", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		if err := sqlite.NewPublicFileStorage(db, "/files").Delete(context.Background(), "missing"); err != nil {
			t.Fatalf("Delete of a missing file=%v, want nil", err)
		}
	})
}

func TestFileStorage_URL(t *testing.T) {
	t.Parallel()

	t.Run("Public", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		got, err := sqlite.NewPublicFileStorage(db, "/storage/public").URL(context.Background(), "avatars/a.png", 0)
		if err != nil {
			t.Fatal(err)
		}
		if want := "/storage/public/avatars/a.png"; got != want {
			t.Fatalf("URL=%q, want %q", got, want)
		}
	})

	t.Run("Private", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		signer := MustNewFileURLSigner(t)
		got, err := sqlite.NewPrivateFileStorage(db, "/storage/private", signer).URL(context.Background(), "backups/a.tar", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatal(err)
		}
		if want := "/storage/private/backups/a.tar"; u.Path != want {
			t.Fatalf("URL path=%q, want %q", u.Path, want)
		}
		if _, err := signer.Verify(u.Path, u.Query()); err != nil {
			t.Fatalf("URL=%q doesn't verify: %v", got, err)
		}
	})

	t.Run("ErrPrivateTTL", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		_, err := sqlite.NewPrivateFileStorage(db, "/files", MustNewFileURLSigner(t)).URL(context.Background(), "a", 0)
		if deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("URL=%v, want EINVALID", err)
		}
	})

	t.Run("ErrPrivateTTLTooLong", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		_, err := sqlite.NewPrivateFileStorage(db, "/files", MustNewFileURLSigner(t)).URL(context.Background(), "a", deploykit.MaxFileURLTTL+time.Second)
		if deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("URL=%v, want EINVALID", err)
		}
	})

	t.Run("ErrNoSigner", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("NewPrivateFileStorage took no signer")
			}
		}()
		sqlite.NewPrivateFileStorage(sqlitetest.MustOpenDB(t), "/files", nil)
	})

	t.Run("ErrInvalidKey", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		_, err := sqlite.NewPublicFileStorage(db, "/files").URL(context.Background(), "a b", 0)
		if deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("URL=%v, want EINVALID", err)
		}
	})
}

func MustPutFile(tb testing.TB, ctx context.Context, s deploykit.FileStorage, key, contentType, data string) {
	tb.Helper()
	info := deploykit.FileInfo{ContentType: contentType, Size: int64(len(data))}
	if err := s.Put(ctx, key, strings.NewReader(data), info); err != nil {
		tb.Fatal(err)
	}
}

func MustOpenFile(tb testing.TB, ctx context.Context, s deploykit.FileStorage, key string) (string, deploykit.FileInfo) {
	tb.Helper()
	rc, info, err := s.Open(ctx, key)
	if err != nil {
		tb.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		tb.Fatal(err)
	}
	return string(data), info
}

func MustNewFileURLSigner(tb testing.TB) *deploykit.FileURLSigner {
	tb.Helper()
	signer, err := deploykit.NewFileURLSigner(bytes.Repeat([]byte{7}, deploykit.MinFileURLKeyLen))
	if err != nil {
		tb.Fatal(err)
	}
	signer.Now = func() time.Time { return time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC) }
	return signer
}

type funcReader struct {
	r      io.Reader
	before func() error
	called bool
}

func (f *funcReader) Read(p []byte) (int, error) {
	if !f.called {
		f.called = true
		if err := f.before(); err != nil {
			return 0, err
		}
	}
	return f.r.Read(p)
}

var fileSizes = []struct {
	name string
	size int
}{
	{"4KiB", 4 << 10},
	{"64KiB", 64 << 10},
	{"1MiB", 1 << 20},
	{"8MiB", 8 << 20},
}

func BenchmarkFileStorage_Put(b *testing.B) {
	for _, fs := range fileSizes {
		b.Run(fs.name, func(b *testing.B) {
			db := sqlitetest.MustOpenDB(b)
			s := sqlite.NewPublicFileStorage(db, "/files")
			ctx := context.Background()
			data := bytes.Repeat([]byte{'x'}, fs.size)
			info := deploykit.FileInfo{ContentType: "image/png", Size: int64(fs.size)}
			r := bytes.NewReader(data)

			b.SetBytes(int64(fs.size))
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				r.Reset(data)
				// A new key each time, as uploads get, so the database grows
				// as it would.
				if err := s.Put(ctx, "f/"+strconv.Itoa(i), r, info); err != nil {
					b.Fatal(err)
				}
				i++
			}
		})
	}
}

func BenchmarkFileStorage_Open(b *testing.B) {
	for _, fs := range fileSizes {
		b.Run(fs.name, func(b *testing.B) {
			s, ctx := mustBenchFile(b, fs.size)
			b.SetBytes(int64(fs.size))
			b.ReportAllocs()
			for b.Loop() {
				mustDrainFile(b, ctx, s)
			}
		})
	}
}

func BenchmarkFileStorage_OpenParallel(b *testing.B) {
	for _, fs := range fileSizes[:2] {
		b.Run(fs.name, func(b *testing.B) {
			s, ctx := mustBenchFile(b, fs.size)
			b.SetBytes(int64(fs.size))
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					mustDrainFile(b, ctx, s)
				}
			})
		})
	}
}

func mustBenchFile(b *testing.B, size int) (*sqlite.FileStorage, context.Context) {
	b.Helper()
	db := sqlitetest.MustOpenDB(b)
	s := sqlite.NewPublicFileStorage(db, "/files")
	ctx := context.Background()
	MustPutFile(b, ctx, s, "f", "image/png", strings.Repeat("x", size))
	return s, ctx
}

func mustDrainFile(b *testing.B, ctx context.Context, s *sqlite.FileStorage) {
	rc, _, err := s.Open(ctx, "f")
	if err != nil {
		b.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, rc); err != nil {
		b.Fatal(err)
	}
	rc.Close()
}
