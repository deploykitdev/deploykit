package http

import (
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/deploykitdev/deploykit"
)

// A
// store whose files it serves builds its URLs under the same path.
const (
	PublicFilesPath  = "/storage/public"
	PrivateFilesPath = "/storage/private"
)

// Users
// upload them, and they are served from the dashboard's origin, so one
// opened as a page must not run scripts there: sandbox gives it an origin
// of its own, and default-src loads nothing.
const fileCSP = "default-src 'none'; sandbox"

// Keys are never
// reused, so its response may be cached forever, by anyone.
func handlePublicFileView(logger *slog.Logger, files deploykit.FileStorage) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, logger, files, r.PathValue("key"), "public, max-age=31536000, immutable")
	})
}

// The signature is
// checked before the store is read, so a guessed URL costs no read.
func handlePrivateFileView(logger *slog.Logger, files deploykit.FileStorage, signer *deploykit.FileURLSigner) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		expires, err := signer.Verify(PrivateFilesPath+"/"+key, r.URL.Query())
		if err != nil {
			setFileHeaders(w)
			writeError(w, r, logger, err)
			return
		}
		maxAge := int64(expires.Sub(signer.Now()) / time.Second)
		serveFile(w, r, logger, files, key, "private, max-age="+strconv.FormatInt(maxAge, 10))
	})
}

// Only images a browser can't run
// are shown in place; any other file is downloaded, so an uploaded page
// can't be opened as one, even sandboxed.
func serveFile(w http.ResponseWriter, r *http.Request, logger *slog.Logger, files deploykit.FileStorage, key, cacheControl string) {
	setFileHeaders(w)
	// A path that can't name a file is missing, not a bad request.
	if deploykit.ValidateFileKey(key) != nil {
		writeError(w, r, logger, deploykit.Errorf(deploykit.ENOTFOUND, "File not found."))
		return
	}
	rc, info, err := files.Open(r.Context(), key)
	if err != nil {
		writeError(w, r, logger, err)
		return
	}
	defer rc.Close()

	h := w.Header()
	h.Set("Content-Type", info.ContentType)
	h.Set("Content-Length", strconv.FormatInt(info.Size, 10))
	h.Set("Cache-Control", cacheControl)
	if !isInlineFile(info.ContentType) {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)}))
	}
	w.WriteHeader(http.StatusOK)
	// For HEAD, net/http drops the body.
	if _, err := io.Copy(w, rc); err != nil {
		// Mostly a client that left, so not an error; a store that fails
		// mid-read shows here too.
		logger.InfoContext(r.Context(), "send file", "key", key, "err", err)
	}
}

func setFileHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", fileCSP)
	h.Set("X-Content-Type-Options", "nosniff")
}

// inlineFileTypes are the media types shown in the browser rather than
// downloaded: raster images, which can't hold a script. SVG can, so it is
// downloaded.
var inlineFileTypes = map[string]bool{
	"image/avif": true,
	"image/gif":  true,
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

func isInlineFile(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && inlineFileTypes[mediaType]
}
