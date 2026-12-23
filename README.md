<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
  <img src=".github/assets/banner-light.svg" alt="Six servers, each wired to the deploykit logo in the middle">
</picture>

<h1>deploykit</h1>

**Your own platform, on your own servers**

[What you can do](#what-you-can-do) &nbsp;·&nbsp; [Coming next](#coming-next) &nbsp;·&nbsp; [Try it](#try-it) &nbsp;·&nbsp; [CLI](#install-the-cli) &nbsp;·&nbsp; [Contribute](#contribute) &nbsp;·&nbsp; [App catalog](https://github.com/deploykitdev/catalog)

</div>

<br>

Hosted platforms are easy, but you rent them and play by their rules. Your own servers are yours, but looking after them is work. deploykit is for having both: you own the servers, and it does the looking after.

> [!WARNING]
> deploykit is in active development. Things will change and break, so **don't use it in production yet**.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/screenshot-dark.png">
  <img src=".github/assets/screenshot-light.png" alt="Creating a server in the deploykit dashboard">
</picture>

## What you can do

- **Create a server in a few clicks,** and see what it costs before you do.
- **Bring a server you already have,** from any provider or your own cupboard.
- **See how each one is doing,** right now, and when its disk will fill up.
- **Update deploykit once,** and its agent on every server follows.
- **Automate it,** with an API and access tokens.

## Coming next

- [ ] Deploy your apps
- [ ] Install apps from the [catalog](https://github.com/deploykitdev/catalog)
- [ ] Domains
- [ ] Logs
- [ ] Backups
- [ ] Invite your team

Some of these screens are in the dashboard already, marked **Mocked**.

## Try it

On Linux, download it and start it:

```sh
curl -fLo deploykit https://github.com/deploykitdev/deploykit/releases/latest/download/deploykit-linux-amd64
chmod +x deploykit
./deploykit serve --http localhost:8080 --insecure-http
```

On an ARM machine, use `deploykit-linux-arm64`. Then open http://localhost:8080 and create your account.

<details>
<summary><b>Building it yourself, on macOS or Linux</b></summary>

<br>

You need [Go](https://go.dev/dl/), [Node](https://nodejs.org) and [pnpm](https://pnpm.io/installation).

```sh
git clone https://github.com/deploykitdev/deploykit.git
cd deploykit
go generate ./ui ./agentdist
go build ./cmd/deploykit
./deploykit serve --http localhost:8080 --insecure-http
```

</details>

<details>
<summary><b>Running it on a server</b></summary>

<br>

- **Use HTTPS.** Put deploykit behind a reverse proxy such as Caddy, and leave out `--insecure-http`, which is only for your own computer.
- **Create your account straight away.** The first person to open a new install gets it.
- **Tell your servers where to find it.** Set `--agent-url` to its address, such as `https://deploykit.example.com`.
- **Back up all of `deploykit_data`.** The key in it unlocks the database beside it, so you need both.

</details>

## Install the CLI

`deployctl` is for your own computer, macOS or Linux. Today it checks apps for the [catalog](https://github.com/deploykitdev/catalog) and runs them with Docker, so you can try one before you share it.

```sh
os=$(uname -s | tr A-Z a-z) arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLo deployctl "https://github.com/deploykitdev/deploykit/releases/latest/download/deployctl-$os-$arch"
chmod +x deployctl
sudo mkdir -p /usr/local/bin && sudo mv deployctl /usr/local/bin/
```

Run `deployctl` to see its commands, and the same lines again to update it.

## Contribute

Ideas, bug reports and pull requests are welcome. To work on deploykit, start it with one command and it picks up your changes as you save:

```sh
go run ./internal/dev
```

[`CLAUDE.md`](CLAUDE.md) explains how it's designed and why, and [`brand/README.md`](brand/README.md) how it should look. Want to add an app? That happens in the [catalog](https://github.com/deploykitdev/catalog).

## License

[Apache 2.0](LICENSE)
