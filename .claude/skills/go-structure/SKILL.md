---
name: go-structure
description: Where Go code goes in deploykit and what shape it takes. Use before adding or moving a package, file, domain type, interface, store, HTTP handler, subcommand, mock or test, and when asked to organize, restructure or review the layout.
---

# Go structure for deploykit

Packages are **layers**, not groups. The root package `deploykit` is the domain: the nouns and contracts of a deployment platform, with no technology in them. Every other package is an **adapter** that connects the domain to one dependency, or a binary under `cmd/` that wires adapters together. Imports point inward, toward the root, so no cycle is possible.

```
deploykit (root)   domain types, service interfaces, errors, context helpers, workflows. Imports only the stdlib.
  ↑
sqlite, http, ssh… one adapter per dependency, named after it. Imports root + its dependency.
mock               hand-written test doubles of root interfaces. Imports root only.
  ↑
cmd/deploykit       control plane binary: config, flags, wiring.
cmd/agentd          agent binary that runs on each managed server: same rules, its own adapters.
cmd/deployctl       CLI that people run on their own computers: same rules, its own adapters.
```

This layout serves three binaries in one module. The root has no dependencies, so the agent and the CLI link the domain without linking the database or the dashboard. Each binary imports only the adapters it uses.

## Where does it go?

