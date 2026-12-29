package catalog_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
)

func TestCatalogService(t *testing.T) {
	t.Parallel()

	test := func(name string, f func(t *testing.T, file string)) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := tempFile(t)
			synctest.Test(t, func(t *testing.T) { f(t, file) })
		})
	}

	test("OK", func(t *testing.T, file string) {
		s := openService(t, newRepository(t, newFS()), file)
		list, err := s.FindCatalog(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := slugs(list); !slices.Equal(got, []string{"notes"}) {
			t.Fatalf("templates = %v, want [notes]", got)
		}
		if got := list.CategoryTitle(list.Templates[0].Category); got == "" {
			t.Fatal("the app's category has no title")
		}
	})

	test("SkipsAppItCannotRead", func(t *testing.T, file string) {
		fsys := newFS()
		fsys["apps/newer/deploykit.yaml"] = &fstest.MapFile{Data: []byte("manifest: 2\n")}
		s := openService(t, newRepository(t, fsys), file)
		list, err := s.FindCatalog(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := slugs(list); !slices.Equal(got, []string{"notes"}) {
			t.Fatalf("templates = %v, want [notes]", got)
		}
	})

	test("KeepsLastDownloadAcrossRestart", func(t *testing.T, file string) {
		first := openService(t, newRepository(t, newFS()), file)
		mustFind(t, first)
		if err := first.Close(); err != nil {
			t.Fatal(err)
		}
		mustFind(t, openService(t, unreachable, file))
	})

	test("KeepsLastCatalogWhenNextIsBroken", func(t *testing.T, file string) {
		repo := newRepository(t, newFS())
		s := openService(t, repo, file)
		mustFind(t, s)
		repo.set([]byte("not a zip"))
		time.Sleep(s.Interval + s.RetryInterval)
		synctest.Wait()
		if repo.requests != 2 {
			t.Fatalf("got %d requests, want 2", repo.requests)
		}
		mustFind(t, s)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		mustFind(t, openService(t, unreachable, file))
	})

	test("PicksUpChange", func(t *testing.T, file string) {
		fsys := newFS()
		repo := newRepository(t, fsys)
		s := openService(t, repo, file)
		mustFind(t, s)
		for name, f := range newFS() {
			if rest, ok := strings.CutPrefix(name, "apps/notes/"); ok {
				fsys["apps/other/"+rest] = f
			}
		}
		repo.set(mustZip(t, fsys))
		time.Sleep(s.Interval)
		synctest.Wait()
		if n := len(mustFind(t, s).Templates); n != 2 {
			t.Fatalf("%d apps, want the new one too", n)
		}
	})

	test("ErrNeverDownloaded", func(t *testing.T, file string) {
		s := openService(t, unreachable, file)
		if _, err := s.FindCatalog(t.Context()); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("err = %v, want ECONFLICT", err)
		}
	})

	t.Run("ErrURL", func(t *testing.T) {
		t.Parallel()
		for _, url := range []string{"", "catalog.zip", "file:///catalog.zip", "https://"} {
			if err := catalog.NewCatalogService(url, tempFile(t)).Open(); err == nil {
				t.Errorf("opened %q", url)
			}
		}
	})
}

func TestCatalogService_FindCatalog_GivesUpWithRequest(t *testing.T) {
	t.Parallel()
	file := tempFile(t)
	synctest.Test(t, func(t *testing.T) {
		s := openService(t, neverAnswers, file)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := s.FindCatalog(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want %v", err, context.DeadlineExceeded)
		}
	})
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var unreachable = transport(func(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
})

var neverAnswers = transport(func(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
})

type repository struct {
	mu       sync.Mutex
	archive  []byte
	requests int
}

func newRepository(tb testing.TB, fsys fstest.MapFS) *repository {
	tb.Helper()
	return &repository{archive: mustZip(tb, fsys)}
}

func (r *repository) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests++
	w := httptest.NewRecorder()
	w.Write(r.archive)
	return w.Result(), nil
}

func (r *repository) set(archive []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.archive, r.requests = archive, 0
}

func openService(tb testing.TB, repo http.RoundTripper, file string) *catalog.CatalogService {
	tb.Helper()
	s := catalog.NewCatalogService("https://catalog.example.com/main.zip", file)
	s.SetTransport(repo)
	if err := s.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	return s
}

func tempFile(tb testing.TB) string {
	tb.Helper()
	return filepath.Join(tb.TempDir(), "catalog.zip")
}

func mustFind(tb testing.TB, s *catalog.CatalogService) *deploykit.Catalog {
	tb.Helper()
	list, err := s.FindCatalog(tb.Context())
	if err != nil {
		tb.Fatal(err)
	}
	return list
}

func mustZip(tb testing.TB, fsys fstest.MapFS) []byte {
	tb.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, f := range fsys {
		w, err := zw.Create("catalog-main/" + name)
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := w.Write(f.Data); err != nil {
			tb.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func slugs(list *deploykit.Catalog) []string {
	var got []string
	for _, t := range list.Templates {
		got = append(got, t.Slug)
	}
	return got
}
