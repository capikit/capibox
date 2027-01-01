# AGENTS.md

For everyone who changes the code of **capibox**, people and AI agents. Read this first, then
[docs/development.md](docs/development.md), which says how each thing is done. A change that alters
a rule, a command or where something is corrects this file in the same pull request.

## What capibox is

One program on a Linux server that runs containers and looks after them: copies, health, updates,
domains with HTTPS, jobs, volumes, secrets, networks, firewalls, images and their builds. It has a
container engine of its own, so nothing else is installed, and it needs no root to be tried on a
computer. People use it with the command `capibox`, YAML files, the panel in the browser, the REST
API, or an AI agent connected to `/api/v1/mcp`.

It is one of a family. Each works alone, and each completes the others:

- **capiops** looks after many servers over SSH, from your own computer.
- **capibox** runs the containers of one server.
- **capiflow** runs workflows, and asks a capibox for what needs a container. Workflows, apps
  and tables belong there.

Everything on a server is of a kind: container, domain, job, image, build, registry, volume, secret,
config, network, service, firewall or addresses. A kind has the same verbs and the same fields in the
API, the files, the command and the panel. There is no kind pod, deployment or route.

## How work is done

- Code, comments, messages, docs and commits are in **plain, short English**: concrete words, no
  jargon, no selling. Say "containers". Talk to the person you work with in their own language.
- The request says what is wanted; you find how. Ask only what is a real decision: the direction of
  the product, or what cannot be undone.
