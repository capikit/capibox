# Containers

A container is a program kept running on your server: one of your own, or a ready one such as a database. This page goes from the first one to updates without a stop.

## Run one

A program comes packed as an image: a file with the program and all it needs, from a registry on the internet or [built here](images.md#build-an-image-on-the-server). This gets the image, starts it and waits until it works:

```bash
capibox container create site --image nginx:1.27-alpine --port 80
```

`--port` is where the program listens. From now on capibox starts it again when it ends, and when the server restarts. Nobody outside reaches it until a [domain](domains.md) leads to it:

```bash
capibox domain create shop.example.com --to site
```

In the panel, open **Containers** and choose **New container**. In **Start from**, pick an image or a ready program, fill in the tabs you need, then choose **Review changes** and **Create**:

![The window that makes a container: its tabs, the ready programs to start from, the image and the port](images/new-container.png)

## A site and its database

A template fills in what you leave out: the image, the port, the folders to keep, and a password kept in a secret. This file makes a whole site:

```yaml
# blog.yaml
kind: container
name: blog-db
template: mariadb
---
kind: container
name: blog
template: wordpress
with:
  database: blog-db
---
kind: domain
name: blog.example.com
to: blog
```

```bash
capibox apply -f blog.yaml
```

| Template | What it is |
|---|---|
| `postgres`, `mariadb`, `mysql` | Databases |
| `redis` | Values in memory and on disk, for caches and queues |
| `wordpress` | A site. It asks which MariaDB or MySQL container is its database |

What a template writes is then the container's own, and you change it like any other field. `capibox container login blog-db` shows the user and the password it made.

Containers of a workspace reach each other by name, at `NAME:PORT`: the site finds its database at `blog-db:3306`.

## The fields you use most

```yaml
kind: container
name: api
image: nginx:1.27-alpine
port: 80
copies: 2
health: /
env:
  LOG_LEVEL: info
  DB_PASSWORD: {secret: blog-db, key: password}
volumes: [/data]
memoryMb: 256
cpus: 0.5
```

| Field | What it says | When left out |
|---|---|---|
| `image` | The program | The template gives it |
| `port` | Where the program listens | Read from the image, when it says exactly one port |
| `copies` | How many run at once | 1 |
| `health` | How to tell that a copy works | Its port answers |
| `env` | Variables, typed or read from a [secret or a config](volumes-and-secrets.md) | None |
| `volumes` | Folders kept when the container is replaced | Nothing is kept |
| `memoryMb`, `cpus` | The most each copy may use (`0.5` is half a core) | Almost all the server has |
| `command` | What to run in place of the image's command | The image's |

`capibox explain container` lists all of them, and `capibox container edit NAME` accepts each one as a flag: `memoryMb` is `--memory-mb`.

## Say when a copy works

With `health: /health`, capibox asks for that path every 5 seconds. A copy receives visits once it answers well, and stops receiving them after three failures in a row. For more control, write the checks one by one:

```yaml
health:
  startup: {path: /health, failureThreshold: 30}
  readiness: {path: /health}
  liveness: {path: /alive}
```

`startup` holds the other two until it passes once. `readiness` decides who receives visits. `liveness` starts a copy again when it fails. In place of a path, `command: [pg_isready]` runs a command in the container.

## Update it

Change the file and apply it again, choose **Edit** on its page, or name what changes:

```bash
capibox container edit site --image nginx:1.28-alpine
capibox container edit site --copies 3
```

New copies start first, and the old ones leave when the new ones are ready, so visitors notice nothing. A program that cannot run twice at once, like a database, needs `strategy: recreate`, which stops the old copy first. The templates already have it.

When the new version keeps ending, or no copy of it is ready within 10 minutes, the last version that worked comes back by itself. In a script, `capibox container wait site` waits for the new version to work in all its copies. If it does not, the command ends with an error and says why. It may be asked late: the refusal is said until you change the container or apply a file to it again.

To go back by hand:

```bash
capibox container revisions site
capibox container rollback site --revision 1
```

The last 10 versions are kept. In the panel they are in **Versions**, each with **Go back to this one**.

## Look inside

| I want to | Command | In the panel |
|---|---|---|
| See whether it works, and why not | `capibox container why site` | **The path to it** |
| Follow what it writes | `capibox container logs site -f` | **Logs** |
| See what happened to it | `capibox container events site` | **Events** |
| Open a terminal in it | `capibox container shell site` | **Terminal** |
| Run one command in it | `capibox container exec site -- ls /etc/nginx` | |
| Send it a request from inside | `capibox container request site --path /` | **Test from inside** |
| Copy a file out | `capibox container cp site:/etc/nginx/nginx.conf .` | |
| Copy a file in | `capibox container cp nginx.conf site:/etc/nginx/nginx.conf` | |
| Reach its port from your computer | `capibox container port-forward blog-db 3306` | |
| See the memory and CPU it uses | `capibox top` | **Running now** |

A copy goes inside the destination when that is a folder, and otherwise takes the name you give. A file copied into a container is lost when the container is replaced. Keep data in a [volume](volumes-and-secrets.md).

## Restart, turn off, delete

```bash
capibox container restart site
capibox container stop site blog
capibox container start site blog
capibox container delete site
```

A container that is turned off uses no memory, and `start` brings it back as it was. Deleting one keeps its volumes and secrets. The panel has the same in **Actions**.

## Run something once

`capibox run` starts a container, shows what it writes, and removes it when it ends. The exit code of the program is the exit code of the command, so scripts can rely on it:

```bash
capibox run alpine:3 -- date
capibox run mariadb:11 --env MYSQL_PWD=secret:blog-db/password -- mariadb -h blog-db -u app -e "show databases"
```

`-i` sends it what you pipe in, and `--timeout-sec` changes the limit of one hour. For something that runs many times, make a [job](jobs.md).

## Less common needs

- `sleepAfterMin: 30`: after 30 minutes without a visit it stops and frees its memory. The next visit wakes it, and waits while it starts. Containers that talk to each other do not count as visits, so do not use it on a database.
- `publish: "30432:5432"`: a port of the server that leads to the container, for programs that are not a browser. See [Publish a port instead](domains.md#publish-a-port-instead).
- `helpers`: up to four small containers beside the main one, which share its `localhost`. With `once: true`, a helper runs before the program and has to end well, for example to prepare data.
- `readOnly: true`: the program cannot write its own files, only volumes and the folders in `tmpfs`.
- `capibox container pause site` freezes its processes, and `resume` lets them go on.

## When it does not work

`capibox container show site` follows the path of a visitor and stops where it breaks. It names the cause when the server can see one, such as a container it needs that is turned off, a full volume, an image that does not exist or a missing secret. Otherwise it shows the last lines the program wrote:

```text
site    NOT WORKING    0/1 ready

  Domain     no domain leads to it: only this workspace reaches it
  Copies     site: 0 of 1                                            FAILED

Reason:    the program ended (exit code 1): starting

The last lines it wrote:
  starting
  cannot open the orders file
```

During an update the path is that of the version that answers. A problem of the new one comes below it, under **The new version does not work yet. The one before goes on answering.**
