package http

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/inmem"
)

func TestServer_ReadTimeout(t *testing.T) {
	t.Parallel()

	s := NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, inmem.NewRateLimiter())
	s.Addr = "127.0.0.1:0"
	s.ReadTimeout = 200 * time.Millisecond
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	conn, err := net.Dial("tcp", s.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, "POST /session HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}

	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	start := time.Now()
	_, err = io.ReadAll(bufio.NewReader(conn))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("connection still open after 5s")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("closed after %v, want about ReadTimeout", d)
	}
}

func TestWriteError_Log(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name      string
		abandoned bool
		want      string
	}{
		{"Internal", false, "level=ERROR msg=\"internal error\""},
		{"Abandoned", true, "level=INFO msg=\"request abandoned\""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.abandoned {
				cancel()
			}
			var log bytes.Buffer
			r := httptest.NewRequest(http.MethodPut, "/api/user/avatar", nil).WithContext(ctx)
			writeError(httptest.NewRecorder(), r, slog.New(slog.NewTextHandler(&log, nil)), errors.New("read avatar: unexpected EOF"))
			if got := log.String(); !strings.Contains(got, tt.want) || strings.Count(got, "level=") != 1 {
				t.Fatalf("log=%q, want one line with %s", got, tt.want)
			}
		})
	}
}

// writeError's body is the contract the dashboard codes against, so these
// pin it byte for byte.
func TestWriteError(t *testing.T) {
	t.Parallel()

	var invalid deploykit.Invalid
	invalid.Required("name", "", "Enter a name.")
	invalid.MinRunes("password", "short", 12)
	invalid.MaxBytes("password", "short", 1, "Use a shorter password.")

	for _, tt := range []struct {
		name   string
		err    error
		status int
		want   string
	}{
		{
			name:   "Internal",
			err:    fmt.Errorf("query: %w", errors.New("disk on fire")),
			status: http.StatusInternalServerError,
			want:   `{"error":{"code":"internal","message":"Internal error."}}`,
		},
		{
			name:   "Fields",
			err:    invalid.Err(),
			status: http.StatusBadRequest,
			want: `{"error":{"code":"invalid","message":"Check the fields below.","fields":{` +
				`"name":[{"code":"required","message":"Enter a name."}],` +
				`"password":[{"code":"too_short","message":"Use at least 12 characters.","params":{"min":12}},` +
				`{"code":"too_long","message":"Use a shorter password."}]}}}`,
		},
		{
			name:   "TooManyRequests",
			err:    deploykit.TooManyRequests(42 * time.Second),
			status: http.StatusTooManyRequests,
			want:   `{"error":{"code":"too_many_requests","message":"Too many attempts. Try again in 42 seconds.","params":{"seconds":42}}}`,
		},
		{
			name: "Params",
			err: deploykit.Errorf(deploykit.ENOTFOUND, "Server {name} not found.",
				deploykit.Params{"name": deploykit.Verbatim("web-1"), "secret": "hunter2", "n": int64(3)}),
			status: http.StatusNotFound,
			want:   `{"error":{"code":"not_found","message":"Server web-1 not found.","params":{"n":3,"name":"web-1"}}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/api/servers", nil)
			writeError(w, r, slog.New(slog.DiscardHandler), tt.err)
			if w.Code != tt.status {
				t.Fatalf("status=%d, want %d", w.Code, tt.status)
			}
			if got := w.Body.String(); got != tt.want+"\n" {
				t.Fatalf("body=%s, want %s", got, tt.want)
			}
		})
	}
}