- Small steps that work, each with its tests and its docs. Nothing is left half done or for later.
- Try a change on a scratch server, never on one that somebody uses.
- Only [Bun](https://bun.sh), never node, npm or npx. No command that deletes files in the Makefile.

## Rules

What is the same in every tool of the family is in [the standard of capikit](https://github.com/capikit/.github/blob/main/STANDARD.md):
the commands, the files, the API, the panel, the languages, the mascot, what never goes in a public
repository, tests and releases. Read it once. Here is what is particular to capibox, or easy to forget:

- **Nothing goes straight to `main`**: a short branch, a pull request, and CI passes before the merge.
  Before 1.0.0 a commit has no `!` and no `BREAKING CHANGE:`.
- **One way in: the REST API.** The panel, the command, the files, the manifests folder and `/api/v1/mcp` go
  through `/api/v1`. A handler checks, calls the service (`infra.Manager` for resources) and writes
  the activity log; it changes nothing by itself. Every route has its entry in
  `internal/api/reference.go`.
- **What servers keep stays good.** The schema is a series of migrations in Go, for SQLite, Postgres
  and MySQL. One that was released is never edited: a change is a new file that keeps the data.
  Settings, files and what the API answers keep working too. When that is not possible, ask first.
- **Every change has tests**, and `make cover` checks the 85% and `.coverage-baseline`.
- **Every change is reviewed for security** with [this list](docs/development.md#security-review), and
  the pull request says what was looked at. What is loaded belongs to the workspace, input has a
  limit, connections to addresses that people choose go through `netguard`.
- **Nothing private anywhere**: code, tests, docs, commits, messages.
  `go run github.com/capikit/checks/cmd/check-private` looks.
- **Every text of the panel goes through `t()`**, with the three languages in
  `internal/ui/web/src/lib/i18n`. Its components are those of `.claude/skills/shadcn-svelte`.
- **The docs move with the code**: `README.md` in its three languages, `docs/`, the help of the
  commands, `capibox explain`, `deploy/config.example.yaml` and the pictures of a screen that changed.
  Pictures come from a scratch server with made-up data.
- **The templates have their own signed list**, apart from the releases.
- **One exception to the licences**: the official runc program, carried whole, has a library under
  LGPL-2.1 inside. `NOTICE` says so. With runc and the panel in it, the binary needs nothing else, and
  what is missing on a computer turns one feature off and says so.
- **The server never makes or writes its master key.** It reads it from `CAPIBOX_MASTER_KEY`,
  `CAPIBOX_MASTER_KEY_FILE` or `--master-key-file`, and does not start without one. Only
  `capibox local install` makes one, once, and hands it to systemd, encrypted for that machine.
- **The panel answers on capibox's own port**, apart from the domains, so that a wrong domain never
  locks the administrator out.

## Commands

| To | Run |
|---|---|
| build everything | `make build`: the panel, then `dist/capibox` |
| build only the program | `make backend` (`make runc` once, before `go build` or `go test` by hand) |
| start a scratch server on port 7171 | `CAPIBOX_DATA_DIR=$(mktemp -d) CAPIBOX_MASTER_KEY=$(dist/capibox local keygen) dist/capibox local run` |
| see the panel change as you write | `make dev-web`, beside that server |
| test the program | `go test ./...` |
| check the coverage rule | `make cover` |
| test limits, and what runs at the same time | `make limits`, `make race` |
| test the panel | `cd internal/ui/web && bun run check && bun test src` |
| test the panel in a browser | `make e2e` (once: `cd internal/ui/web && bun run playwright install chromium`) |
| run all that CI runs | `scripts/battery.sh OUT` |
| note a changed template | `make templates` |
| build the files of a release | `make web release` |
| sign, with the release key (`make new-key` makes it, once) | `make sign-templates`, then `make sign-release VERSION=v1.2.3` |

## Where things are

| Folder | What it has |
|---|---|
| `internal/cli` | the root command, and `capibox local`: the server of this machine |
| `internal/ctl` | the commands that act on a server, through the API |
| `internal/config` | the settings; all of them are in `schema.go` |
| `internal/app` | puts the server together, starts it and stops it |
| `internal/api` | the REST API, signing in, and `/api/v1/mcp` |
| `internal/infra` | the one place that changes resources: list, create, edit, delete, apply, diff, export |
| `internal/infra/resource` | the kinds: fields, actions, how a file is read, merged and compared |
| `internal/infra/supply` | images, builds, registries, volumes, networks |
| `internal/infra/workload` | containers, services, jobs, secrets, configs |
| `internal/infra/gateway`, `access` | domains and published ports; firewalls and addresses |
| `internal/infra/desk`, `internal/parts` | what those four share; the test that keeps them apart |
| `internal/domain` | the things capibox knows and their rules, without input or output |
| `internal/store` | the database: a file for each table; the schema is in `migrations/` |
| `internal/orchestrator` | keeps containers as asked: copies, health, updates, going back, sleep |
| `internal/jobs` | runs of jobs, their schedules, and containers that run once |
| `internal/container` | the container engine, with `oci` (images), `build` (recipes) and `runc` |
| `internal/runconfig` | variables and files from secrets and configs, read as a container starts |
| `internal/routing` | from an address to a container: domains, HTTPS, published ports, their log |
| `internal/firewall`, `dnscert` | who may come in; HTTPS on a private network, proved through DNS |
| `internal/crypto` | whose the sealed secrets are, and where the master key comes from |
| `github.com/capikit/…` | what the tools share, each in a repository of its own: `release` (with `autoupdate` and `signing`), `auth` (passwords and keys), `vault` (sealed secrets), `netguard` (the way out), `containers` (the client of Docker), `wallcron` (schedules), `checks` (the commands of CI) |
| `internal/events`, `imagepull` | the history of each resource |
| `internal/drain`, `signals` | stopping without cutting work; stop signals |
| `internal/backup`, `update` | copies of the whole server; whose releases these are (`release` finds and installs them) |
| `internal/templates`, `autodeploy` | the list of templates; the manifests folder |
| `internal/service`, `deploy/` | the systemd service; `install.sh` and the example of settings |
| `internal/ui/web` | the panel; its browser tests are in `e2e/` |
| `templates/`, `brand/` | the official templates, outside the binary; the pictures of the mascot |
| `tools/templates` | gives the list of templates its number, and packs it to be signed |
| `tools/release` | the command that makes the release key, and signs releases and the list of templates |
| `scripts/`, `.github/` | what the Makefile and CI run |

## Read next

- [docs/development.md](docs/development.md): how each thing above is done.
- [docs/internals.md](docs/internals.md): how the parts fit, from a file to a running container.
- [README.md](README.md): what people read first, and the index of the guides.
