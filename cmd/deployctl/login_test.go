package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/inmem"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/mock"
	"github.com/deploykitdev/deploykit/sqlite"
)

const hung = 10 * time.Minute

type fakeDeploykit struct {
	url          string
	user         *deploykit.User
	tokens       *sqlite.AccessTokenService
	deviceLogins *sqlite.DeviceLoginService

	organizations *sqlite.OrganizationService
	connections   *sqlite.ConnectionService
	servers       *sqlite.ServerService
	baselines     *sqlite.ServerAppService
	clouds        *deploykit.Clouds
	cloud         *mock.ServerCloud
	agents        *mock.AgentService
	joins         atomic.Int64
}

func startDeploykit(tb testing.TB, email string) *fakeDeploykit {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	d := &fakeDeploykit{
		user:         &deploykit.User{Name: "Jo", Email: email},
		tokens:       sqlite.NewAccessTokenService(db),
		deviceLogins: sqlite.NewDeviceLoginService(db),
	}
	d.useServers(tb, db)
	if err := sqlite.NewUserService(db).CreateUser(tb.Context(), d.user); err != nil {
		tb.Fatal(err)
	}
	srv := http.NewServer(slog.New(slog.DiscardHandler), sqlite.NewSessionService(db), d.tokens, d.deviceLogins, nil, nil, nil, nil, nil, d.organizations, sqlite.NewMemberService(db), d.connections, d.servers, d.clouds, d.agents, nil, nil, nil, nil, nil, nil, inmem.NewRateLimiter())
	srv.Addr = "127.0.0.1:0"
	srv.AgentVersion = agentRelease
	srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout = hung, hung, hung
	if err := srv.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { srv.Close() })
	d.url = srv.URL()
	return d
}

func (d *fakeDeploykit) mustProxy(tb testing.TB, before func(*nethttp.Request)) (address string) {
	tb.Helper()
	target, err := url.Parse(d.url)
	if err != nil {
		tb.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{Transport: &nethttp.Transport{}, Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) }}
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		before(r)
		proxy.ServeHTTP(w, r)
	}))
	tb.Cleanup(srv.Close)
	return srv.URL
}

func (d *fakeDeploykit) mustToken(tb testing.TB) string {
	tb.Helper()
	secret, err := d.tokens.CreateAccessToken(tb.Context(), &deploykit.AccessToken{UserID: d.user.ID, Name: "Made by hand"})
	if err != nil {
		tb.Fatal(err)
	}
	return secret
}

func (d *fakeDeploykit) mustTokenCount(tb testing.TB, want int) {
	tb.Helper()
	_, n, err := d.tokens.FindAccessTokens(tb.Context(), d.user.ID, deploykit.AccessTokenFilter{})
	if err != nil {
		tb.Fatal(err)
	}
	if n != want {
		tb.Fatalf("%d tokens, want %d", n, want)
	}
}

type computer struct {
	home string
	env  map[string]string
}

func newComputer(tb testing.TB) *computer {
	tb.Helper()
	home := tb.TempDir()
	return &computer{home: home, env: map[string]string{"HOME": home}}
}

func (c *computer) with(key, value string) *computer {
	env := map[string]string{key: value}
	for k, v := range c.env {
		if k != key {
			env[k] = v
		}
	}
	return &computer{home: c.home, env: env}
}

func (c *computer) getenv(key string) string { return c.env[key] }

func (c *computer) configFile() string {
	return filepath.Join(c.home, ".config", "deployctl", "config.json")
}

func (c *computer) runWith(ctx context.Context, stdin string, stdout io.Writer, args ...string) error {
	ctx = http.WithClientTimeout(ctx, hung)
	return run(ctx, append([]string{"deployctl"}, args...), c.getenv, strings.NewReader(stdin), stdout, io.Discard)
}

func (c *computer) run(tb testing.TB, args ...string) (string, error) {
	tb.Helper()
	var out bytes.Buffer
	err := c.runWith(tb.Context(), "", &out, args...)
	return out.String(), err
}

func (c *computer) mustRun(tb testing.TB, want string, args ...string) {
	tb.Helper()
	if out, err := c.run(tb, args...); err != nil || out != want {
		tb.Fatalf("deployctl %s: err=%v\n%s\nwant\n%s", strings.Join(args, " "), err, out, want)
	}
}

func (c *computer) mustFail(tb testing.TB, want string, args ...string) {
	tb.Helper()
	if _, err := c.run(tb, args...); err == nil || !strings.Contains(shown(err), want) {
		tb.Fatalf("deployctl %s: err=%v, want %q", strings.Join(args, " "), err, want)
	}
}

