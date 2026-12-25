package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	dkhttp "github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestPublicFileView(t *testing.T) {
	t.Parallel()

	s := startFileServer(t)

	t.Run("OK", func(t *testing.T) {
		mustPutFile(t, s.public, "avatars/a.png", "image/png", "png bytes")

		u, err := s.public.URL(context.Background(), "avatars/a.png", 0)
		if err != nil {
			t.Fatal(err)
		}
		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+u, "")
		if body := mustBody(t, resp); resp.StatusCode != http.StatusOK || body != "png bytes" {
			t.Fatalf("status=%d body=%q, want 200 and the file", resp.StatusCode, body)
		}
		for name, want := range map[string]string{
			"Content-Type":            "image/png",
			"Content-Length":          "9",
			"Cache-Control":           "public, max-age=31536000, immutable",
			"Content-Disposition":     "",
			"Content-Security-Policy": "default-src 'none'; sandbox",
			"X-Content-Type-Options":  "nosniff",
			"Set-Cookie":              "",
		} {
			if got := resp.Header.Get(name); got != want {
				t.Fatalf("%s=%q, want %q", name, got, want)
			}
		}
	})

	t.Run("Head", func(t *testing.T) {
		mustPutFile(t, s.public, "a.png", "image/png", "png bytes")

		resp := mustDo(t, http.DefaultClient, http.MethodHead, s.url+"/storage/public/a.png", "")
		if resp.StatusCode != http.StatusOK || resp.ContentLength != 9 {
			t.Fatalf("status=%d length=%d, want 200 and 9", resp.StatusCode, resp.ContentLength)
		}
	})

	// A file a browser could run as a page is downloaded instead, under
	// the key's last segment.
	t.Run("Download", func(t *testing.T) {
		for _, typ := range []string{"text/html", "image/svg+xml", "application/pdf", "application/octet-stream"} {
			mustPutFile(t, s.public, "docs/f", typ, "<script>alert(1)</script>")
			resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+"/storage/public/docs/f", "")
			if got, want := resp.Header.Get("Content-Disposition"), `attachment; filename=f`; got != want {
				t.Fatalf("%s: Content-Disposition=%q, want %q", typ, got, want)
			}
			if got := resp.Header.Get("Content-Type"); got != typ {
				t.Fatalf("Content-Type=%q, want %q", got, typ)
			}
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		for path, message := range map[string]string{
			"/storage/public/missing.png": "File not found.",
			"/storage/public/Upper.png":   "File not found.",
			"/storage/public/":            "File not found.",
			"/storage/other/a.png":        "Not found.",
			"/storage/":                   "Not found.",
		} {
			mustError(t, mustDo(t, http.DefaultClient, http.MethodGet, s.url+path, ""), http.StatusNotFound, message)
		}
	})

	t.Run("ErrPrivateFile", func(t *testing.T) {
		mustPutFile(t, s.private, "secret.png", "image/png", "secret")

		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+"/storage/public/secret.png", "")
		mustError(t, resp, http.StatusNotFound, "File not found.")
	})
}

