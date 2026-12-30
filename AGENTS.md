# AGENTS.md

For everyone who changes the code of **capibox**, people and AI agents. Read this first, then
[docs/development.md](docs/development.md), which says how each thing is done. A change that alters
a rule, a command or where something is corrects this file in the same pull request.

## What capibox is

One program on a Linux server that runs containers and looks after them: copies, health, updates,
domains with HTTPS, jobs, volumes, secrets, networks, firewalls, images and their builds. It has a
container engine of its own, so nothing else is installed, and it needs no root to be tried on a
computer. People use it with the command `capibox`, YAML files, the panel in the browser, the REST
API, or an AI agent connected to `/mcp`.

It is one of a family. Each works alone, and each completes the others:

- **capinfra** looks after many servers over SSH, from your own computer.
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

- **Nothing goes straight to `main`.** A short branch for each task (`feat/…`, `fix/…`, `docs/…`), a
  pull request, and CI passes before the merge.
- **Conventional Commits**: `fix(gateway): keep the domain when its container is stopped`. The body
  says why. Before v1 there is no `!` and no `BREAKING CHANGE:`.
- **The merge that raises `VERSION` is the release**, a pull request of its own when there is enough
  to deliver. GitHub builds it and publishes a pre-release. Who has the release key builds the same
  files, compares and signs them; servers take only what is signed. The templates have their own
  signed list.
- **One way in: the REST API.** The panel, the command, the files, the manifests folder and `/mcp` go
  through `/api/v1`. A handler checks, calls the service (`infra.Manager` for resources) and writes
  the activity log; it changes nothing by itself. Every field is in the API and in the files, and
  every action has a command. Every route has its entry in `internal/api/reference.go`.
- **What servers keep stays good.** The schema is a series of migrations in Go, for SQLite, Postgres
  and MySQL. One that was released is never edited: a change is a new file that keeps the data.
  Settings, files and what the API answers keep working too. When that is not possible, ask first.
- **Every change has tests.** A fix has one that fails without it. A feature has unit tests, one
  through the API, and one in a browser when it has a screen. At least 85% of the Go statements that
  a change adds or edits are run by tests, and the total does not go below `.coverage-baseline`.
- **Every change is reviewed for security** with [this list](docs/development.md#security-review), and
  the pull request says what was looked at. What is loaded belongs to the workspace, input has a
  limit, connections to addresses that people choose go through `internal/netguard`.
- **Nothing private anywhere**: code, tests, docs, commits, messages. No secret, no name or address of
  a person, no detail of a real server. Use `Ana`, `ana@example.com`, `example.com` and `192.0.2.10`.
- **Every screen that a change touches is used at 1280 px and at 390 px**, in the light and in the
  dark theme. Everything can be reached and tapped, and nothing is cut or scrolls sideways.
- **The panel speaks English, Portuguese and Spanish.** Every text goes through `t()`, with the three
  in `internal/ui/web/src/lib/i18n`. Its components are those of `.claude/skills/shadcn-svelte`.
- **The docs move with the code**: `README.md`, `docs/`, the help of the commands, `capibox explain`,
  `deploy/config.example.yaml` and the pictures of a screen that changed, in the same pull request.
  Pictures come from a scratch server with made-up data.
- **No names of other products** in code, docs or messages, except where one is the subject (a
  database of a template). Learn from them; never copy their code, words or screens.
- **Look for a proven component before writing one** that is not about capibox itself: its
  maintenance, licence and size, and how much code it saves. The pull request says what was seen.
- **Permissive licences only** (MIT, BSD, Apache-2.0, ISC, MPL-2.0). One exception: the official runc
  program, carried whole, has a library under LGPL-2.1 inside. `NOTICE` says so.
- **One binary that needs nothing else**: `CGO_ENABLED=0`, with the panel and runc inside. What is
  missing on a computer turns one feature off and says so.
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
| sign, with the release key | `make sign-templates`, then `make sign-release VERSION=v1.2.3` |

## Where things are

| Folder | What it has |
|---|---|
| `internal/cli` | the root command, and `capibox local`: the server of this machine |
| `internal/ctl` | the commands that act on a server, through the API |
| `internal/config` | the settings; all of them are in `schema.go` |
| `internal/app` | puts the server together, starts it and stops it |
| `internal/api` | the REST API, signing in, and `/mcp` |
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
| `internal/docker` | the other engine, for a machine that has it already |
| `internal/runconfig` | variables and files from secrets and configs, read as a container starts |
| `internal/routing` | from an address to a container: domains, HTTPS, published ports, their log |
| `internal/firewall`, `dnscert` | who may come in; HTTPS on a private network, proved through DNS |
| `internal/netguard` | the way out, to addresses that people choose |
| `internal/auth`, `crypto` | passwords, sessions and keys; the secrets under the master key |
| `internal/events`, `imagepull` | the history of each resource |
| `internal/drain`, `wallcron`, `signals` | stopping without cutting work; schedules; stop signals |
| `internal/backup`, `update` | copies of the whole server; finding and installing releases |
| `internal/templates`, `autodeploy` | the list of templates; the manifests folder |
| `internal/service`, `deploy/` | the systemd service; `install.sh` and the example of settings |
| `internal/ui/web` | the panel; its browser tests are in `e2e/` |
| `templates/`, `brand/` | the official templates, outside the binary; the pictures of the mascot |
| `scripts/`, `.github/` | what the Makefile and CI run |

## Read next

- [docs/development.md](docs/development.md): how each thing above is done.
- [docs/internals.md](docs/internals.md): how the parts fit, from a file to a running container.
- [README.md](README.md): what people read first, and the index of the guides.
