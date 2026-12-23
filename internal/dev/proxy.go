package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type state int

const (
	stateRestarting state = iota
	stateUp
	stateDown
)

const restartWait = 60 * time.Second

type backend struct {
	mu      sync.Mutex
	state   state
	addr    string
	msg     string
	changed chan struct{} // closed, and replaced, when state changes
}

func newBackend() *backend {
	return &backend{changed: make(chan struct{})}
}

func (b *backend) set(s state, addr, msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state, b.addr, b.msg = s, addr, msg
	close(b.changed)
	b.changed = make(chan struct{})
}

func (b *backend) get() (state, string, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state, b.addr, b.msg
}

// await waits until b is up, and returns its address, or returns its
// message when it is down or doesn't come up in time.
func (b *backend) await(ctx context.Context) (addr, msg string, ok bool) {
	deadline := time.After(restartWait)
	for {
		b.mu.Lock()
		s, addr, msg, changed := b.state, b.addr, b.msg, b.changed
		b.mu.Unlock()
		switch s {
		case stateUp:
			return addr, "", true
		case stateDown:
			return "", msg, false
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return "", "", false
		case <-deadline:
			return "", "still starting after a minute: see the dev terminal", false
		}
	}
}

// While either
// restarts, requests to it wait rather than fail, so saving a file looks
// like a slow request in the browser, not an error.
type proxy struct {
	api, ui     *backend
	buildFailed atomic.Bool
	forward     *httputil.ReverseProxy
}

type targetKey struct{}

func newProxy() *proxy {
	p := &proxy{api: newBackend(), ui: newBackend()}
	p.forward = &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			addr, _ := r.In.Context().Value(targetKey{}).(string)
			r.SetURL(&url.URL{Scheme: "http", Host: addr})
			// Keep the browser's Host, so the API's cross-origin check and
			// Vite's host check see what they would without the proxy.
			r.Out.Host = r.In.Host
			// The API trusts loopback as a proxy, so it limits the
			// browser's address, not the proxy's.
			r.SetXForwarded()
		},
		FlushInterval: -1, // pass streamed responses on as they come
		ModifyResponse: func(resp *http.Response) error {
			if isAPIPath(resp.Request.URL.Path) && p.buildFailed.Load() {
				resp.Header.Set("X-Deploykit-Dev-Build", "failed")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			p.fail(w, r, "isn't answering: see the dev terminal")
		},
	}
	return p
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b := p.ui
	if isAPIPath(r.URL.Path) {
		b = p.api
	}
	addr, msg, ok := b.await(r.Context())
	if !ok {
		if r.Context().Err() == nil {
			p.fail(w, r, msg)
		}
		return
	}
	p.forward.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, addr)))
}

func (p *proxy) fail(w http.ResponseWriter, r *http.Request, msg string) {
	if isAPIPath(r.URL.Path) {
		if !strings.HasPrefix(msg, "The ") {
			msg = "The API " + msg + "."
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		json.NewEncoder(w).Encode(map[string]map[string]string{"error": {"code": "internal", "message": msg}})
		return
	}
	if !strings.HasPrefix(msg, "The ") {
		msg = "The dashboard's dev server (Vite) " + msg + "."
	}
	http.Error(w, msg, http.StatusBadGateway)
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/") || path == "/storage" || strings.HasPrefix(path, "/storage/") || strings.HasPrefix(path, "/agent/") || path == "/healthz"
}
