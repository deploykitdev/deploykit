<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/logo-dark.svg">
  <img src="brand/logo.svg" alt="deploykit" height="48">
</picture>

deploykit is a self-hosted platform for running apps on your own servers. It is one Go program with a dashboard, a JSON API and a SQLite database, and it manages each server through a small agent.

> [!WARNING]
> deploykit is in early development. It can create and manage servers, but it **can't deploy apps to them yet**. There are no releases, and anything may change.

## What works today

- **Servers:** create them at Hetzner Cloud from the dashboard, or bring your own Linux server with one command.
- **Agent:** each server runs `deploykit-agent`, which connects over WebSocket, SSH or its own port, and upgrades itself when deploykit does.
- **Metrics:** live usage, with minutes kept for 7 days and hours for a year.
- **Organizations:** servers and provider accounts belong to an organization, whose members have roles.
- **API:** the dashboard uses only the JSON API, so a script with an access token can manage servers too.
- **App catalog format:** `deployctl` checks a catalog's apps and runs them on your computer with Docker Compose.

Deployments, domains, logs and backups aren't built yet. Dashboard screens drawn ahead of their feature show made-up data and carry a **Mocked** badge.

## Try it

You need the Go version in [`go.mod`](go.mod) or newer, Node 20 or newer, and pnpm.

```sh
git clone https://github.com/deploykitdev/deploykit.git
cd deploykit
go generate ./ui ./agentdist
go build ./cmd/deploykit
./deploykit serve --http localhost:8080 --insecure-http
```

Open http://localhost:8080 and create the first account. Registration closes after that.

`--insecure-http` lets you log in without HTTPS, so use it only on your own computer. Anywhere else, leave it out and put deploykit behind a reverse proxy that serves HTTPS. Set `--agent-url` to the address your servers can reach deploykit at.

Everything is kept in `deploykit_data`, including the key that encrypts your provider credentials. **Back up the key along with the database:** one is no use without the other.

`./deploykit serve --help` lists every setting.

## Develop

```sh
go run ./internal/dev
```

This serves the dashboard and the API at http://localhost:8080 and picks up your changes as you save.

```sh
go test ./...
pnpm --dir ui test
```

[`CLAUDE.md`](CLAUDE.md) records the design decisions, and [`brand/README.md`](brand/README.md) the dashboard's design language.

## License

[Apache License 2.0](LICENSE)
