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
- **Install an app from the [catalog](https://github.com/deploykitdev/catalog),** with its database and passwords made for you.
- **Automate it,** with an API and access tokens.

## Coming next

- [ ] Deploy your apps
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
- **Open UDP port 51831** if some of your servers are at home or behind a router, so they can find each other. If your address goes through a proxy such as Cloudflare, also set `--network-observer` to one that reaches the machine directly, such as `203.0.113.7:51831`.
- **Back up all of `deploykit_data`.** The key in it unlocks the database beside it, so you need both.

</details>

## Install the CLI

`deployctl` is for your own computer, macOS or Linux. Today it manages your servers, checks apps for the [catalog](https://github.com/deploykitdev/catalog) and runs them with Docker, so you can try one before you share it.

```sh
curl -fsSL https://raw.githubusercontent.com/deploykitdev/deploykit/main/cmd/deployctl/install.sh | sh
```

The [script](cmd/deployctl/install.sh) checks the download against the release's checksums and puts it in `/usr/local/bin`, or in `DEPLOYCTL_DIR` if you set it. Run it again to update.

Log in with your deploykit's address, then open the link it shows and approve the login in the dashboard:

```sh
deployctl login https://deploykit.example.com
```

Then manage your servers:

```sh
deployctl server                     # list them
deployctl server create              # make one at a provider; it asks for the rest
deployctl server add nas             # add a Linux server of your own
deployctl server show nas            # its status, agent and usage
deployctl server delete nas
```

`deployctl server help` lists the rest. In scripts, give every answer as a flag, `--yes` to confirm, and `--json` to read the result.

<details>
<summary><b>More than one deploykit, and CI</b></summary>

<br>

Name each further login, and switch between them:

```sh
deployctl login https://deploykit.work.com --context work
deployctl context                    # list them
deployctl context use default        # switch
deployctl whoami --context work      # use one for a single command
```

`DEPLOYCTL_CONTEXT` picks one for a whole terminal. In CI, make a token in the dashboard and set `DEPLOYCTL_URL` and `DEPLOYCTL_TOKEN` instead of logging in.

If you're in several organizations, `deployctl org` lists them and `deployctl org use <name>` switches. `--org` or `DEPLOYCTL_ORG` picks one without switching.

</details>

## Contribute

Ideas, bug reports and pull requests are welcome. To work on deploykit, start it with one command and it picks up your changes as you save:

```sh
go run ./internal/dev
```

[`CLAUDE.md`](CLAUDE.md) explains how it's designed and why, and [`brand/README.md`](brand/README.md) how it should look. Want to add an app? That happens in the [catalog](https://github.com/deploykitdev/catalog).

## License

[Apache 2.0](LICENSE)
