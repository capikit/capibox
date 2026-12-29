# Install

capibox runs as a service on a Linux server, and you use it from a browser or a terminal. This page installs it, gives it an address with HTTPS and says where everything is.

## What you need

| What | How much |
|---|---|
| A server or computer with Linux | 64-bit, PC or ARM, with systemd, the part of Linux that starts services. It is tested on Ubuntu 24.04 |
| A way in | A user who may use `sudo` |
| Memory | About 100 MB for capibox itself. Add what your containers need |
| Disk | About 200 MB to start. Images, volumes and backups fill it later |
| A domain | Optional. With one, people reach the panel and your containers from anywhere |

There is no database, web server or other container program to install first.

## On a server

Connect to it with `ssh root@192.0.2.10`, with the user and the address your hosting company gave you, and run:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

It downloads the latest version, checks its signature and starts capibox as a service, which also starts with the machine. `--public-ports` lets it answer on ports 80 and 443. It worked when you see:

```text
==> capibox is running: http://127.0.0.1:7171
    On a fresh install, open it to create the first administrator.
```

Running the line again updates capibox. `--version v0.2.0`, at the end, installs that version.

### Keep a copy of the master key

The installer made a master key and tied it to this machine. It encrypts every password you save in capibox. This shows it:

```bash
sudo systemd-creds decrypt --name=master_key /etc/credstore.encrypted/capibox.master_key -
```

Copy the line it prints to your password manager, away from the server. If the installer warned that the key is stored unencrypted, which happens on older systems, show it with `sudo cat /etc/credstore/capibox.master_key`.

> [!WARNING]
> Without the master key nobody can read the saved passwords again, not even from a backup. No backup holds it.

### Create your account

```bash
sudo capibox local user create --email ana@example.com --name Ana
```

It asks for a password of at least 8 characters, twice, and does not show what you type. This first account is the administrator of the server; after it, people come in only [by invitation](people.md#invite-somebody). Create it before the server has an address, so that nobody does it for you.

To do it in the browser instead, run `ssh -L 7171:127.0.0.1:7171 root@192.0.2.10` on your own computer, leave it open and go to `http://127.0.0.1:7171`.

On the server itself, `sudo capibox` works from now on without signing in. From your own computer, [sign in once](command.md#sign-in-to-a-server).

## Give the panel an address

HTTPS protects what goes between the browser and the server. The certificate is free, and capibox renews it by itself.

### On a server open to the internet

1. Where you bought your domain, create a record of type `A` with the name `capibox` and the address of the server.
2. Let [ports 80 and 443](#ports-to-open) in.
3. Open the settings with `sudo nano /opt/capibox/config.yaml`, find these lines and change what comes after the colon:

```yaml
public_host: capibox.example.com
acme:
  enabled: true
  email: ana@example.com
```

4. Run `sudo capibox local restart`.

In a minute or two `https://capibox.example.com` opens the panel. The certificate comes from Let's Encrypt, and turning this on accepts its terms. From now on every [domain](domains.md) you create gets one too.

`public_host` counts only the first time. Later, [change the address of the panel](domains.md#change-the-address-of-the-panel) like any other domain.

### On a network at home or at the office

A server that the internet does not reach can have HTTPS too, with a free name from DuckDNS or deSEC, two DNS services.

1. Create an account at `duckdns.org` and choose a name there, such as `harbor-coffee`.
2. On the server, run the command below and paste the token of that account when it asks.
3. In a minute or two, `https://harbor-coffee.duckdns.org` opens the panel, and names under it, like `site.harbor-coffee.duckdns.org`, are ready for your containers.

```bash
sudo capibox admin https set --provider duckdns --domain harbor-coffee
```

The same is in the panel: press the square with your initials, then **Settings**, **Server**, **Domain and HTTPS**. The name works only on your network. If it does not open there, allow it in the router: some refuse names that lead to private addresses.

### Behind another web server

When another program already answers on ports 80 and 443, make it pass your domain on to `http://127.0.0.1:7171`. It has to keep the original host name, send `X-Forwarded-For` and `X-Forwarded-Proto`, and let WebSocket connections through. Leave `acme` off, set these lines and run `sudo capibox local restart`:

```yaml
public_host: capibox.example.com
secure_cookies: true
trusted_proxies: [127.0.0.1, "::1"]
```

## Ports to open

| Port | What answers there | Open it |
|---|---|---|
| 22 | SSH, your way into the server | Yes |
| 80 and 443 | The panel and your containers, by their domains | Yes, when you use a domain |
| 7171 | The panel, inside the server | No |
| 30000 to 30999 | Containers that [publish a port](domains.md#publish-a-port-instead) | Only the ones you use |

Many hosting companies have a firewall on their site: open the ports there. Ubuntu also has its own. If your SSH uses another port, write it in place of 22, or you lock yourself out:

```bash
sudo ufw allow 22,80,443/tcp
sudo ufw enable
```

## Try it on your own computer

Your computer has to run Linux. Nothing here needs root:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
capibox local keygen > ~/capibox.key
chmod 600 ~/capibox.key
capibox local run --master-key-file ~/capibox.key
```

The first line installs the command for you alone, in `~/.capibox`. The second makes the master key, and the third lets only you read it. The last one starts capibox and keeps the terminal busy. When it says that it is running, open `http://127.0.0.1:7171` and create your account. `Ctrl+C` stops it, and the last line starts it again another day: what you made is in `~/.capibox/data`.

Recent versions of Ubuntu let only the programs on a list run containers. The panel then says **Containers are unavailable on this server**. This puts capibox on the list; stop it, run the line and start it again:

```bash
sudo ~/.capibox/bin/capibox local allow-containers
```

Limits of memory and CPU, and how much each container uses, work only when capibox is installed as a service.

## What the installer makes

| Place | What it holds |
|---|---|
| `/opt/capibox/config.yaml` | The [settings](settings.md) |
| `/opt/capibox/capibox.env` | Settings that are secret, such as a database password |
| `/opt/capibox/data` | Everything you create, and the [backups](backups.md) |
| `/opt/capibox/bin/capibox` | The program, linked from `/usr/local/bin/capibox` |
| `/etc/credstore.encrypted/capibox.master_key` | The master key, which only this machine can read |
| `/etc/systemd/system/capibox*` | The service, its ports and its updates |

It also makes a system user, `capibox`, without the powers of an administrator. The service and all the containers run as that user.

## Start, stop and read the log

| I want to | Command |
|---|---|
| See whether it runs and answers | `capibox local status` |
| Stop it, and start it | `sudo capibox local stop` and `sudo capibox local start` |
| Start it again, with changed settings | `sudo capibox local restart` |
| Follow its log | `sudo capibox local logs -f` |

Containers go on running while capibox is stopped. A restart waits up to 10 minutes for the runs of jobs and the image builds under way; `--now` cuts them instead.

## Remove it

`sudo capibox local uninstall` stops capibox and its containers and removes the service. Your data, the settings and the master key stay, so installing again brings everything back.

> [!WARNING]
> `sudo capibox local uninstall --purge` also deletes the data, the backups kept with it and the master key, for good. Download first what you want to keep. It asks you to type `delete`.

On your own computer, delete your containers and volumes first, because their files belong to other users of the system. Then stop capibox and delete the folder `~/.capibox` and the link `~/.local/bin/capibox`.
