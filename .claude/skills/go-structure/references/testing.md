# Tests

The aim is that a passing suite means the program can ship. That rules out a pyramid of mocked unit tests that repeat each other, so tests run the real thing wherever the real thing is cheap. SQLite and the program itself are cheap. SSH to a real server, a cloud provider's API and a deployed agent are not.

| Layer | Test against | Why |
|---|---|---|
| Root domain | Plain calls (`Validate`, rules) | Pure code, no setup. |
| `sqlite` | Real SQLite in `tb.TempDir()` | The SQL is the behaviour. A mocked database tests nothing. |
| `http` | The whole program through `run`. Mocks from `mock/` only to force failures the real stack can't produce. | Covers routing, middleware, auth, migrations and the error funnel together. |
| Adapters to costly or remote systems (SSH, cloud APIs, the agent channel) | A fake server (`httptest.NewServer`) or the adapter's consumer-side interface, plus mocks of the root interface in callers | Real calls are slow, cost money, or need machines. |
| `cmd` | `run` itself, end to end | The wiring is the thing under test. |

Write a unit test for logic that is genuinely tricky, such as version negotiation or a scheduling rule. Delete a unit test that only repeats what an end-to-end test proves.

## Conventions

- **External test packages.** `sqlite_test`, `http_test` and `deploykit_test` test the exported API the way a caller uses it, which shows when that API is awkward. Use the internal package (`package sqlite`) only for an unexported helper too intricate to reach through the API. The `cmd` tests are `package main`, because `run` is unexported.
- **Standard library only.** Assert inline with a message that names the value:
  ```go
  if got, want := server.Name, "web-1"; got != want {
  	t.Fatalf("Name=%q, want %q", got, want)
  }
  ```
  Compare a struct field by field. Use `reflect.DeepEqual` only for values without a `time.Time`, because times need `Equal`. Don't add an assertion or mocking library.
- **Name subtests by outcome**: `t.Run("OK", ...)`, `t.Run("ErrNameRequired", ...)`, `t.Run("ErrNotFound", ...)`. Each subtest builds what it needs and reads top to bottom. Use a table only for a pure function with many input and output pairs.
- **Assert on codes and messages, not on error strings:**
  ```go
  if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
  	t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
  }
  ```
  Test the codes an interface's doc comment promises. Don't test that every `if err != nil` returns, or that `encoding/json` decodes a field.
- **Parallel by default.** Avoid globals, use `getenv` instead of `t.Setenv`, and give every instance its own temp dir and port. Then `t.Parallel()` works everywhere.
- **Control time and randomness through fields.** Set `db.Now` to a fixed clock. Inject any source of randomness that a test needs to be deterministic.

## Helpers

Helpers are named `Must<Verb><Thing>`. They take `tb testing.TB`, call `tb.Helper()`, fail with `tb.Fatal`, and register their own cleanup.

```go
// MustOpenDB returns a new, open DB in a temporary directory.
// It is closed when the test ends.
func MustOpenDB(tb testing.TB) *sqlite.DB {
	tb.Helper()
	db := sqlite.NewDB(filepath.Join(tb.TempDir(), "db"))
	if err := db.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := db.Close(); err != nil {
			tb.Error(err)
		}
	})
	return db
}

// MustCreateServer creates a server in the database, or fails the test.
func MustCreateServer(tb testing.TB, ctx context.Context, db *sqlite.DB, server *deploykit.Server) *deploykit.Server {
	tb.Helper()
	if err := sqlite.NewServerService(db).CreateServer(ctx, server); err != nil {
		tb.Fatal(err)
	}
	return server
}
```

When a test needs extra behaviour around a real type, wrap it with embedding instead of adding test hooks to production code. For example, `type Server struct{ *dkhttp.Server; Servers *mock.ServerService }` built by `MustOpenServer(tb)`, which creates the mocks and passes them to `dkhttp.NewServer`. A wrapper can hold mocks, pin the clock, turn off background loops through their exported settings, or check invariants in `Close`.

Helpers shared across packages go in `internal/<pkg>test` (for example `internal/sqlitetest`), because `_test.go` files can't be imported.

## Storage

