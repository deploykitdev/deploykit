# The HTTP adapter

`http` is the control plane's HTTP adapter: the JSON API and the dashboard. It is named after `net/http` on purpose, so that every piece of HTTP code has to live here. It **fully encapsulates** the HTTP server side: `cmd` starts it through `Server` without importing `net/http`, and no other package registers routes or serves requests. (An adapter that calls a remote HTTP API uses `net/http`'s client inside itself. That's its own dependency, not serving.) Handlers turn requests into calls on root service interfaces, and turn the results, or the errors, into responses.

Files:
- `http/http.go`: the `Server` type, plus `encode`, `decode`, `render`, `respond` and `writeError`.
- `http/routes.go`: every route.
- `http/middleware.go`
- one file per noun with its handlers (`http/server.go` holds the handlers for `deploykit.Server`; the `Server` type in `http.go` is the HTTP server).
- `http/html/`: the dashboard's HTML, from the first page on. One file per page or component, each rendering domain values. It imports the root at most, never `http`. The template technology is the user's choice.

## `Server`: lifecycle

```go
package http

// Server serves the control plane's API and dashboard. It wraps net/http
// so that no other package needs to import it.
type Server struct {
	ln     net.Listener
	server *http.Server

	// Addr is the address to listen on. Defaults to ":8080".
	Addr string

	// ShutdownTimeout bounds how long Close waits for in-flight requests.
	ShutdownTimeout time.Duration
}

// NewServer returns a server that serves the given services.
func NewServer(
	logger *slog.Logger,
	servers deploykit.ServerService,
	sites deploykit.SiteService,
) *Server {
	return &Server{
		server:          &http.Server{Handler: newHandler(logger, servers, sites)},
		Addr:            ":8080",
		ShutdownTimeout: 10 * time.Second,
	}
}

// Open starts listening. A bind failure is returned here, synchronously.
func (s *Server) Open() error {
	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	s.ln = ln
	// Serve returns http.ErrServerClosed once Close runs. Failures after a
	// successful listen are rare enough that it isn't reported.
	go s.server.Serve(s.ln)
	return nil
}

// Close stops accepting connections and waits, up to ShutdownTimeout,
// for in-flight requests to finish.
func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), s.ShutdownTimeout)
	defer cancel()
	return s.server.Shutdown(ctx)
}

// URL returns the base URL, with the real port when Addr ends in ":0".
// Call it only after Open.
func (s *Server) URL() string {
	return "http://" + s.ln.Addr().String()
}
```

- **Services are constructor arguments**, one per line. Forgetting one is a compile error, not a nil panic on the first request. A test that doesn't use a service passes `nil` to say so.
- **Settings are fields with defaults.** `cmd` copies its config onto them before `Open`.
- **`Open` listens synchronously and then serves in a goroutine**, so "address in use" fails startup instead of a log line. The shutdown context in `Close` is fresh, not derived from a cancelled context, so the grace period actually applies.

## `routes.go`: the whole API surface

```go
// newHandler builds the mux and wraps it in the middleware every request gets.
func newHandler(
	logger *slog.Logger,
	servers deploykit.ServerService,
	sites deploykit.SiteService,
) http.Handler {
	mux := http.NewServeMux()
	addRoutes(mux, logger, servers, sites)

	var h http.Handler = mux
	h = recoverPanics(logger, h) // inside logRequests, so a panic's 500 is logged
	h = logRequests(logger, h)
	return h
}

// addRoutes lists every route the control plane serves.
func addRoutes(
	mux *http.ServeMux,
	logger *slog.Logger,
	servers deploykit.ServerService,
	sites deploykit.SiteService,
) {
	mux.Handle("GET /healthz", handleHealthz())

	mux.Handle("GET /servers", handleServerIndex(logger, servers))
	mux.Handle("POST /servers", handleServerCreate(logger, servers))
	mux.Handle("GET /servers/{id}", handleServerView(logger, servers))
	mux.Handle("PATCH /servers/{id}", handleServerUpdate(logger, servers))
	mux.Handle("DELETE /servers/{id}", handleServerDelete(logger, servers))

	mux.Handle("/", handleNotFound(logger))
}
```

- **Every route lives here, with its per-route middleware** (once auth exists, `requireAuth(logger, handleServerCreate(logger, servers))`). Bug reports arrive as URLs, so one file has to answer "what handles this?". Reading the routes together also shows naming that isn't consistent. Global middleware wraps the mux in `newHandler`.
- **`addRoutes` returns nothing and does nothing that can fail.** Anything fallible has already happened in `run` or in a constructor.
- **Use the standard mux** with method and path patterns (`"GET /servers/{id}"`, `r.PathValue("id")`). There is no third-party router.
- **The catch-all `/`** sends unknown paths through the same error funnel as everything else.

## Handlers: makers that return `http.Handler`

