package hetzner_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/hetzner"
)

const token = "hcloud-token-0123456789"

// mustConnect returns a cloud whose API is mux, served under /v1 as
// Hetzner's is. A request mux has no route for, or one without the
// token, fails the test.
func mustConnect(t *testing.T, mux *http.ServeMux) deploykit.ServerCloud {
	t.Helper()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	})
	p := hetzner.NewProvider()
	p.HTTPClient = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if got, want := r.Header.Get("Authorization"), "Bearer "+token; got != want {
			t.Errorf("%s %s: Authorization=%q, want %q", r.Method, r.URL.Path, got, want)
		}
		if r.Body == nil {
			r.Body = http.NoBody
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	sc, ok := p.Connect(deploykit.Credentials{"token": token}).(deploykit.ServerCloud)
	if !ok {
		t.Fatal("cloud isn't a ServerCloud")
	}
	return sc
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

func TestCloud_Verify(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			if got, want := r.URL.Query().Get("per_page"), "1"; got != want {
				t.Errorf("per_page=%q, want %q", got, want)
			}
			writeJSON(w, http.StatusOK, `{"servers": [], "meta": {"pagination": {"page": 1, "per_page": 1, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": 0}}}`)
		})
		if err := mustConnect(t, mux).Verify(t.Context()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusUnauthorized, `{"error": {"code": "unauthorized", "message": "unable to authenticate", "details": {}}}`)
		})
		err := mustConnect(t, mux).Verify(t.Context())
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q (%v)", code, deploykit.EINVALID, err)
		}
		if got, want := deploykit.ErrorMessage(err), "Hetzner refused this token."; got != want {
			t.Fatalf("message=%q, want %q", got, want)
		}
	})

	t.Run("ErrResponseTooLong", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"servers": [], "pad": "`+strings.Repeat("x", 5<<20)+`"}`)
		})
		err := mustConnect(t, mux).Verify(t.Context())
		if err == nil || !strings.Contains(err.Error(), "response over") {
			t.Fatalf("err=%v, want a response over the limit", err)
		}
	})
}

func TestProvider(t *testing.T) {
	t.Parallel()

	p := hetzner.NewProvider()
	if got, want := p.BaseURL, "https://api.hetzner.cloud/v1"; got != want {
		t.Errorf("BaseURL=%q, want %q", got, want)
	}
	if p.HTTPClient == nil || p.HTTPClient == http.DefaultClient || p.HTTPClient.Timeout <= 0 {
		t.Errorf("HTTPClient=%+v, want a client of its own with a timeout", p.HTTPClient)
	}

	info := p.Info()
	if info.Name != "hetzner" || info.Title != "Hetzner" {
		t.Errorf("Name=%q Title=%q", info.Name, info.Title)
	}
	if len(info.Capabilities) != 1 || !info.Can(deploykit.CapabilityServers) {
		t.Errorf("Capabilities=%v, want [servers]", info.Capabilities)
	}
	if len(info.Fields) != 1 || info.Fields[0] != (deploykit.CredentialField{Key: "token", Secret: true}) {
		t.Errorf("Fields=%+v, want one secret token", info.Fields)
	}
	if err := deploykit.ValidateCredentials(info, deploykit.Credentials{"token": token}); err != nil {
		t.Errorf("ValidateCredentials: %v", err)
	}
}
