# Settings

capibox works without touching any setting. This page shows where they are, how to change one, and which ones people change most.

## Change a setting

They are in one file, `/opt/capibox/config.yaml`. Every setting is already there, with a line that explains it.

1. Open the file with `sudo nano /opt/capibox/config.yaml`, find the setting and change its value.
2. Run `sudo capibox local config validate`. It ends with `ok`, or names the line that is wrong.
3. Run `sudo capibox local restart`. Containers go on running meanwhile.

| I want to | Command |
|---|---|
| See every setting, with its explanation and default | `capibox local config example` |
| See the ones in effect, with the secret ones hidden | `sudo capibox local config show` |
| Check the file | `sudo capibox local config validate` |

A name that does not exist is only a warning. A wrong value is an error, and capibox then goes on running as it was:

```text
/opt/capibox/config.yaml: warning: line 2: pubic_host: unknown key; did you mean "public_host"?
/opt/capibox/config.yaml: error: line 4: drain_timeout: expected a duration such as 30m or 2h, got "ten"
```

## Where a setting can come from

When two places disagree, the one higher in this list wins:

1. A flag of the command: `capibox local run --port 8000`.
2. A variable of the environment: `CAPIBOX_PORT=8000`. On an installed server the variables go in `/opt/capibox/capibox.env`, one on each line. Keep there what is secret.
3. The file: `port: "8000"`.
4. The default.

The name of the variable is the setting in capital letters, with `CAPIBOX_` before it and `_` in place of each dot: `drain_timeout` is `CAPIBOX_DRAIN_TIMEOUT`, and `backup.dir` is `CAPIBOX_BACKUP_DIR`. The values of a list are separated by commas. An empty variable counts as absent, except for `backup.schedule` and `routes.tcp_ports`, where empty means none.

## Addresses and HTTPS

[Install](install.md#give-the-panel-an-address) uses these step by step.

| Setting | Default | What it changes |
|---|---|---|
| `address` | `127.0.0.1` | Who reaches the panel's own port: only this machine. `0.0.0.0` is every network the server is on |
| `port` | `7171` | The panel's own port |
| `public_host` | empty | The domain of the panel, read only the first time |
| `acme.enabled` | `false` | Certificates for all your domains, on ports 80 and 443 |
| `acme.email` | empty | Where Let's Encrypt can write to you |
| `tls.cert_file`, `tls.key_file` | empty | A certificate of your own. A renewed file is read within a minute |
| `trusted_proxies` | none | Web servers in front of capibox that are believed when they say who the visitor is |
| `secure_cookies` | not set | With `true`, signing in needs HTTPS at every address |
| `routes.tcp_ports` | `30000-30999` | Ports that containers may publish |
| `routes.access_log_days` | `14` | Days that the visits to your domains are kept |

> [!WARNING]
> With `address: 0.0.0.0` on a server open to the internet, anyone reaches the page where you sign in, and passwords travel without encryption. Use a domain with HTTPS instead.

The service cannot read files under `/home` or `/root`. Keep a certificate of your own in another folder, such as `/etc/ssl/capibox`, and let the user `capibox` read it.

## Containers

| Setting | Default | What it changes |
|---|---|---|
| `containers.default_memory_mb` | `auto` | Memory of a container without a limit of its own. `auto` is all that the machine has, less a reserve |
| `containers.image_gc_high` | `85` | How full the disk is, in percent, when unused images start to be removed |
| `containers.volume_upload_max_mb` | `512` | Largest file sent to a volume, in MB |
| `containers.build_context_max_mb` | `1024` | Largest folder sent to build an image, in MB |
| `drain_timeout` | `10m` | How long a restart waits for runs of jobs and builds of images |

## What containers may reach

Containers reach the internet. They do not reach the server itself, nor the private network around it, so a program that is broken into does not get to your other machines. To let them use a database of your network, name it:

```yaml
outbound:
  allow: [192.0.2.50]
```

| Setting | Default | What it opens |
|---|---|---|
| `outbound.allow` | none | The addresses, ranges or names you list |
| `outbound.allow_private` | `false` | With `true`, the whole private network, except the metadata service of a cloud |

## Backups, updates and files

What an administrator chooses in the panel for backups and updates wins over the file.

| Setting | Default | What it changes |
|---|---|---|
| `backup.schedule` | `0 3 * * *` | When [backups](backups.md) are made: every day at 3:00 |
| `backup.keep` | `7` | How many are kept |
| `backup.dir` | in the data folder | Where they are kept. Another disk is safer |
| `update.check` | `true` | Whether the server looks for [new versions](update.md) |
| `update.auto` | `notify` | `auto` installs them at the time in `update.auto_schedule` |
| `manifests.dir` | in the data folder | The [folder that the server applies](files.md#a-folder-that-the-server-applies). `off` turns it off |

## Database

capibox keeps its own data in a file, with SQLite, and you do not have to look after it. You can use a Postgres or MySQL server of yours instead. Choose before you create the first account, because nothing moves the data from one to the other.

| Setting | Default | What to write |
|---|---|---|
| `db.driver` | `sqlite` | `sqlite`, `postgres` or `mysql` |
| `db.dsn` | empty | `postgres://USER:PASSWORD@HOST:5432/NAME` or `USER:PASSWORD@tcp(HOST:3306)/NAME?parseTime=true` |

It has a password in it, so write it in `capibox.env`, as `CAPIBOX_DB_DSN`.

## The rest

| Setting | Default | What it changes |
|---|---|---|
| `legal.operator`, `legal.contact` | empty | Who runs this server and where people write about their data. Fill them in when other people have accounts: they are on the pages `/legal/terms` and `/legal/privacy` |
| `mcp.enabled` | `true` | Whether [AI agents](api.md#connect-an-ai-agent) may connect |
| `log.level` | `info` | `debug` writes more in the log |