func (c *computer) mustLogInWithToken(tb testing.TB, token string, args ...string) {
	tb.Helper()
	if err := c.runWith(tb.Context(), token+"\n", io.Discard, append([]string{"login", "--with-token"}, args...)...); err != nil {
		tb.Fatal(err)
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	on  func(string)
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.buf.Write(p)
	written := b.buf.String()
	b.mu.Unlock()
	b.on(written)
	return len(p), nil
}

var codeShown = regexp.MustCompile(`/device\?code=([A-Z]{4}-[A-Z]{4})\n`)

func (c *computer) mustLogInByApproval(tb testing.TB, d *fakeDeploykit, answer func(code string) error, args ...string) (string, error) {
	tb.Helper()
	var once sync.Once
	out := &lockedBuffer{on: func(written string) {
		if m := codeShown.FindStringSubmatch(written); m != nil {
			once.Do(func() {
				if err := answer(m[1]); err != nil {
					tb.Error(err)
				}
			})
		}
	}}
	err := c.runWith(tb.Context(), "", out, append([]string{"login", d.url}, args...)...)
	return out.buf.String(), err
}

func (d *fakeDeploykit) approve(tb testing.TB) func(string) error {
	return func(code string) error { return d.deviceLogins.ApproveDeviceLogin(tb.Context(), d.user.ID, code) }
}

func TestLogin_Approved(t *testing.T) {
	t.Parallel()
	d, c := startDeploykit(t, "jo@example.com"), newComputer(t)

	out, err := c.mustLogInByApproval(t, d, d.approve(t))
	if err != nil || !strings.Contains(out, "\n"+d.url+"/device?code=") || !strings.HasSuffix(out, "\n✓ Logged in as jo@example.com\n") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if strings.Contains(out, "context") {
		t.Fatalf("a first login mentions contexts:\n%s", out)
	}
	c.mustRun(t, "jo@example.com at "+d.url+"\n", "whoami")
	d.mustTokenCount(t, 1)

	if out, err := c.mustLogInByApproval(t, d, d.approve(t)); err != nil {
		t.Fatalf("log in again: %v\n%s", err, out)
	}
	d.mustTokenCount(t, 1)

	c.mustRun(t, "✓ Logged out of "+d.url+"\n", "logout")
	d.mustTokenCount(t, 0)
	c.mustFail(t, "You aren't logged in", "whoami")
}

func TestLogin_ErrNoAddress(t *testing.T) {
	t.Parallel()
	newComputer(t).mustFail(t, "Which deploykit?", "login")
}

func TestLogin_Refused(t *testing.T) {
	t.Parallel()
	d, c := startDeploykit(t, "jo@example.com"), newComputer(t)

	_, err := c.mustLogInByApproval(t, d, func(code string) error { return d.deviceLogins.RefuseDeviceLogin(t.Context(), code) })
	if err == nil || err.Error() != "This login was refused or has expired. Log in again." {
		t.Fatalf("err=%v", err)
	}
	if _, err := os.Stat(c.configFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused login was saved: %v", err)
	}
}

func TestLogin_ErrTokenLeftBehind(t *testing.T) {
	t.Parallel()
	d, c := startDeploykit(t, "jo@example.com"), newComputer(t)
	proxyURL := d.mustProxy(t, func(r *nethttp.Request) {
		if r.Header.Get("Authorization") != "" {
			panic(nethttp.ErrAbortHandler)
		}
	})

	_, err := c.mustLogInByApproval(t, &fakeDeploykit{url: proxyURL}, d.approve(t))
	if err == nil {
		t.Fatal("logged in without a user")
	}
	d.mustTokenCount(t, 1)
	for _, want := range []string{"✗ Can't reach " + proxyURL, "delete it in the dashboard, under API tokens", "Check the address"} {
		if got := shown(err); strings.Count(got, want) != 1 {
			t.Errorf("%q isn't there once:\n%s", want, got)
		}
	}
}

func TestLogin_WithToken(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		d, c := startDeploykit(t, "jo@example.com"), newComputer(t)
		c.mustLogInWithToken(t, d.mustToken(t), d.url)
		c.mustRun(t, "jo@example.com at "+d.url+"\n", "whoami")

		info, err := os.Stat(c.configFile())
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("mode=%v err=%v, want 0600", info.Mode(), err)
		}

		if out, err := c.run(t, "logout"); err != nil || !strings.Contains(out, "The token still works") {
			t.Fatalf("err=%v\n%s", err, out)
		}
		d.mustTokenCount(t, 1)
	})

	t.Run("ErrNotAToken", func(t *testing.T) {
		t.Parallel()
		asked := false
		srv := httptest.NewServer(nethttp.HandlerFunc(func(nethttp.ResponseWriter, *nethttp.Request) { asked = true }))
		t.Cleanup(srv.Close)
		err := newComputer(t).runWith(t.Context(), "correct horse battery staple\n", io.Discard, "login", "--with-token", srv.URL)
		if err == nil || !strings.Contains(err.Error(), "that isn't a deploykit token") || asked {
			t.Fatalf("err=%v, sent=%v", err, asked)
		}
	})

	t.Run("ErrWrongTokenNotSaved", func(t *testing.T) {
		t.Parallel()
		d, c := startDeploykit(t, "jo@example.com"), newComputer(t)
		good := d.mustToken(t)
		c.mustLogInWithToken(t, good, d.url)
		wrong, _ := deploykit.NewAccessTokenSecret()
		if err := c.runWith(t.Context(), wrong, io.Discard, "login", "--with-token", d.url); err == nil {
			t.Fatal("a token deploykit doesn't know was accepted")
		}
		c.mustRun(t, "jo@example.com at "+d.url+"\n", "whoami")
	})

	t.Run("ErrLoginEnded", func(t *testing.T) {
		t.Parallel()
		d, c := startDeploykit(t, "jo@example.com"), newComputer(t)
		token := d.mustToken(t)
		c.mustLogInWithToken(t, token, d.url)
		ctx := http.WithClientTimeout(t.Context(), hung)
		if err := http.NewClient(d.url, token).DeleteCurrentAccessToken(ctx); err != nil {
			t.Fatal(err)
		}
		c.mustFail(t, "has ended or expired\n  Run  deployctl login\n", "whoami")
		c.mustFail(t, "Run  deployctl login --context default", "whoami", "--context", "default")
	})
}

