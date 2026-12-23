package http

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandleUI(t *testing.T) {
	t.Parallel()

	dist := fstest.MapFS{
		"index.html":          {Data: []byte("<html>app</html>")},
		"assets/index-ab1.js": {Data: []byte("console.log(1)")},
		"favicon.svg":         {Data: []byte("<svg/>")},
		".gitkeep":            {Data: nil},
	}
	h := handleUI(slog.New(slog.NewTextHandler(io.Discard, nil)), dist)
	const page = "text/html"
	for _, tt := range []struct {
		name, method, path, accept string
		status                     int
		body, cache                string
	}{
		{"Root", "GET", "/", page, 200, "<html>app</html>", "no-cache"},
		{"AppRoute", "GET", "/servers/srv_1", page, 200, "<html>app</html>", "no-cache"},
		{"AppRouteWithDot", "GET", "/sites/example.com", page, 200, "<html>app</html>", "no-cache"},
		{"IndexByName", "GET", "/index.html", page, 200, "<html>app</html>", "no-cache"},
		{"Asset", "GET", "/assets/index-ab1.js", "*/*", 200, "console.log(1)", "public, max-age=31536000, immutable"},
		{"OtherFile", "GET", "/favicon.svg", "*/*", 200, "<svg/>", "no-cache"},
		{"Head", "HEAD", "/login", page, 200, "", "no-cache"},
		{"MissingAsset", "GET", "/assets/index-old.js", "*/*", 404, "404 page not found\n", ""},
		{"MissingAssetNavigation", "GET", "/assets/index-old.js", page, 404, "404 page not found\n", ""},
		{"MissingFile", "GET", "/favicon.ico", "image/*", 404, "404 page not found\n", ""},
		{"Dotfile", "GET", "/.gitkeep", "*/*", 404, "404 page not found\n", ""},
		{"DirIsApp", "GET", "/assets", page, 200, "<html>app</html>", "no-cache"},
		{"TraversalStaysInside", "GET", "/../../etc/passwd", page, 200, "<html>app</html>", "no-cache"},
		{"Post", "POST", "/login", page, 404, `{"error":{"code":"not_found","message":"Not found."}}` + "\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, nil)
			r.Header.Set("Accept", tt.accept)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.status || w.Body.String() != tt.body {
				t.Fatalf("status=%d body=%q, want %d %q", w.Code, w.Body.String(), tt.status, tt.body)
			}
			if got := w.Header().Get("Cache-Control"); got != tt.cache {
				t.Fatalf("Cache-Control=%q, want %q", got, tt.cache)
			}
			if tt.status == 200 {
				const csp = "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
				if got := w.Header().Get("Content-Security-Policy"); got != csp {
					t.Fatalf("CSP=%q, want %q", got, csp)
				}
				if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
					t.Fatalf("X-Content-Type-Options=%q, want nosniff", got)
				}
			}
		})
	}

	r := httptest.NewRequest("GET", "/sites/example.com", nil)
	r.Header.Set("Sec-Fetch-Dest", "script")
	r.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("script request for a dotted path: status=%d, want 404", w.Code)
	}
}

func TestHandleUI_GzipAndETag(t *testing.T) {
	t.Parallel()

	js := strings.Repeat("console.log('deploykit');\n", 200)
	h := handleUI(slog.New(slog.NewTextHandler(io.Discard, nil)), fstest.MapFS{
		"index.html":          {Data: []byte("<html>app</html>")},
		"assets/index-ab1.js": {Data: []byte(js)},
	})
	do := func(header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/assets/index-ab1.js", nil)
		for i := 0; i < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := do("Accept-Encoding", "br, gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("Content-Encoding=%q Vary=%q, want gzip", w.Header().Get("Content-Encoding"), w.Header().Get("Vary"))
	}
	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(zr); string(b) != js {
		t.Fatal("gzipped body differs from the file")
	}
	if got := do("Accept-Encoding", "gzip;q=0").Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("gzip;q=0: Content-Encoding=%q, want none", got)
	}
	plain := do()
	if plain.Header().Get("Content-Encoding") != "" || plain.Body.String() != js {
		t.Fatal("no Accept-Encoding: want the plain file")
	}
	if got := do("If-None-Match", plain.Header().Get("ETag")).Code; got != http.StatusNotModified {
		t.Fatalf("If-None-Match: status=%d, want 304", got)
	}
	if got := do("Accept-Encoding", "gzip", "If-None-Match", w.Header().Get("ETag")).Code; got != http.StatusNotModified {
		t.Fatalf("If-None-Match gzipped: status=%d, want 304", got)
	}
	if plain.Header().Get("ETag") == w.Header().Get("ETag") {
		t.Fatal("plain and gzipped share an ETag")
	}
}

func TestHandleUI_NotBuilt(t *testing.T) {
	t.Parallel()

	h := handleUI(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "go run ./internal/dev") {
		t.Fatalf("status=%d body=%q, want 503 with how to build", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "style") || strings.Contains(w.Body.String(), "<script") {
		t.Fatal("not-built page has inline style or script its CSP blocks")
	}
}