| You are adding | It goes in |
|---|---|
| A domain noun (server, site, deployment) | Root, in `<noun>.go`: the struct, `Validate()`, the `<Noun>Service` interface, `<Noun>Filter`, `<Noun>Update`. See [domain.md](references/domain.md). |
| A business rule that needs only domain types | Root, in its noun's file (`CanEditSite(ctx, site) bool`). |
| A rule that needs a query (unique name, permission on a related row) | The storage adapter's helper functions. |
| A workflow that coordinates several services: deploy a site (record it, tell the agent, notify on failure), or a worker that polls for pending deployments | Root, as a type named for its job (`Deployer`). Its constructor takes root interfaces, and it does all I/O through them. A worker is such a type with `Open`/`Close`. See [domain.md](references/domain.md#workflows). |
| Code that talks to a database, SSH, Docker, a cloud or email API, the filesystem | The adapter package named after that dependency (`sqlite`, `ssh`, `docker`, `postmark`), behind a root interface. Create it with its first real code. |
| Conversion between a domain struct and a row, a versioned wire message, or any payload shaped differently from the domain struct | The adapter, never the root. (The JSON tags on domain structs are the control plane API's representation of them, and are the one exception.) |
| A query or migration | `sqlite/`. See [storage.md](references/storage.md). |
| An HTTP endpoint or a dashboard page | A `handle<Noun><Verb>` maker in `http/<noun>.go`, with its route in `http/routes.go`. See [http.md](references/http.md). |
| Config, a flag, an env var, wiring | `cmd/<binary>/`. Library types never read config files or env. See [main.md](references/main.md). |
| A subcommand (`user create`) | `cmd/<binary>/<name>.go` (`user.go`): `cmd/deploykit` if it runs on the control plane's machine and opens its data, `cmd/deployctl` if a person runs it on their own computer. It is a `run<Name>` function dispatched from `run`. Nested commands (`runUserCreate`) live in their parent's file. The command wires adapters directly, as `serve` does. |
| Agent ↔ control plane communication | Root: the interface for what the agent does (`AgentService`). The wire messages, their versioning, and both ends (client for the control plane, server for the agent) go in the one adapter package for that transport. The transport isn't chosen yet: ask before creating that package. See [main.md](references/main.md#the-agent). |
| A test double for a root interface | `mock/<noun>.go`. |
| A test helper several packages share | `internal/<pkg>test/` (`internal/sqlitetest`), which may import the package it helps test. |
| A dev-only tool | `internal/<name>/`. |
| A test | Beside the code, in the `_test` package. End-to-end tests of the control plane's HTTP API go in `cmd/deploykit/*_test.go` (`package main`, because they call `run`). See [testing.md](references/testing.md). |

If nothing fits, ask whether the code does I/O itself: through a driver, a client library, `os/exec`, the filesystem or the network. If it does, it belongs to the adapter of whatever it talks to. If it doesn't, it is domain and goes in the root: either a rule, or a workflow that does its I/O only through root interfaces. A package that exists only to break an import cycle means the code is in the wrong layer: move it, don't add a third package.

## Rules every change follows

1. **The root imports only the standard library.** It never imports another package in this module or a third-party package. If a domain type seems to need a driver type, the code using that type belongs in an adapter.
2. **Adapters don't import each other.** When one adapter needs another's capability, it takes a root interface, as a constructor argument, and `cmd` passes in the implementation. The one exception is presentation code an adapter owns, such as `http/html` under `http`. Logic that needs two adapters at once is a workflow in the root (see the table above).
3. **A package exists when it has code.** Start with the root and the one adapter the feature needs. Never add `pkg/`, `util/`, `common/`, `models/`, `handlers/`, or a placeholder package. Inside a package, stay flat: many files, one package.
4. **The package name is part of every name.** `sqlite.ServerService`, `mock.ServerService`, `http.Server`, never `sqlite.SQLiteServerService` or `users.User`. Adapters take the dependency's name even when it shadows the stdlib: `http` is the package that serves the control plane's API and dashboard. The only other package that may serve HTTP is the agent channel's adapter, if that channel turns out to be HTTP. An adapter that *calls* a remote HTTP API (`postmark`) uses `net/http`'s client inside itself, and tests use `net/http` freely. Alias the import (`dkhttp`) only in a file that needs both.
5. **One concept per file, named after it, mirrored across packages.** `server.go` in the root, `sqlite/server.go`, `http/server.go` and `mock/server.go` all deal with servers. The most important type goes first, then its constructor and methods, with small helpers at the bottom. A file that passes ~1000 lines is holding two concepts. The exception is `http/routes.go`, which lists every route in one place.
6. **Constructors take required dependencies; exported fields hold optional settings.**
   - `NewX(deps...)` takes everything the type can't work without (services, a file path), and sets defaults for the rest.
   - Callers may change exported fields before `Open()`, and each field's comment gives its default.
   - Anything that holds a connection, listener or goroutine has `Open() error` and `Close() error`, and is used once: no reopen, no reconfiguring while it runs.
   - No functional options and no `XConfig` struct arguments. Config structs exist only in `cmd`.
   - Constructors return concrete types.
7. **Interfaces earn their place.**
   - Every service a transport or workflow calls is a root interface, even with one implementation. That interface is what keeps `http` from importing `sqlite`.
   - Anything else gets an interface only once a second implementation exists. An adapter that needs to fake part of a third-party library declares a small interface of just the methods it calls, in its own package.
   - Every implementation asserts its interface at compile time: `var _ deploykit.ServerService = (*ServerService)(nil)`.
8. **Errors are domain values.** Adapters translate library errors into `*deploykit.Error` codes (`ENOTFOUND`, `ECONFLICT`, `EINVALID`…). Anything they don't recognise becomes an internal error that users see only as "Internal error." Where an error alone wouldn't say what failed, wrap it with what you called: `fmt.Errorf("insert server: %w", err)`. A thin method passing on its helper's error returns it as is. Each transport has one function that turns an error into a response. See [domain.md](references/domain.md#errors).
9. **No package-level mutable state.**
   - No `init()` except to compute constant values.
   - No global `flag` or `slog` defaults, and never set `http.DefaultClient`.
   - Build info set by `-ldflags` into `main` is the one allowed package var.
   - State lives in values that `run` constructs.
10. **`context.Context` comes first** on every method that does I/O or can block. The program's lifetime context starts in `run`. The acting user travels in the context, through root helpers. Test helpers are the exception to "first": they take `tb` first, then `ctx`. How a CLI command or a worker acts with no logged-in user is not designed yet: ask before adding a bypass.
11. **APIs are synchronous.** Goroutines belong to a component that starts them in `Open` and stops them in `Close`, or to `run`. Guard shared state with a mutex, locked and unlocked in a single function. Channels are for signalling (done, a result), not for guarding state.

## Building a feature

Work outward from the domain, one layer at a time:

1. Name the domain types and the service interface in the root.
2. Implement the interface in the adapter, with tests against the real dependency.
3. Add the mock, if a test in a higher layer needs one.
4. Expose the feature through the transport (HTTP handler, CLI subcommand, agent message).
5. Wire it in `cmd`, and cover the path end to end through `run`.

You're done when every new identifier sits in the layer the table names, the root still imports only the stdlib, and `go vet ./... && go test ./...` passes.

## References

Read the reference for the layer you're touching:

- [domain.md](references/domain.md): the root package: entity files, the service interface shape, filters and updates, errors, context helpers.
- [storage.md](references/storage.md): the `sqlite` adapter: `DB` and `Tx`, transaction-per-call services, SQL helpers, migrations, authorization in queries.
- [http.md](references/http.md): the `http` adapter: `Server`, `routes.go`, handler makers, encode and decode, middleware, the error funnel, the client.
- [main.md](references/main.md): `cmd/` binaries: `run`, signals, config and flags, subcommands, wiring order, the agent.
- [testing.md](references/testing.md): test packages, `Must*` helpers, mocks, end-to-end through `run`, what to leave untested.
- [code.md](references/code.md): line of sight, naming, and the Go features this codebase avoids.
- [sources.md](references/sources.md): where each rule comes from, where Ben and Mat disagree and which side this skill takes, and when to deviate.
