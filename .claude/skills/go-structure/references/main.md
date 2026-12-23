# Binaries under `cmd/`

Each deployable is one directory under `cmd/`: `cmd/deploykit` is the control plane, `cmd/agentd` runs on each managed server, and `cmd/deployctl` is the CLI people run on their own computers. A binary is an adapter between the operator (terminal, environment, config, signals) and the domain. It is the only place that builds concrete adapters and wires them together, by hand, with no DI framework. The domain packages are a library, and each binary is one client of it.

## `main` calls `run`

```go
package main

// Set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	err := run(context.Background(), os.Args, os.Getenv, os.Stdout, os.Stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return // the flag set has already printed usage for -h
	}
	msg := err.Error()
	var e *deploykit.Error
	if errors.As(err, &e) {
		msg = e.Message
	}
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func run(
	ctx context.Context,
	args []string,
	getenv func(string) string,
	stdout, stderr io.Writer,
) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(args) < 2 {
		return errors.New("usage: deploykit <serve|user|version> [flags]")
	}
	switch args[1] {
	case "serve":
		return runServe(ctx, args[2:], getenv, stderr)
	case "user":
		return runUser(ctx, args[2:], getenv, stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[1])
	}
}
```

- **`run` takes the operating system as arguments and returns an error.** Tests call it like any other function, in parallel, each with its own args, env and output. The parameter list says what the program touches. Add `stdin io.Reader` only when a command reads it, and drop any parameter that no command uses.
- **`main` is the only place that touches `os.Args`, `os.Getenv`, the `os` streams or `os.Exit`.** It prints the error once. Users see the message of a `*deploykit.Error`; anything else prints in full, for the operator.
- **Signals are handled inside `run`, not in `main`**, so the deferred `stop` actually runs; `os.Exit` skips deferred calls. The first SIGINT or SIGTERM cancels `ctx` and everything unwinds. If a second signal must force-quit, `run` owns that too.
- **Flags use `flag.NewFlagSet` per command**, never the global `flag` package. Env vars come from `getenv`, never `os.Getenv`, so tests can set them without `t.Setenv` and still run in parallel.
- **Subcommands are functions, one file per top-level command**: `serve.go` holds `runServe`, and `user.go` holds `runUser` plus the nested `runUserCreate` it dispatches to. Each takes `args` and only the parts of the OS it uses. `run` dispatches on `args[1]`, and `runUser` on `args[0]` of what it receives.
- **A control-plane subcommand wires the adapters it needs directly**, as `runServe` does. Once the user model exists, `user create` opens `sqlite` and calls `sqlite.NewUserService(db)`. Flags shared by several commands (`--data`) are registered by one helper, `addDataFlag(fs, getenv)`, so they don't drift apart. The `http` client is for separate binaries that reach the control plane over the network.

## Config

Config is the translation between what an operator types and what the library types expect, so it lives only in `package main`.

```go
func runServe(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) error {
	fs := flag.NewFlagSet("deploykit serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	httpAddr := fs.String("http", envOr(getenv, "DEPLOYKIT_HTTP", ":8080"), "HTTP listen `address`")
	dataDir := fs.String("data", envOr(getenv, "DEPLOYKIT_DATA", "deploykit_data"), "data `directory`")
	if err := fs.Parse(args); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(stderr, nil))

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	db := sqlite.NewDB(filepath.Join(*dataDir, "deploykit.db"))
	db.Logger = logger
	if err := db.Open(); err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	servers := sqlite.NewServerService(db)
	sites := sqlite.NewSiteService(db)

	srv := http.NewServer(logger, servers, sites)
	srv.Addr = *httpAddr
	if err := srv.Open(); err != nil {
		return fmt.Errorf("open http server: %w", err)
	}
	defer srv.Close()

	logger.Info("listening", "url", srv.URL())
	<-ctx.Done()
	return nil
}

func envOr(getenv func(string) string, key, fallback string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return fallback
}
```

- **Precedence:** a flag beats its env var, and the env var beats the default. A config file, if one is ever added, is a struct in `main` with `DefaultConfig()` and `ReadConfigFile(path)`. Its values are copied onto library fields. Library types never see YAML or env.
- **The wiring order is fixed:**
  1. parse;
  2. build the logger;
  3. open storage;
  4. build the services, then the workflows, and open the workers;
  5. build and open the transports;
  6. wait on `<-ctx.Done()`;
  7. close in reverse.

  `defer` gives the reverse order for free. The HTTP server shuts down gracefully before the database it reads from closes.
- **`main` is the only place that knows every concrete type.** If a type reaches into another adapter, the dependency belongs in its constructor arguments, as a root interface, wired here.
- **Long-running work that isn't HTTP**, such as the deployment worker, is a root workflow with `Open`/`Close` (see [domain.md](domain.md#workflows)). It is built from the concrete services and opened at step 4, before the transports, and closed in reverse. It logs a failed iteration and keeps going. It doesn't stop the process.

## The agent

`cmd/agentd` follows the same rules: `main` → `run`, flags and env in `main`, adapters wired by hand. It imports the root and only the adapters an agent needs. It never imports `sqlite`, the dashboard, or the control plane's `http` package. The root has no dependencies, so the agent links the domain for free.

The agent and the control plane talk over a channel whose transport is not chosen yet. Wherever the code goes, it follows this split:

- **Root:** what the control plane asks an agent to do, as an interface (`AgentService`, with methods like `Deploy(ctx, *Deployment) error`), plus the domain types those methods take. The control plane's services depend on this interface, and tests use `mock.AgentService`.
- **One transport adapter package:**
  - holds the wire messages, their protocol version, and the conversion between them and domain types;
  - holds the client that implements `deploykit.AgentService` for the control plane, and the server the agent runs;
  - is named after the protocol it speaks. `http` is already the control plane's server, so an HTTP-based channel needs another name.

  Deployed agents lag behind the control plane, so every message carries a version, and a change keeps the previous version working. That compatibility work stays in this package.
- **The agent's local work** (running commands, writing files, managing services on the host) goes in adapters named after what they drive (`systemd`, `docker`). Each implements a root interface named for the capability (for example, a container runtime). The agent's side of the transport calls an agent-side root type that uses those interfaces to carry out `AgentService` requests, wired in `cmd/agentd`. Agree on the interface names with the user when the agent work starts.

Choosing the transport, and the package name that follows from it, is a decision for the user. Ask before creating that package.

## The CLI

`cmd/deployctl` follows the same rules, with one file per top-level command (`catalog.go`). It never imports `sqlite` or opens the control plane's data: a command that needs the control plane reaches it over the API, through the `http` client. A command that works only on the person's computer wires the adapters it needs, as `catalog run` does with `catalog` and `docker`.

## `internal/`

`internal/` holds code that is neither domain nor a reusable adapter:
- `internal/<pkg>test/`: test helpers for one package that tests in several packages share (`internal/sqlitetest.MustOpenDB`). It imports the root and the package it helps test.
- `internal/<name>/`: dev-only tooling, or a helper several binaries need (signal handling, logger setup) that is not part of deploykit's API. It imports the root at most.

A domain type or an adapter never goes in `internal/`.
