package http

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// A missing file under
// /assets/ gets 404, so a page left open across an upgrade fails to load
// an old script rather than running HTML as one; so does a missing file
// that isn't a page navigation, such as /favicon.ico. Any other path gets
// index.html, so the app's own router can show the page, even one with a
// dot in it, like /sites/example.com.
func handleUI(logger *slog.Logger, dist fs.FS) http.Handler {
	files, err := loadUIFiles(dist)
	if err != nil || files["index.html"] == nil {
		if err != nil {
			logger.Error("load dashboard", "err", err)
		}
		return handleUINotBuilt()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			handleNotFound(logger).ServeHTTP(w, r)
			return
		}
		setUIHeaders(w)

		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if f := files[name]; f != nil && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				// Vite names these after their content, so they never
				// change under the same name.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			f.serve(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") || (path.Ext(name) != "" && !isNavigation(r)) {
			http.Error(w, "404 page not found", http.StatusNotFound)
			return
		}
		// index.html names the current assets, so it is checked every
		// time; its ETag makes that cheap.
		w.Header().Set("Cache-Control", "no-cache")
		files["index.html"].serve(w, r)
	})
}

func isNavigation(r *http.Request) bool {
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" {
		return dest == "document"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

type uiFile struct {
	name        string
	data, gz    []byte // gz is nil when compressing doesn't pay
	etag        string
	contentType string
}

// loadUIFiles reads every file in dist, skipping dotfiles such as the
// .gitkeep that holds the directory in git.
func loadUIFiles(dist fs.FS) (map[string]*uiFile, error) {
	files := make(map[string]*uiFile)
	if dist == nil {
		return files, nil
	}
	err := fs.WalkDir(dist, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") && name != "." {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(dist, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		f := &uiFile{
			name:        name,
			data:        data,
			etag:        `"` + hex.EncodeToString(sum[:16]) + `"`,
			contentType: mime.TypeByExtension(path.Ext(name)),
		}
		if f.contentType == "" {
			f.contentType = http.DetectContentType(data)
		}
		f.gz = gzipIfSmaller(data)
		files[name] = f
		return nil
	})
	return files, err
}

func gzipIfSmaller(data []byte) []byte {
	if len(data) < 1024 {
		return nil
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(data)
	zw.Close()
	if buf.Len() >= len(data)*9/10 {
		return nil
	}
	return buf.Bytes()
}

func (f *uiFile) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Vary", "Accept-Encoding")
	data, etag := f.data, f.etag
	if f.gz != nil && r.Header.Get("Range") == "" && acceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		data, etag = f.gz, strings.TrimSuffix(f.etag, `"`)+`-gz"`
	}
	h.Set("ETag", etag)
	http.ServeContent(w, r, f.name, time.Time{}, bytes.NewReader(data))
}

func acceptsGzip(r *http.Request) bool {
	for part := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		for param := range strings.SplitSeq(params, ";") {
			if k, v, _ := strings.Cut(strings.TrimSpace(param), "="); k == "q" {
				q, err := strconv.ParseFloat(v, 64)
				return err == nil && q > 0
			}
		}
		return true
	}
	return false
}

// The app loads only its
// own files and is never framed, so a script injected into it can't load
// more or send data elsewhere, and another site can't overlay it to trick
// clicks.
const uiCSP = "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func setUIHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", uiCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
}

func handleUINotBuilt() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setUIHeaders(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(uiNotBuiltPage))
	})
}

// uiNotBuiltPage is unstyled: the CSP allows no inline style.
const uiNotBuiltPage = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<title>deploykit: dashboard not built</title>
<h1>The dashboard isn't built into this binary</h1>
<p>The API under <code>/api</code> works. To get the dashboard, build it before building deploykit:</p>
<pre>go generate ./ui
go build ./cmd/deploykit</pre>
<p>To work on deploykit, run <code>go run ./internal/dev</code> instead.</p>
</html>
`
