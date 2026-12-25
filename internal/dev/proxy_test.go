package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
)

func TestProxy(t *testing.T) {
	t.Parallel()
	synctest.Test(t, testProxy)
}

func testProxy(t *testing.T) {
	p := newProxy()
	p.forward.Transport = backends{
		"api": func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "api "+r.URL.Path+" "+r.Header.Get("X-Forwarded-For")+" "+r.Host)
		},
		"ui": func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "ui "+r.URL.Path+" "+r.Host)
		},
	}

	get := func(path string) (*http.Response, string) {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Result(), w.Body.String()
	}
	await := func(path string, release func()) string {
		t.Helper()
		got := make(chan string, 1)
		go func() {
			_, body := get(path)
			got <- body
		}()
		synctest.Wait()
		select {
		case body := <-got:
			t.Fatalf("%s answered while starting: %q", path, body)
		default:
		}
		release()
		return <-got
	}

	if body := await("/servers", func() { p.ui.set(stateUp, "ui", "") }); body != "ui /servers example.com" {
		t.Fatalf("ui: %q", body)
	}
	if body := await("/api/session", func() { p.api.set(stateUp, "api", "") }); body != "api /api/session 192.0.2.1 example.com" {
		t.Fatalf("api: %q", body)
	}
	if _, body := get("/healthz"); !strings.HasPrefix(body, "api /healthz") {
		t.Fatalf("healthz: %q", body)
	}
	if _, body := get("/storage/public/avatars/a.jpg"); !strings.HasPrefix(body, "api /storage/public/avatars/a.jpg") {
		t.Fatalf("a stored file: %q", body)
	}
	if _, body := get("/agent/v1/install.sh"); !strings.HasPrefix(body, "api /agent/v1/install.sh") {
		t.Fatalf("the installer: %q", body)
	}
	if _, body := get("/apiary"); !strings.HasPrefix(body, "ui /apiary") {
		t.Fatalf("/apiary went to the API: %q", body)
	}

	resp, _ := get("/api/session")
	if got := resp.Header.Get("X-Deploykit-Dev-Build"); got != "" {
		t.Fatalf("X-Deploykit-Dev-Build=%q, want none", got)
	}
	p.buildFailed.Store(true)
	resp, _ = get("/api/session")
	if got := resp.Header.Get("X-Deploykit-Dev-Build"); got != "failed" {
		t.Fatalf("X-Deploykit-Dev-Build=%q, want failed", got)
	}

	p.api.set(stateDown, "", "The API failed to build: see the dev terminal.")
	resp, body := get("/api/session")
	if resp.StatusCode != http.StatusBadGateway || body != `{"error":{"code":"internal","message":"The API failed to build: see the dev terminal."}}`+"\n" {
		t.Fatalf("api down: %d %q", resp.StatusCode, body)
	}
	p.ui.set(stateDown, "", "The dashboard's dev server (Vite) stopped: see the dev terminal.")
	resp, body = get("/login")
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "Vite") {
		t.Fatalf("ui down: %d %q", resp.StatusCode, body)
	}

	p.api.set(stateUp, "nobody", "")
	resp, body = get("/api/session")
	if resp.StatusCode != http.StatusBadGateway || body != `{"error":{"code":"internal","message":"The API isn't answering: see the dev terminal."}}`+"\n" {
		t.Fatalf("api not answering: %d %q", resp.StatusCode, body)
	}
}

type backends map[string]http.HandlerFunc

func (b backends) RoundTrip(r *http.Request) (*http.Response, error) {
	h, ok := b[r.URL.Host]
	if !ok {
		return nil, syscall.ECONNREFUSED
	}
	w := httptest.NewRecorder()
	h(w, r)
	resp := w.Result()
	resp.Request = r
	return resp, nil
}

func TestAgentsOnly(t *testing.T) {
	t.Parallel()

	h := agentsOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "agent")
	}))
	for path, want := range map[string]int{"/agent/v1/connect": http.StatusOK, "/api/session": http.StatusNotFound, "/": http.StatusNotFound} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Fatalf("%s: status=%d, want %d", path, w.Code, want)
		}
	}
}