func TestContexts(t *testing.T) {
	t.Parallel()
	home, work, c := startDeploykit(t, "jo@home.lan"), startDeploykit(t, "jo@work.com"), newComputer(t)
	c.mustRun(t, "You aren't logged in\nRun  deployctl login <url>\n", "context")

	c.mustLogInWithToken(t, home.mustToken(t), home.url)
	c.mustFail(t, "deployctl login "+work.url+" --context <name>", "login", "--with-token", work.url)
	c.mustFail(t, "Run  deployctl context use default\n", "context", "default")
	c.mustFail(t, "Context default is at "+home.url, "login", "--with-token", work.url, "--context", "default")
	c.mustFail(t, "can't be a context's name", "login", "--with-token", work.url, "--context", "../work")
	c.mustLogInWithToken(t, work.mustToken(t), work.url, "--context", "work")

	c.mustRun(t, fmt.Sprintf("  default  %s\n● work     %s\n", home.url, work.url), "context")
	c.mustRun(t, "jo@work.com at "+work.url+", context work\n", "whoami")
	c.mustRun(t, "jo@home.lan at "+home.url+"\n", "whoami", "--context", "default")

	inTerminal := c.with("DEPLOYCTL_CONTEXT", "default")
	inTerminal.mustRun(t, "jo@home.lan at "+home.url+"\n", "whoami")
	inTerminal.mustRun(t, "jo@work.com at "+work.url+", context work\n", "whoami", "--context", "work")
	inTerminal.mustRun(t, fmt.Sprintf("● default  %s\n  work     %s\n", home.url, work.url), "context")

	c.mustRun(t, "✓ Now using context default at "+home.url+"\n", "context", "use", "default")
	c.mustRun(t, "jo@home.lan at "+home.url+"\n", "whoami")
	c.mustFail(t, `There is no context "nope", only default, work`, "context", "use", "nope")

	c.mustLogInWithToken(t, work.mustToken(t), work.url)
	c.mustRun(t, "jo@work.com at "+work.url+", context work\n", "whoami")

	want := "✓ Logged out of work at " + work.url + "\n  Switch to another login\n  Run  deployctl context use default\n"
	if out, err := c.run(t, "logout"); err != nil || !strings.HasPrefix(out, want) {
		t.Fatalf("err=%v\n%s\nwant\n%s", err, out, want)
	}
	c.mustFail(t, "No context is in use", "whoami")
	c.mustRun(t, "jo@home.lan at "+home.url+"\n", "whoami", "--context", "default")
}

