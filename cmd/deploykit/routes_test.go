package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var (
	publicRoutes = []string{
		"POST /api/session",
		"POST /api/device-logins",
		"POST /api/device-logins/collect",
		"POST /api/users",
		"GET /api/signup",
	}
	tokenRoutes = []string{
		"DELETE /api/token",
		"GET /api/user",
		"PATCH /api/user",
		"PUT /api/user/avatar",
		"DELETE /api/user/avatar",
		"GET /api/organizations",
		"POST /api/organizations",
		"GET /api/providers",
		"GET /api/agent",
		"GET /api/catalog",
		"GET /api/catalog/{template}",
		"GET /api/catalog/{template}/logo",
		"GET /api/catalog/{template}/logo-dark",
	}
	mounts = []string{
		`mux "GET /healthz"`,
		`mux "/api/"`,
		`mux "GET " + PublicFilesPath + "/{key...}"`,
		`mux "GET " + PrivateFilesPath + "/{key...}"`,
		`mux "/storage/"`,
		`mux "/agent/v1/"`,
		`mux "/"`,
		`api "/api/organizations/{organization}"`,
		`api "/api/organizations/{organization}/"`,
		`api "/api/"`,
		`organization "/api/"`,
	}
)

func TestAPIRoutes_Access(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)
	tok := mustCreateAccessToken(t, mustLogIn(t, url, "jo@example.com", password), url)

	routes, _ := mustRoutes(t)
	for _, route := range slices.Concat(publicRoutes, tokenRoutes) {
		if !slices.Contains(routes, route) {
			t.Errorf("%s is listed here but isn't a route", route)
		}
	}
	wildcard := regexp.MustCompile(`\{[^}]*\}`)
	for _, route := range routes {
		if slices.Contains(publicRoutes, route) {
			continue
		}
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(wildcard.ReplaceAllString(route, "x"), " ")
			mustError(t, mustDo(t, newClient(t), method, url+path, ""), http.StatusUnauthorized, "You must be logged in.")
			if !slices.Contains(tokenRoutes, route) {
				mustError(t, mustDoBearer(t, tok.Secret, method, url+path, ""), http.StatusForbidden, "An access token can't do this. Log in to the dashboard instead.")
			}
		})
	}
	mustStatus(t, mustDoBearer(t, tok.Secret, http.MethodGet, url+"/api/user", ""), http.StatusOK)
}

func mustRoutes(tb testing.TB) (api, organization []string) {
	tb.Helper()
	files, err := filepath.Glob("../../http/*.go")
	if err != nil {
		tb.Fatal(err)
	}
	fset := token.NewFileSet()
	understood := map[*ast.SelectorExpr]bool{}
	read := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			fn, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || fn.Sel.Name != "Handle" || len(n.Args) != 2 {
				return true
			}
			mux, pattern := types.ExprString(fn.X), types.ExprString(n.Args[0])
			route, _ := strconv.Unquote(pattern)
			_, path, hasMethod := strings.Cut(route, " ")
			switch {
			case slices.Contains(mounts, mux+" "+pattern):
			case mux == "api" && hasMethod && !strings.HasPrefix(path, "/api/organizations/"):
				api = append(api, route)
			case mux == "organization" && hasMethod && strings.HasPrefix(path+"/", "/api/organizations/{organization}/"):
				organization = append(organization, route)
			default:
				return true
			}
			understood[fn] = true
		case *ast.SelectorExpr:
			if (n.Sel.Name == "Handle" || n.Sel.Name == "HandleFunc") && !understood[n] {
				tb.Errorf("%s: nothing checks who may reach this route: register it on api, or on organization below /api/organizations/{organization}, as Handle(\"METHOD /path\", handler), or name it in mounts", fset.Position(n.Pos()))
			}
		}
		return true
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			tb.Fatal(err)
		}
		ast.Inspect(file, read)
	}
	if len(api) == 0 || len(organization) == 0 {
		tb.Fatalf("api=%q organization=%q, want the routes of both", api, organization)
	}
	return api, organization
}

func mustReachEveryRoute(tb testing.TB, routes []string, requests []*http.Request) {
	tb.Helper()
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.Handle(route, http.NotFoundHandler())
	}
	reached := map[string]bool{}
	for _, r := range requests {
		_, route := mux.Handler(r)
		if route == "" {
			tb.Errorf("%s %s isn't a route", r.Method, r.URL.Path)
		}
		reached[route] = true
	}
	for _, route := range routes {
		if !reached[route] {
			tb.Errorf("no request here reaches %s", route)
		}
	}
}