func TestPrivateFileView(t *testing.T) {
	t.Parallel()

	s := startFileServer(t)

	t.Run("OK", func(t *testing.T) {
		mustPutFile(t, s.private, "invoices/1.png", "image/png", "secret")

		signedAt := time.Now()
		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+mustFileURL(t, s.private, "invoices/1.png", time.Hour), "")
		least := int((time.Hour - time.Since(signedAt)).Seconds()) - 1
		if body := mustBody(t, resp); resp.StatusCode != http.StatusOK || body != "secret" {
			t.Fatalf("status=%d body=%q, want 200 and the file", resp.StatusCode, body)
		}
		maxAge, ok := strings.CutPrefix(resp.Header.Get("Cache-Control"), "private, max-age=")
		if n, err := strconv.Atoi(maxAge); !ok || err != nil || n < least || n > 3600 {
			t.Fatalf("Cache-Control=%q, want private for about an hour", resp.Header.Get("Cache-Control"))
		}
	})

	t.Run("ErrUnsigned", func(t *testing.T) {
		mustPutFile(t, s.private, "a.png", "image/png", "secret")

		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+"/storage/private/a.png", "")
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options=%q, want nosniff", got)
		}
		mustError(t, resp, http.StatusForbidden, "Link invalid.")
	})

	t.Run("ErrOtherKey", func(t *testing.T) {
		mustPutFile(t, s.private, "a.png", "image/png", "a")
		mustPutFile(t, s.private, "b.png", "image/png", "b")

		_, query, _ := strings.Cut(mustFileURL(t, s.private, "a.png", time.Hour), "?")
		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+"/storage/private/b.png?"+query, "")
		mustError(t, resp, http.StatusForbidden, "Link invalid.")
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+mustFileURL(t, s.private, "gone.png", time.Hour), "")
		mustError(t, resp, http.StatusNotFound, "File not found.")
	})

	t.Run("ErrExpired", func(t *testing.T) {
		mustPutFile(t, s.private, "a.png", "image/png", "secret")

		s.signer.Now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
		resp := mustDo(t, http.DefaultClient, http.MethodGet, s.url+mustFileURL(t, s.private, "a.png", time.Hour), "")
		mustError(t, resp, http.StatusForbidden, "Link expired.")
	})
}

func TestPrivateFileView_RotatedKey(t *testing.T) {
	t.Parallel()

	s := startFileServer(t)
	mustPutFile(t, s.private, "a.pdf", "application/pdf", "pdf bytes")
	link := mustFileURL(t, s.private, "a.pdf", time.Hour)

	cur := deploykit.NewKey()
	url := startServerIn(t, s.dataDir, envOf("DEPLOYKIT_KEY", cur.Encode(), "DEPLOYKIT_PREVIOUS_KEYS", s.key.Encode()))
	resp := mustDo(t, http.DefaultClient, http.MethodGet, url+link, "")
	if body := mustBody(t, resp); resp.StatusCode != http.StatusOK || body != "pdf bytes" {
		t.Fatalf("rotated: status=%d body=%q, want 200 and the file", resp.StatusCode, body)
	}

	url = startServerIn(t, s.dataDir, envOf("DEPLOYKIT_KEY", cur.Encode()))
	mustError(t, mustDo(t, http.DefaultClient, http.MethodGet, url+link, ""), http.StatusForbidden, "Link invalid.")
}

type fileServer struct {
	url, dataDir    string
	key             deploykit.Key
	signer          *deploykit.FileURLSigner
	public, private *sqlite.FileStorage
}

func startFileServer(t *testing.T) *fileServer {
	t.Helper()
	s := &fileServer{dataDir: newDataDir(t), key: deploykit.NewKey()}
	s.url = startServerIn(t, s.dataDir, envOf("DEPLOYKIT_KEY", s.key.Encode()))

	signer, err := deploykit.NewFileURLSigner(deploykit.Keyring{Current: s.key}.Derive("file URL")...)
	if err != nil {
		t.Fatal(err)
	}
	db := sqlitetest.MustOpen(t, filepath.Join(s.dataDir, "deploykit.db"))
	s.signer = signer
	s.public = sqlite.NewPublicFileStorage(db, dkhttp.PublicFilesPath)
	s.private = sqlite.NewPrivateFileStorage(db, dkhttp.PrivateFilesPath, signer)
	return s
}

func mustPutFile(tb testing.TB, files deploykit.FileStorage, key, contentType, data string) {
	tb.Helper()
	info := deploykit.FileInfo{ContentType: contentType, Size: int64(len(data))}
	if err := files.Put(context.Background(), key, strings.NewReader(data), info); err != nil {
		tb.Fatal(err)
	}
}

func mustFileURL(tb testing.TB, files deploykit.FileStorage, key string, ttl time.Duration) string {
	tb.Helper()
	u, err := files.URL(context.Background(), key, ttl)
	if err != nil {
		tb.Fatal(err)
	}
	return u
}