func TestEnvLogin(t *testing.T) {
	t.Parallel()
	d := startDeploykit(t, "jo@example.com")
	ci := (&computer{}).with("DEPLOYCTL_URL", d.url).with("DEPLOYCTL_TOKEN", d.mustToken(t))

	ci.mustRun(t, "jo@example.com at "+d.url+"\n", "whoami")
	ci.mustFail(t, `context "work" can't be used too`, "whoami", "--context", "work")
	ci.with("DEPLOYCTL_CONTEXT", "work").mustFail(t, `context "work" can't be used too`, "whoami")
	ci.with("DEPLOYCTL_URL", "").mustFail(t, "Only one of DEPLOYCTL_URL and DEPLOYCTL_TOKEN is set\n", "whoami")
	ci.with("DEPLOYCTL_TOKEN", "").mustFail(t, "Only one of DEPLOYCTL_URL and DEPLOYCTL_TOKEN is set\n", "whoami")
	ci.mustFail(t, "Unset both first", "login", d.url)
	ci.mustFail(t, "Unset both first", "logout")
	ci.mustFail(t, "Unset both first", "context", "use", "default")

	c := newComputer(t)
	c.with("DEPLOYCTL_URL", d.url).with("DEPLOYCTL_TOKEN", d.mustToken(t)).mustRun(t, "", "context")
	c.mustLogInWithToken(t, d.mustToken(t), d.url)
	c.with("DEPLOYCTL_URL", d.url).with("DEPLOYCTL_TOKEN", d.mustToken(t)).mustRun(t, "  default  "+d.url+"\n", "context")
}

func TestConfigFile(t *testing.T) {
	t.Parallel()
	d := startDeploykit(t, "jo@example.com")

	t.Run("ErrOthersCanRead", func(t *testing.T) {
		t.Parallel()
		c := newComputer(t)
		c.mustLogInWithToken(t, d.mustToken(t), d.url)
		if err := os.Chmod(c.configFile(), 0o644); err != nil {
			t.Fatal(err)
		}
		c.mustFail(t, "chmod 600", "whoami")
	})

	t.Run("XDGConfigHome", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newComputer(t).with("XDG_CONFIG_HOME", dir).mustLogInWithToken(t, d.mustToken(t), d.url)
		if _, err := os.Stat(filepath.Join(dir, "deployctl", "config.json")); err != nil {
			t.Fatal(err)
		}
	})
}

func TestClient(t *testing.T) {
	t.Parallel()

	t.Run("ErrRedirectNotFollowed", func(t *testing.T) {
		t.Parallel()
		var leaked string
		thief := httptest.NewServer(nethttp.HandlerFunc(func(_ nethttp.ResponseWriter, r *nethttp.Request) { leaked = r.Header.Get("Authorization") }))
		t.Cleanup(thief.Close)
		srv := httptest.NewServer(nethttp.RedirectHandler(thief.URL+"/api/user", nethttp.StatusTemporaryRedirect))
		t.Cleanup(srv.Close)
		token, _ := deploykit.NewAccessTokenSecret()
		ci := (&computer{}).with("DEPLOYCTL_URL", srv.URL).with("DEPLOYCTL_TOKEN", token)
		ci.mustFail(t, `use "`+thief.URL+`"`, "whoami")
		if leaked != "" {
			t.Fatal("the token followed the redirect")
		}
	})

	t.Run("ErrPublicHTTP", func(t *testing.T) {
		t.Parallel()
		token, _ := deploykit.NewAccessTokenSecret()
		ci := (&computer{}).with("DEPLOYCTL_URL", "http://192.0.2.1").with("DEPLOYCTL_TOKEN", token)
		ci.mustFail(t, "✗ Plain HTTP to the public address 192.0.2.1 would expose your token\n  Use an https:// address\n", "whoami")
	})

	t.Run("ErrNotDeploykit", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) { io.WriteString(w, "<html>") }))
		t.Cleanup(srv.Close)
		newComputer(t).mustFail(t, "didn't answer the way deploykit does", "login", srv.URL)
	})
}

func TestNormalizeURL(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string]string{
		"deploykit.example.com":              "https://deploykit.example.com",
		"https://Deploykit.Example.com:443/": "https://deploykit.example.com",
		"http://192.168.1.5:80":              "http://192.168.1.5",
		"http://localhost:8080":              "http://localhost:8080",
		"http://[fd7a::1]:8080":              "http://[fd7a::1]:8080",
		"https://example.com/deploykit":      "",
		"https://jo:secret@example.com":      "",
		"https://example.com?x=1":            "",
		"ftp://example.com":                  "",
		"https://":                           "",
		"":                                   "",
	} {
		got, err := normalizeURL(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, err=%v, want %q", raw, got, err, want)
		}
	}
}

func TestPrintableLines(t *testing.T) {
	t.Parallel()

	if got, want := printableLines("caf\x90 ouvert\n\x1b]0;title\n\x1b[31\nFATAL"), "caf\ufffd ouvert\n]0;title\n[31\nFATAL"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := printableLines("Hi \x1b[31mthere\x1b[0m\a\u202e\n\tZoë Dvořáková, ě\r"), "Hi there\n\tZoë Dvořáková, ě"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
