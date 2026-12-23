package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProxy(t *testing.T) {
	t.Parallel()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "api "+r.URL.Path+" "+r.Header.Get("X-Forwarded-For")+" "+r.Host)
	}))
	defer api.Close()
	ui := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ui "+r.URL.Path+" "+r.Host)
	}))
	defer ui.Close()
	p := newProxy()
	srv := httptest.NewServer(p)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	get := func(path string) (*http.Response, string) {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	await := func(path string, release func()) string {
		t.Helper()
		got := make(chan string, 1)
		go func() {
			_, body := get(path)
			got <- body
		}()
		select {
		case body := <-got:
			t.Fatalf("%s answered while starting: %q", path, body)
		case <-time.After(100 * time.Millisecond):
		}
		release()
		return <-got
	}

	if body := await("/servers", func() { p.ui.set(stateUp, strings.TrimPrefix(ui.URL, "http://"), "") }); body != "ui /servers "+host {
		t.Fatalf("ui: %q", body)
	}
	if body := await("/api/session", func() { p.api.set(stateUp, strings.TrimPrefix(api.URL, "http://"), "") }); body != "api /api/session 127.0.0.1 "+host {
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

	p.api.set(stateUp, "127.0.0.1:1", "")
	resp, body = get("/api/session")
	if resp.StatusCode != http.StatusBadGateway || body != `{"error":{"code":"internal","message":"The API isn't answering: see the dev terminal."}}`+"\n" {
		t.Fatalf("api not answering: %d %q", resp.StatusCode, body)
	}
}

func TestAgentsOnly(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(agentsOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "agent")
	})))
	defer srv.Close()
	for path, want := range map[string]int{"/agent/v1/connect": http.StatusOK, "/api/session": http.StatusNotFound, "/": http.StatusNotFound} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: status=%d, want %d", path, resp.StatusCode, want)
		}
	}
}
