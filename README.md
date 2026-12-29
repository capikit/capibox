# capibox

Run containers on your own server, with one program that looks after them.

You say what you want in a YAML file, with a command or in the browser. capibox starts it, checks that it works, opens it at an address with HTTPS and starts it again when it fails.

```yaml
# site.yaml
kind: container
name: site
image: nginx:1.27-alpine
port: 80
copies: 2
health: /
---
kind: domain
name: shop.example.com
to: site
```

```bash
capibox apply -f site.yaml
```

Two copies start, and `https://shop.example.com` leads to them. Change the image and apply the file again: new copies start and are checked before the old ones go, so the address keeps answering.

## Why it exists

- **Simple:** a single program on the server. There is no database, web server or other container program to install, and all it keeps is in one folder.
- **Direct:** few kinds of thing, each a short file. The file, the command, the browser and the API use the same names for the same things.
- **Careful:** it checks what it starts. An update that does not work goes back by itself, and when something fails it says where and what to do.
- **Safe:** containers run without root, passwords are kept encrypted, and each person sees only the workspaces they belong to.

It looks after the containers of one server. To set up many servers over SSH there is its sister, capinfra.

## Install

On a server, this installs it and starts it as a service. It needs a 64-bit Linux, PC or ARM, with systemd:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server
```

On your own computer, this installs only the command, for you alone and without root:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
```

To build it from the code you need [Go](https://go.dev) 1.27 and [Bun](https://bun.sh) 1.5 or newer. `make build` makes `dist/capibox`.

To let Tab complete commands, options and names, put this at the end of `~/.zshrc` (for bash and fish, see `capibox completion`):

```bash
source <(capibox completion zsh)
```

## The first five minutes

### On a server, with a domain

**1. Point two names to the server.** Where you bought the domain, create two records of type `A` with the address of the server: `capibox.example.com`, for the panel, and `shop.example.com`, for the first container. Let ports 80 and 443 in.

**2. Install it.** Connect with `ssh root@192.0.2.10` and run:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

**3. Create your account.** The first one is the administrator of the server. This asks for the password:

```bash
sudo capibox local user create --email ana@example.com --name Ana
```

**4. Turn HTTPS on.** In `/opt/capibox/config.yaml`, find these lines and change what comes after the colon:

```yaml
public_host: capibox.example.com
acme:
  enabled: true
  email: ana@example.com
```

```bash
sudo capibox local restart
```

In a minute or two the panel opens at `https://capibox.example.com`. The certificates come from Let's Encrypt, and capibox renews them by itself.

**5. Run the first container.** Save the file at the top of this page as `site.yaml` and apply it:

```bash
sudo capibox apply -f site.yaml
```

Open `https://shop.example.com`. When it does not answer, this says where the way to it stops and what to do:

```bash
sudo capibox domain why shop.example.com
```

**6. Work from your own computer.** Install the command there and sign in once. You do not need SSH any more:

```bash
capibox login https://capibox.example.com
```

### On your own computer, without root

The computer has to run Linux. The second line makes the master key, which encrypts the passwords you save:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
capibox local keygen > ~/capibox.key
chmod 600 ~/capibox.key
capibox local run --master-key-file ~/capibox.key
```

Open `http://127.0.0.1:7171` and create your account. Then, in another terminal:

```bash
capibox container create site --image nginx:1.27-alpine --port 80
capibox domain create site.localhost --to site
```

`http://site.localhost:7171` answers. `Ctrl+C` in the first terminal stops capibox. If it says that containers are unavailable, see [Try it on your own computer](docs/install.md#try-it-on-your-own-computer).

Something went wrong? See [Troubleshooting](docs/troubleshooting.md).

## The commands

| I want to | Command |
|---|---|
| Keep a program running | `capibox container create site --image nginx:1.27-alpine --port 80` |
| Open it at an address | `capibox domain create shop.example.com --to site` |
| Update it | `capibox container edit site --image nginx:1.28-alpine` |
| Go back to the version before | `capibox container rollback site` |
| See whether everything works | `capibox status` |
| Know why something does not work | `capibox container why site` |
| Read what a program writes | `capibox container logs site -f` |
| Get into it | `capibox container shell site` |
| Run something once, to the end | `capibox run alpine:3 -- date` |
| Run something every night | `capibox job create night --image alpine:3 --schedule "0 3 * * *" --command date` |
| Save a password | `capibox secret create db --generate password` |
| See what is running now | `capibox running` |
| See what happened | `capibox events` |
| See what a file would change | `capibox diff -f site.yaml` |
| Apply a file, or a folder of them | `capibox apply -f site.yaml` |
| Write what exists to a file | `capibox export container site -o site.yaml` |
| See the fields of a file | `capibox explain container` |
| Change workspace or server | `capibox use` |
| Update the server | `capibox admin update` |

The commands follow a single rule: **the kind of thing and what to do with it**, like `capibox container list`. The kinds you use every day are `container`, `domain`, `job`, `volume` and `secret`, and the verbs repeat: `list`, `show`, `create`, `edit`, `delete`. What is about all the kinds stands alone, like `status` and `apply`.

A command that changes something says first where: the server and the workspace. All of them have `--help`.

## In the browser

The panel does the same things, on a computer or on a phone:

![The page of a container in the panel: whether it works, the way to it from the domain to the copies, and its details](docs/images/container.png)

**The path to it** is what `capibox container why` prints: the domain, HTTPS, the firewall and the copies, each with its state.

## The guides

1. [Install](docs/install.md): a server with HTTPS, your own computer, and what the installer makes.
2. [Containers](docs/containers.md): run a program, update it, go back, and look inside it.
3. [Domains](docs/domains.md): addresses with HTTPS, private networks and published ports.
4. [Firewalls and networks](docs/firewall.md): who may come in, and who talks to whom.
5. [Jobs](docs/jobs.md): what runs to the end, when asked or on a schedule.
6. [Volumes, secrets and configs](docs/volumes-and-secrets.md): the files, passwords and settings of containers.
7. [Images](docs/images.md): private registries, and images built on the server.
8. [Files](docs/files.md): everything in YAML, kept in Git and applied by itself.
9. [The command](docs/command.md): servers, workspaces, and output for scripts.
10. [People](docs/people.md): workspaces, projects, roles, limits and API keys.
11. [API and AI agents](docs/api.md): use it from other programs.
12. [Backups](docs/backups.md): make them, keep them and restore them.
13. [Update](docs/update.md): a new version, by hand or by itself.
14. [Settings](docs/settings.md): the options and where they live.
15. [Safety](docs/safety.md): what protects the server, and what is up to you.
16. [Troubleshooting](docs/troubleshooting.md): what each message means.
17. [Internals](docs/internals.md): how it works inside.
18. [Development](docs/development.md): set up, test and change the code.
