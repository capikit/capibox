# Volumes, secrets and configs

An update replaces a container with a new one, and what it wrote inside is lost. What has to stay goes to a volume, a folder that the server keeps. Passwords go to a secret, and settings that anyone may read to a config.

## A container that uses the three

Make the secret with a command, so that the password never sits in a file you keep with your code. Here it is read from `password.txt`, and `--generate` makes a second value that nobody has to choose:

```bash
capibox secret create web-keys --data mail-password="$(cat password.txt)" --generate session
```

The rest fits in a file:

```yaml
# web.yaml
kind: volume
name: uploads
sizeMb: 2048
---
kind: config
name: web
data:
  language: en
  robots.txt: |
    User-agent: *
    Disallow: /admin
---
kind: container
name: web
image: nginx:1.27-alpine
port: 80
volumes:
  - uploads:/usr/share/nginx/html/uploads
env:
  SITE_LANGUAGE: {config: web, key: language}
  MAIL_PASSWORD: {secret: web-keys, key: mail-password}
files:
  - {path: /usr/share/nginx/html/robots.txt, config: web, key: robots.txt}
  - {path: /run/secrets/session, secret: web-keys, key: session}
```

After `capibox apply -f web.yaml`, the program has its folder, two variables and two files. In a command, a variable from a secret is `--env MAIL_PASSWORD=secret:web-keys/mail-password`, and one from a config `--env SITE_LANGUAGE=config:web/language`.

In the panel there is a page for **Volumes**, one for **Secrets** and one for **Configs**.

## Volumes

In the `volumes` of a container or a job, each line says which volume appears where:

| Line | What it does |
|---|---|
| `uploads:/app/uploads` | Puts the volume `uploads` there. It has to exist |
| `uploads:/app/uploads:ro` | The same, and the program can only read it |
| `/app/uploads` | Makes a volume for this container alone. Not for jobs |

All the copies of a container see the same files, and two containers may use the same volume. A database needs one that nothing else writes to.

`sizeMb` is the most a volume may hold; for one made with its container, write `diskMb` in the container. When a volume goes over, what writes to it stops, and starts again when it fits. Without a size, the limit is the server's disk.

### Copy files in and out

```bash
capibox volume cp ./menu.pdf uploads:
capibox volume cp ./photos uploads:
capibox volume cp uploads:photos ./photos-copy
capibox volume file list uploads photos
```

The first two put a file and a folder in the volume, and make the volume when there is none with that name. The third brings the folder to your computer, and the last lists what is in it. A folder goes inside the destination when that already exists. Each file may have up to 512 MB. In the panel, open the volume and choose **Actions**, **Files**.

### When the program does not run as root

A new volume belongs to `root`, so a program that runs as another user cannot write in it. A helper, a small container that runs before the program, gives it the folder:

```yaml
user: "1000"
volumes: ["uploads:/app/uploads"]
helpers:
  - name: owner
    image: alpine:3
    command: [chown, "1000", /files]
    volumes: ["uploads:/files"]
    once: true
```

### Delete one

Deleting a container keeps its volumes, so you can make it again and find the files. `capibox volume delete uploads` erases them for good, and nothing brings them back except a [backup](backups.md). It is refused while a container or a job uses the volume.

## Secrets

A secret holds names, called keys, each with a value. The values are encrypted, and after you save them neither the panel nor the command shows them again. The programs that use them receive them, so somebody who may open a terminal in the container can read them there.

| I want to | Command |
|---|---|
| Change a value | `capibox secret edit web-keys --data mail-password="$(cat password.txt)"` |
| Give a generated key a new value | `capibox secret edit web-keys --set data.session=null` |
| See its keys, and who uses it | `capibox secret show web-keys` |
| Delete it, when nothing uses it | `capibox secret delete web-keys` |

When a value changes, the containers that read it are replaced, as in an update, and a job reads it in its next run.

Only the owner and the admins of the workspace make and change secrets, or give one to a container that did not read it before. See [what each role may do](people.md#what-each-role-may-do).

A database takes its password from the secret only when it is made. To change it later, change it in the database first and then in the secret. Otherwise the programs that use the database can no longer enter.

## Configs

A config works like a secret, and everybody in the workspace can read its values. It suits a settings file, or values that several containers share:

```bash
capibox config create nginx --data site.conf="$(cat site.conf)"
```

A small file that only one container needs can be written in the container itself, with `{path: /app/shop.ini, content: "currency = BRL"}` in `files`. A secret or a config holds up to 100 keys and 1 MB.

## What the backup takes

The [backup](backups.md) of the server has the files of volumes, the configs, and the secrets, still encrypted. It does not have what a program writes outside a volume. For a database, also [make a copy every night](jobs.md#copy-a-database-every-night).

## When it is refused

| What you see | What to do |
|---|---|
| `there is no volume "uploads"` | Create it, or put it in the same file |
| `there is no secret named "web-keys" in this workspace` | Check the name and the workspace you are in, with `capibox status` |
| `secret "web-keys" has no key "pasword"` | `capibox secret show web-keys` lists its keys |
| `needs the permission to manage secrets` | Ask the owner or an admin of the workspace to save that change |
| `is used by container/web` | Take it out of that container first, then delete it |
| `belongs to the user of a program`, when you copy a file in | Copy through the container that it names: `capibox container cp ./menu.pdf web:/app/uploads` |
| **A volume is full** | Delete files, or `capibox volume edit uploads --size-mb 4096` |
