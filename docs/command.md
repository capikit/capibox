# The command

`capibox` does from a terminal, or from a script, what you do in the panel. The same program is the server and the command. The server already has it, and [one line](../README.md#install) installs it on your own computer.

## Sign in to a server

```bash
capibox login https://capibox.example.com --name harbor
```

1. The browser opens a page of the server. Check that it shows the same code as the terminal.
2. If you have several workspaces, choose the one to start in, and press **Authorize**.
3. The terminal says who you are signed in as. From now on every command acts on that server.

`--name` is what you will call the server in other commands. On a computer without a browser, open the address it prints on any other device. You have 10 minutes to answer.

The terminal gets an API key of its own, listed in **Settings**, **My account**, **API keys**. Delete the key there to end the access of that terminal: `capibox logout` only makes your computer forget it.

On the server itself you do not sign in: `sudo capibox` followed by a command already acts on it, as its administrator.

## Choose the server and the workspace

One sign-in covers all your workspaces on that server. `capibox use` lists your servers and workspaces, with `*` on the ones the next command acts on:

```text
   SERVER  ADDRESS                      ACCOUNT          VERSION  UPDATE
*  harbor  https://capibox.example.com  ana@example.com  v0.2.0
   test    https://test.example.com     ana@example.com  v0.2.0

   WORKSPACE      ROLE
*  Harbor Coffee  owner
   Marketing      editor
```

| I want to | Command |
|---|---|
| Change workspace | `capibox use Marketing` |
| Change server | `capibox use test` |
| Change both | `capibox use test/Marketing` |
| Run one command somewhere else, without changing | add `--workspace Marketing` or `--context test` |

An empty list says in which workspace it looked, and which others have something.

## How a command is built

Say the kind, then what to do with it, then its name: `capibox container restart site`. The verbs are the same for every kind:

| Verb | What it does |
|---|---|
| `list` | Shows all of them. The kind alone does the same: `capibox container` |
| `show` | Shows one, with how it is |
| `create` | Makes one, from what you type or from a file |
| `edit` | Changes the fields you name, and keeps the others |
| `delete` | Removes one, after asking |

Each kind has actions of its own, such as `restart`, `logs` and `run`. `--help` after any command shows its options, with examples.

Each field is a flag, so `memoryMb: 256` is `--memory-mb 256`. `--set` reaches any field by its path, and an `edit` without flags opens the file in your editor:

```bash
capibox container edit site --copies 3 --env LOG_LEVEL=debug
capibox container edit site --set health.readiness.path=/health
capibox container edit site
```

## See how things are

`capibox status` counts what the workspace has, says what does not work and names the command that shows more:

```text
Server:    harbor (https://capibox.example.com)
Version:   v0.2.0
Workspace: Harbor Coffee (your role: owner)

KIND       TOTAL  OK  BUSY  FAILED  IDLE
container  5      4   -     1       -
domain     3      3   -     -       -
job        2      -   -     -       2

Not working (1):
  container/shop: the program ended (exit code 1): cannot open the orders file
      capibox container why shop
```

`capibox events` lists what happened, `capibox running` each copy and each run of a job, and `capibox top` the memory and the CPU they use.

## Before something changes

A command that changes something says first where it is about to act:

```text
→ harbor (https://capibox.example.com), workspace Harbor Coffee
```

`delete` also asks if you are sure. `--dry-run` says what would change, and changes nothing.

## In a script

With `-o json` or `-o yaml`, a command that shows something prints only the data. When a command fails it ends with an exit code other than zero, so the script can stop there. `--yes` answers the question of `delete`:

```bash
capibox container list -o json | jq -r '.[].name'
capibox container delete site --yes
```

A script does not sign in. Make a key in **Settings**, **My account**, **API keys**, with the access **Terminal and REST API**, and set these variables:

| Variable | What it holds |
|---|---|
| `CAPIBOX_SERVER` | The address, such as `https://capibox.example.com` |
| `CAPIBOX_TOKEN` | The key |
| `CAPIBOX_WORKSPACE` | The workspace, by name. Needed when the key reaches more than one |

[Files](files.md#deliver-from-git) has a whole example: a delivery at each change of the code.

## This computer, or the server

Two groups of commands sound alike and act on different machines:

| Group | Where it acts | For what |
|---|---|---|
| `capibox admin` | The server you are signed in to, from anywhere | Update it, its accounts, invites, backups and HTTPS |
| `capibox local` | The computer where you type it | Install and start the service, its settings, a lost password, a restore |

`capibox local update` brings the command of your computer to the latest version.

## Tab

These lines let the Tab key complete commands, options and names: after `capibox container logs`, it offers the containers of the workspace. Run the one for your shell, once, and open a new terminal:

```bash
echo 'source <(capibox completion zsh)' >> ~/.zshrc
echo 'source <(capibox completion bash)' >> ~/.bashrc
```

## When a command is refused

| What you see | What to do |
|---|---|
| `not logged in` | Run `capibox login` with the address of your server |
| `the server refused the token` | The key was deleted. Sign in again |
| `not allowed` | Your role in the workspace, or the key, does not allow it |
| `no workspace chosen` | Choose one with `capibox use`, or set `CAPIBOX_WORKSPACE` in a script |
| `container "site" not found in this workspace` | See which workspace you are in with `capibox status`, then check the name |
| `cannot reach` | Check the address, and whether the server is on |
| `Warning`, with the versions of your command and of the server | Run `capibox local update` |