```go
// handleServerView returns a server as JSON.
func handleServerView(logger *slog.Logger, servers deploykit.ServerService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid server ID."))
			return
		}

		server, err := servers.FindServerByID(r.Context(), id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}

		if err := encode(w, r, http.StatusOK, server); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

// handleServerCreate creates a server from a JSON body.
func handleServerCreate(logger *slog.Logger, servers deploykit.ServerService) http.Handler {
	type request struct {
		Name string `json:"name"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, err := decode[request](r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		server := &deploykit.Server{Name: req.Name}
		if err := servers.CreateServer(r.Context(), server); err != nil {
			writeError(w, r, logger, err)
			return
		}

		if err := encode(w, r, http.StatusCreated, server); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}
```

- **Name handlers `handle<Noun><Verb>`**: `Index`, `View`, `Create`, `Update`, `Delete`, plus domain verbs (`handleSiteDeploy`). Related handlers then sort together.
- **A maker asks for exactly the dependencies it uses**, as arguments. No server struct carries dependencies that every handler can reach.
- **The maker's body runs once, at startup.** Prepare anything the handler reuses there, such as a parsed template or a compiled regexp. The closure only reads that shared data. Request state, and anything durable, never lives in the closure: it lives in a service.
- **Request and response types that only one handler uses are declared inside the maker.** Domain structs are encoded directly, since they carry JSON tags. Move a type to package level only once a second handler or a test needs it.
- **Validation is the domain's job.** The handler decodes the body and calls the service, which runs `Validate()` and returns `EINVALID` with a message. Handlers don't repeat the domain's checks.
- **The dashboard and the API share URLs.** `GET /servers/{id}/sites` is both the sites page and the sites JSON. The handler loads domain values through services, then calls `respond(w, r, status, page, data)`, which renders the `http/html` page when `Accept` names `text/html` and encodes `data` as JSON otherwise. That choice lives only in `respond`, and the error funnel uses it too. A page that only browsers use (a form) calls `render(w, r, status, page)` directly.

## Encode and decode

All JSON goes through these two functions, and all HTML through `render` (which sets `text/html`, writes the status, and renders an `http/html` page). Adding a format or a header is then a one-place change.

```go
func encode[T any](w http.ResponseWriter, r *http.Request, status int, v T) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

func decode[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		return v, fmt.Errorf("decode json: %w", err)
	}
	return v, nil
}
```

## Errors

There is one funnel. It reads the domain code, maps it to a status, writes the user-facing message, and logs only internal errors with their full chain.

```go
var codes = map[string]int{
	deploykit.ECONFLICT:       http.StatusConflict,
	deploykit.EINVALID:        http.StatusBadRequest,
	deploykit.ENOTFOUND:       http.StatusNotFound,
	deploykit.ENOTIMPLEMENTED: http.StatusNotImplemented,
	deploykit.EUNAUTHORIZED:   http.StatusUnauthorized,
	deploykit.EINTERNAL:       http.StatusInternalServerError,
}

// writeError writes err to the client as the status for its code and its
// user-facing message. Internal errors are logged; users see only
// "Internal error."
func writeError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	code, message := deploykit.ErrorCode(err), deploykit.ErrorMessage(err)
	if code == deploykit.EINTERNAL {
		logger.ErrorContext(r.Context(), "internal error", "method", r.Method, "path", r.URL.Path, "err", err)
	}

	status, ok := codes[code]
	if !ok {
		status = http.StatusInternalServerError
	}
	if err := encode(w, r, status, errorResponse{Error: message}); err != nil {
		logger.ErrorContext(r.Context(), "encode error response", "err", err)
	}
}

type errorResponse struct {
	Error string `json:"error"`
}
```

HTTP status codes exist only in this package. Services return domain codes and never pick a status. Once the dashboard exists, `writeError` renders an HTML error page for clients whose `Accept` names `text/html`, and JSON for everyone else, through the same `respond` choice.

## Middleware

Middleware is a plain `func(h http.Handler) http.Handler`, or takes its dependencies first. The example shows the shape; auth itself is not designed yet. The type is left unnamed on purpose: reading the signature is clearer than following an alias.

```go
// requireAuth answers EUNAUTHORIZED unless a user is logged in.
func requireAuth(logger *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if deploykit.UserIDFromContext(r.Context()) == 0 {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EUNAUTHORIZED, "You must be logged in."))
			return
		}
		h.ServeHTTP(w, r)
	})
}
```

- Authentication middleware resolves the session or API key to a user, and stores it with `deploykit.NewContextWithUser`. Handlers and services read it from there. The authentication design (sessions, API keys, the users service it needs) isn't decided yet: ask before building it. Its middleware is then wired in `newHandler` and its service passed to `NewServer`.
- When a middleware needs several dependencies, write a factory that returns the middleware: `newAuthenticate(logger, users) func(http.Handler) http.Handler`. Apply the result in `routes.go` or `newHandler`.

## A client in the same package

When another binary needs to call this API (a CLI, for example), the client goes here too. A `Client{URL}` plus `ServerService{Client}` implements `deploykit.ServerService` over HTTP, and turns status codes and `{"error": msg}` back into `deploykit.Errorf(code, msg)`. The calling binary then works with the same root interface, without a storage layer. Tests drive the server through this client, so each side tests the other.

## Tests

HTTP is tested mostly end to end, through `run`, against real SQLite. A test that needs a failure the real stack can't produce, such as an internal error from a service, builds `NewServer` with mocks from `mock/`. See [testing.md](testing.md#http).
