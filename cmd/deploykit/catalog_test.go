package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type catalogBody struct {
	Categories []struct{ ID, Title string }
	Templates  []templateBody
}

type templateBody struct {
	Slug, Name, Readme, CategoryTitle string
	LogoURL, LogoDarkURL              string
	Services                          []struct{ Name, About, Image string }
}

func TestCatalog(t *testing.T) {
	t.Parallel()
	url, dataDir := startServer(t, "--catalog-url", mustCatalogURL(t, "../../catalog/testdata"))
	mustCreateUserWithPassword(t, dataDir, "ada@example.com", "correct-horse")
	client := mustLogIn(t, url, "ada@example.com", "correct-horse")

	var list catalogBody
	mustDecode(t, mustDo(t, client, "GET", url+"/api/catalog", ""), &list)
	bySlug := map[string]templateBody{}
	for _, tmpl := range list.Templates {
		bySlug[tmpl.Slug] = tmpl
	}
	ghost, ok := bySlug["ghost"]
	if !ok || len(ghost.Services) == 0 || len(list.Categories) == 0 {
		t.Fatalf("catalog = %+v, want ghost with its services, and categories", list)
	}
	if services := bySlug["plausible"].Services; len(services) == 0 || services[0].About == "" || services[0].Image == "" {
		t.Fatalf("plausible's services = %+v, want what each is and its image", services)
	}

	t.Run("View", func(t *testing.T) {
		t.Parallel()
		var tmpl templateBody
		mustDecode(t, mustDo(t, client, "GET", url+"/api/catalog/ghost", ""), &tmpl)
		if tmpl.Name != "Ghost" || tmpl.Readme == "" || tmpl.CategoryTitle == "" || tmpl.LogoURL != ghost.LogoURL {
			t.Fatalf("template = %+v", tmpl)
		}
	})

	t.Run("Logo", func(t *testing.T) {
		t.Parallel()
		resp := mustDo(t, client, "GET", url+ghost.LogoURL, "")
		if resp.StatusCode != http.StatusOK || !strings.Contains(mustBody(t, resp), "<svg") {
			t.Fatalf("status = %d, want an SVG", resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "sandbox") || !strings.Contains(got, "default-src 'none'") {
			t.Fatalf("Content-Security-Policy = %q, so a logo opened as a page could run scripts", got)
		}
		if got := resp.Header.Get("Cache-Control"); !strings.Contains(got, "immutable") {
			t.Fatalf("Cache-Control = %q, want immutable", got)
		}
	})

	t.Run("OldLogoVersionIsNotCached", func(t *testing.T) {
		t.Parallel()
		resp := mustDo(t, client, "GET", url+"/api/catalog/ghost/logo?v=old", "")
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("Cache-Control = %q, want no-cache", got)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{"/api/catalog/nope", "/api/catalog/nope/logo"} {
			mustError(t, mustDo(t, client, "GET", url+path, ""), http.StatusNotFound, "The catalog has no app with this name.")
		}
	})

	t.Run("ErrLoggedOut", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{"/api/catalog", "/api/catalog/ghost", "/api/catalog/ghost/logo"} {
			if resp := mustDo(t, newClient(t), "GET", url+path, ""); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("GET %s = %d, want 401", path, resp.StatusCode)
			}
		}
	})
}

func TestCatalog_ErrUnreachable(t *testing.T) {
	t.Parallel()
	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "ada@example.com", "correct-horse")
	client := mustLogIn(t, url, "ada@example.com", "correct-horse")
	mustError(t, mustDo(t, client, "GET", url+"/api/catalog", ""), http.StatusConflict, "The app catalog couldn't be downloaded. deploykit tries again every minute.")
}

func mustCatalogURL(tb testing.TB, dir string) string {
	tb.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := zw.AddFS(os.DirFS(dir)); err != nil {
		tb.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) }))
	tb.Cleanup(srv.Close)
	return srv.URL
}