```go
func TestServerService_CreateServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := MustOpenDB(t)
		s := sqlite.NewServerService(db)
		ctx := context.Background()

		server := &deploykit.Server{Name: "web-1"}
		if err := s.CreateServer(ctx, server); err != nil {
			t.Fatal(err)
		}
		if server.ID == 0 {
			t.Fatal("expected ID to be set")
		}

		got, err := s.FindServerByID(ctx, server.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := got.Name, "web-1"; got != want {
			t.Fatalf("Name=%q, want %q", got, want)
		}
		if !got.CreatedAt.Equal(server.CreatedAt) {
			t.Fatalf("CreatedAt=%v, want %v", got.CreatedAt, server.CreatedAt)
		}
	})

	t.Run("ErrNameRequired", func(t *testing.T) {
		db := MustOpenDB(t)
		err := sqlite.NewServerService(db).CreateServer(context.Background(), &deploykit.Server{})
		if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != "Server name required." {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
```

Once authorization exists, every rule gets a test proving that another user can't see or change the row.

## HTTP

### End to end through `run` (the default)

```go
// startServer runs the program's serve command on a port the kernel
// picks, and stops it when the test ends. The server logs its URL once
// it listens (main.md), so that line says it is ready.
func startServer(t *testing.T) string {
	t.Helper()
	dataDir := t.TempDir() // registered before the cleanup below, so removed after run returns

	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		args := []string{"deploykit", "serve", "--http", "127.0.0.1:0", "--data", dataDir}
		err := run(ctx, args, func(string) string { return "" }, io.Discard, pw)
		pw.CloseWithError(fmt.Errorf("run returned: %v", err))
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("run: %v", err)
		}
	})

	urls := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			if _, u, ok := strings.Cut(sc.Text(), "msg=listening url="); ok {
				urls <- u
				break
			}
		}
		io.Copy(io.Discard, pr) // keep later log lines from blocking the server
		close(urls)
	}()
	select {
	case url := <-urls:
		if url == "" {
			t.Fatal("serve exited before listening")
		}
		return url
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't start listening")
		return ""
	}
}
```

Don't pick a free port in the test and pass it in: it is released before the server binds it, so parallel tests can take the same one, and a test can end up talking to another test's server. Binding `:0` in the server leaves no gap. `Open` listens before the log line is written, so requests sent after it wait in the socket's queue, and the test needs no polling of `/healthz`.

Tests then call the API through the package's client if it has one, so the client is tested too, or through `net/http`. This exercises the real routes, middleware, migrations and error funnel, exactly as production runs them. These tests live in `cmd/deploykit/<noun>_test.go` (`package main`), and name subtests by outcome, such as `TestServerCreate/ErrConflict`. Once authentication exists, routes behind `requireAuth` need a logged-in client: add a `MustLogin` helper then.

### With mocks (to force a failure)

```go
func TestServerView_InternalError(t *testing.T) {
	servers := &mock.ServerService{
		FindServerByIDFn: func(ctx context.Context, id int) (*deploykit.Server, error) {
			return nil, errors.New("disk on fire")
		},
	}
	srv := dkhttp.NewServer(slog.New(slog.DiscardHandler), servers, nil)
	srv.Addr = "127.0.0.1:0"
	if err := srv.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })

	// GET srv.URL()+"/servers/1"; expect 500 and body {"error":"Internal error."}.
}
```

## Mocks

There is one shared `mock` package, written by hand: one file per root interface, and one function field per method.

```go
package mock

var _ deploykit.ServerService = (*ServerService)(nil)

type ServerService struct {
	FindServerByIDFn func(ctx context.Context, id int) (*deploykit.Server, error)
	FindServersFn    func(ctx context.Context, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error)
	CreateServerFn   func(ctx context.Context, server *deploykit.Server) error
	UpdateServerFn   func(ctx context.Context, id int, upd deploykit.ServerUpdate) (*deploykit.Server, error)
	DeleteServerFn   func(ctx context.Context, id int) error
}

func (s *ServerService) FindServerByID(ctx context.Context, id int) (*deploykit.Server, error) {
	return s.FindServerByIDFn(ctx, id)
}

// ...one forwarding method per field.
```

- **A test sets only the functions it expects to be called.** An unexpected call hits a nil function and panics, which fails the test loudly.
- **Check arguments inside the function**, and capture them in the test's closure variables. Mocks don't record calls.
- **Mock a root interface only when the real implementation is costly or remote**, or to inject an error. When the real thing is cheap, use it.
- **An adapter faking part of a third-party client** declares a consumer-side interface of just the methods it calls, and keeps its fake in its own `_test.go`. Only root interfaces go in `mock`.

## Running

- After every change: `go vet ./... && go test ./...`.
- Before committing: `go test -race ./...`.
- A test that needs something the machine might not have, such as a Docker daemon or a real server, is skipped under `-short` and documented in that test's doc comment.
