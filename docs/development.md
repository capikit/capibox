# Development

How to change capibox: build it, try it, test it, and deliver it. The rules are in [AGENTS.md](../AGENTS.md), and how the parts fit is in [Internals](internals.md).

## Set up

You need Linux, Git, [Go](https://go.dev/dl/) (the version is in `go.mod`) and [Bun](https://bun.sh). This builds the panel and the program, and starts a server only for you, with a folder and a key of its own:

```bash
make build
mkdir -p /tmp/box
dist/capibox local keygen > /tmp/box/key
CAPIBOX_DATA_DIR=/tmp/box/data CAPIBOX_MASTER_KEY_FILE=/tmp/box/key dist/capibox local run
```

Open `http://127.0.0.1:7171` and create your account. When Linux does not let a normal user run containers, as on recent Ubuntu, run `sudo dist/capibox local allow-containers` once.

In another terminal, give the command a file of settings of its own, so that it never touches the servers you use:

```bash
export CAPIBOX_CTL_CONFIG=/tmp/box/ctl.yaml
dist/capibox login http://127.0.0.1:7171
dist/capibox run alpine:3 -- date
```

Containers go on running when the server stops. Delete the ones you made before you throw the folder away.

`make backend` builds only the program, and `make dev-web` shows the panel on port 5173 and changes it as you write, beside the server on 7171.

## Where a change goes

| To add | Write |
|---|---|
| A field or an action of a kind | Its type and its description in `internal/infra/resource`, what uses it in its part, and its words in `infra.json` |
| A route of the API | The handler in `internal/api`, and its entry in `reference.go` with the access it needs |
| A setting | `internal/config/schema.go`, then `go run . local config example > deploy/config.example.yaml` |
| A table or a column | A new [migration](#the-database), and the type of the row in `internal/store` |
| How a release is found, checked, installed or signed | [release](https://github.com/capikit/release), which other tools of the family use too. `internal/update` only says whose releases they are |
| A screen | `internal/ui/web/src/routes`, its texts in three languages, and a line in `e2e/phone-targets.spec.ts` |
| A message that people see | English in the code. When the panel shows it, its words in `said.json` |

Go code follows `gofmt` and `go vet`. An error says what happened and what to do, `domain.Invalid` names the field that is wrong, and a comment says why, not what. `internal/domain` reads and writes nothing.

## Tests

A fix comes with a test that fails without it. A feature comes with tests of its rules, one that goes through the API, and one in a browser when it has a screen.

| Command | What it runs |
|---|---|
| `go test ./...` | The tests in Go. Those with real containers are skipped where the machine cannot run them |
| `make cover` | The same, and the rule: tests run 85% of the statements that the branch adds or edits, and the total stays above `.coverage-baseline` |
| `make limits` | Memory, processor and process limits, for real |
| `make race` | What runs at the same time, with the race detector |
| `make e2e` | The panel in a browser, on a server made for it |
| `cd internal/ui/web && bun run check && bun test src` | The types and the unit tests of the panel |
| `scripts/battery.sh OUT` | All that CI runs, side by side, and what failed at the end |

- `make cover` compares with `origin/main`, so fetch it first, and names each line that no test runs. When the total grows, raise `.coverage-baseline` with the number that CI printed.
- `scripts/battery.sh OUT go web` runs only some parts: `panel`, `vet`, `go`, `web`, `e2e`, `cover`, `limits`, `leaks`, `race`, `databases` and `release`. It uses the whole machine, so put `nice` before it.
- `CAPIBOX_TEST_REQUIRE=engine` turns the skipped tests with containers into failures, as in CI.
- The browser of `make e2e` is installed once: `cd internal/ui/web && bun run playwright install chromium`. The tests are in `e2e/`, and run on a desktop (1280 px) and on a phone (390 px).
- `internal/api/foreign_ids_test.go` asks each route for things of another workspace. A route with a new kind of thing fails there until the test knows how to make one.

## The database

The tables are made by migrations in `internal/store/migrations`, one file for each change, named after its time and what it does: `20270105101500_alter_jobs_add_note.go`. The server runs the new ones when it starts, and `capibox local migrate status` lists them.

- A migration that was released is never edited. A change is a new file, and it keeps the data that servers already have.
- Each file has its own copy of the tables it makes, which never changes. The types in `internal/store` change with the code, and `schema_test.go` fails when the two do not agree.
- The same file serves SQLite, Postgres and MySQL. `scripts/test-databases.sh` tries them all.
- Migrations only add, so the version before still works with the database after an update that went back.

## The panel

It is in `internal/ui/web`: Svelte 5, Tailwind and shadcn-svelte, whose rules are in the folder that [AGENTS.md](../AGENTS.md) names. Pages are in `src/routes`, and what they share is in `src/lib`.

- Use the components there are, in `src/lib/components`: `OptionSelect` for a choice, `Tip` for a hint, `TimePicker`, `SchedulePicker`, and `confirmAction` and `askText` for questions. Never the plain ones of the browser.
- What opens over a page is a centered `Dialog`, which fills the screen on a phone. Nothing slides in from the side, except the menu of the phone.
- Colors come from the tokens in `src/routes/layout.css`, never written by hand: gray graphite, one caramel accent, and green only for what worked. Dark is the default, and light is as good.
- Things open and move in 220 to 380 ms, as an answer to what the person did. Lists do not move by themselves.
- Every text goes through `t()`, in English, Portuguese and Spanish: `dict.ts` for the panel, `infra.json` for the kinds and their fields, `said.json` for what the server answers. It says what happens in the words of who uses it.

### Check a screen

Use each screen you changed, do not only look at it, at 1280 px and at 390 px, in the light and in the dark theme:

- Everything can be reached and tapped. A target has 40 px, and none is under the bar at the bottom or the keyboard.
- Dialogs and menus fit, scroll inside when they are long, and can be closed.
- The page never scrolls sideways. A wide table scrolls in its own box, or becomes a list.
- Long names wrap or are shortened, and no text covers another.
- The task of the screen can be done from beginning to end on the phone.

A screen that does not work on a phone is a bug, and is corrected in the same pull request.

### Check a picture

The pictures of the pages are in `docs/images`, taken in the dark theme from a server made for it, with made-up data. The logo, the icons and the poses of the capybara are made from the files in `brand/` by `brand/tools/build.py`, and are never drawn again. Before a picture comes in:

1. Look at it at full size and at the smallest size it is shown, beside the ones it goes with: 16 and 32 px for the icon of the page, 28 px for the mark at the top, about 120 px for a pose.
2. On the capybara, the mouth is inside the lower part of the snout, under the nostril, and never on the cheek. The eyes have the same size, the ears are small and round, and the paws and toes are the right number.
3. It reads as a capybara, with a long and blunt snout, and not as a bear or a dog.
4. There is no text or mark in it, the background is clean, and nothing private shows.
5. It is seen beside the one it replaces, and approved.

One that fails is made again as a picture, or left out.

## The docs

`README.md` and the pages of `docs/` are for who uses capibox; this page and [Internals](internals.md) are for who changes it. A change corrects them in the same pull request.

- One page for each subject, in English, in the order of the README. After the title, a line says what the page is for.
- `README.md` has three languages, English, Portuguese and Spanish, changed together. The examples, the commands and the links are the same in each: `internal/cli/readme_test.go` checks it.
- Short sentences and common words. An example works as it is.
- Bold is only for names on the screen, exactly as the panel writes them in English.
- `internal/cli/guide_test.go` checks the links, the commands, the examples and the size, and `guideNames.test.ts` the names in bold.

## Templates

A template fills in what a new container leaves out: `capibox container create orders-db --template postgres`. Each is a file in `templates/`, outside the program, and servers get them as one signed list. It only writes fields that a container has:

```yaml
template: cache
title: Cache
help: a small store in memory, with a password made for it
brand: redis
versions: ["8", "7"]
secret: [password]
container:
  image: redis:8
  port: 6379
  memoryMb: 128
  env:
    REDIS_PASSWORD: {secret: "${name}", key: password}
  command: [sh, -c, 'exec redis-server --requirepass "$REDIS_PASSWORD"']
  login: {type: redis, secret: "${name}", key: password}
```

- `${name}` is the name of the container, and `${name_}` the same with `_` in place of `-`.
- `secret` lists the passwords to make. A password is never written in a template.
- `login` says how to open the program, so that other containers can find it. `with` asks for one of those: see `templates/wordpress.yaml`.
- Use the official image, with a version. Write `help` in the other two languages in `infra.json`.
- To try it, put the file in the folder `templates` of the data folder of your server. Create a container with it, restart it, and see that its files are still there.
- Then run `make templates`, which gives the list its next number. CI fails without it.

## Security review

Who writes a change reviews it with this list before the pull request, and says there what was looked at. A new way in, a new kind of access or a change to signing in gets a second look at the whole.

What could leak, in the code, the tests, the docs and the messages of the commits:

- [ ] No key, token or password, not even one for tests that works somewhere.
- [ ] No name, address or phone of a person, and no address, port or path of a real server.
- [ ] Errors and logs say what went wrong without showing a secret. Something of another workspace is "not found", never "forbidden".
- [ ] Nothing tells how to use a weakness that is not corrected yet.

What the code does:

- [ ] Access: a new route is in `reference.go` with the right access, and loads what it needs within the workspace. A key that only reads changes nothing.
- [ ] What comes in: it has a limit of size and is checked before it is used. Paths go through `os.Root`, values go to the database as parameters, and nothing that people write reaches a shell.
- [ ] What goes out: a connection to an address that people choose goes through `netguard`.
- [ ] What is shown: a file that people sent is never served as a page of the panel.
- [ ] Accounts: checking a password has a limit of tries, and signing in is always in the activity log.
- [ ] Activity: every change is written there, with who made it.
- [ ] Libraries: a new one has a permissive licence, is looked after, and has a fixed version. A download is checked by its sum.
- [ ] Tests: a correction of security has one that fails without it.

`go run github.com/capikit/checks/cmd/check-private origin/main HEAD` looks for addresses, keys and home folders in what a branch adds, and `go run github.com/capikit/checks/cmd/check-private all HEAD` in the whole history, before the first push of a repository. CI runs it, and gitleaks too. A line that has to stay ends with `private-check: ignore`.

If something leaked, change the key or the password first. Taking it out of the code comes after, because copies of the repository already have it.

## Pull requests

Work on a short branch, with small commits that follow [Conventional Commits](https://www.conventionalcommits.org). The pull request says why, how it was tested, which screens were used and what the security review found.

CI runs what the change needs. When only the docs change, it runs the tests that read them. When only the panel changes, it runs its tests, the browser and those. For the rest it runs everything, on amd64 and arm64, and on the three databases. All of it passes before the merge.

## Releases

A release is a pull request that only raises `VERSION`. After the merge GitHub builds it and publishes a pre-release, which no server takes yet. Its notes are the file `.github/notes/v1.2.3.md`, with the name of the version, or else the list of pull requests. Who has the release key then runs, on their own computer:

1. `make sign-templates`, when the list of templates changed. It shows what changes, asks for the password of the key, signs the list of `main` and publishes it. Servers take it within 12 hours. The next step refuses to go on without it.
2. `make sign-release VERSION=v1.2.3`. It asks for the password first, and then nobody has to wait: it builds the same files, compares them with the published ones, signs their sums and marks the release as the latest. A version whose tag is not in `main` is refused.

Servers and the installer take only what is signed. The key is in `~/.config/capikit/release.key`, or in the file that `CAPIKIT_RELEASE_KEY` names, and serves the whole family. Keep a copy of it and of its password: without them, each server has to be updated by hand.

`make new-key` makes the key, only when there is none, and writes its public half in `internal/update/release.pub`, `deploy/install.sh` and `SECURITY.md`. `tools/release` says what is signed, and [release](https://github.com/capikit/release) does the work.

A new version of runc comes as a pull request of Dependabot. Run `scripts/fetch-runc.sh --update`, which checks the sums against the keys of its maintainers, then the tests, and commit both files.
