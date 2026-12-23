package catalog_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
)

func TestCatalogService(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		repo := newRepository(t, newFS())
		s := openService(t, repo.url, tempFile(t))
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

	t.Run("SkipsAppItCannotRead", func(t *testing.T) {
		t.Parallel()
		fsys := newFS()
		fsys["apps/newer/deploykit.yaml"] = &fstest.MapFile{Data: []byte("manifest: 2\n")}
		s := openService(t, newRepository(t, fsys).url, tempFile(t))
		list, err := s.FindCatalog(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := slugs(list); !slices.Equal(got, []string{"notes"}) {
			t.Fatalf("templates = %v, want [notes]", got)
		}
	})

	t.Run("KeepsLastDownloadAcrossRestart", func(t *testing.T) {
		t.Parallel()
		repo, file := newRepository(t, newFS()), tempFile(t)
		mustFind(t, openService(t, repo.url, file))
		repo.close()
		mustFind(t, openService(t, repo.url, file))
	})

	t.Run("KeepsLastCatalogWhenNextIsBroken", func(t *testing.T) {
		t.Parallel()
		repo := newRepository(t, newFS())
		s := openService(t, repo.url, tempFile(t))
		mustFind(t, s)
		repo.set([]byte("not a zip"))
		repo.awaitRequests(t, 2)
		mustFind(t, s)
	})

	t.Run("PicksUpChange", func(t *testing.T) {
		t.Parallel()
		fsys := newFS()
		repo := newRepository(t, fsys)
		s := openService(t, repo.url, tempFile(t))
		mustFind(t, s)
		for name, f := range newFS() {
			if rest, ok := strings.CutPrefix(name, "apps/notes/"); ok {
				fsys["apps/other/"+rest] = f
			}
		}
		repo.set(mustZip(t, fsys))
		deadline := time.Now().Add(5 * time.Second)
		for len(mustFind(t, s).Templates) != 2 {
			if time.Now().After(deadline) {
				t.Fatal("the new app never showed up")
			}
			time.Sleep(5 * time.Millisecond)
		}
	})

	t.Run("UnchangedIsNotSentAgain", func(t *testing.T) {
		t.Parallel()
		repo := newRepository(t, newFS())
		openService(t, repo.url, tempFile(t))
		repo.awaitRequests(t, 3)
		if n := repo.sentCount(); n != 1 {
			t.Fatalf("sent the archive %d times, want 1", n)
		}
	})

	t.Run("ErrNeverDownloaded", func(t *testing.T) {
		t.Parallel()
		repo := newRepository(t, newFS())
		repo.close()
		s := openService(t, repo.url, tempFile(t))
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
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	s := openService(t, srv.URL, tempFile(t))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.FindCatalog(ctx); err == nil {
		t.Fatal("found a catalog before it was downloaded")
	}
}

type repository struct {
	url   string
	close func()

	mu       sync.Mutex
	archive  []byte
	requests int
	sent     int
}

func newRepository(tb testing.TB, fsys fstest.MapFS) *repository {
	tb.Helper()
	repo := &repository{archive: mustZip(tb, fsys)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		repo.mu.Lock()
		defer repo.mu.Unlock()
		repo.requests++
		etag := `"` + deploykit.HashToken(string(repo.archive)) + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		repo.sent++
		w.Header().Set("ETag", etag)
		w.Write(repo.archive)
	}))
	repo.url, repo.close = srv.URL, srv.Close
	tb.Cleanup(srv.Close)
	return repo
}

func (r *repository) set(archive []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.archive, r.requests = archive, 0
}

func (r *repository) sentCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sent
}

func (r *repository) awaitRequests(tb testing.TB, n int) {
	tb.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.mu.Lock()
		got := r.requests
		r.mu.Unlock()
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			tb.Fatalf("got %d requests, want %d", got, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func openService(tb testing.TB, url, file string) *catalog.CatalogService {
	tb.Helper()
	s := catalog.NewCatalogService(url, file)
	s.Interval, s.RetryInterval = 10*time.Millisecond, 10*time.Millisecond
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
