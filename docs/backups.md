# Backups

A backup is one file with what the server keeps. It is made every day by itself, and this page shows how to have a copy away from the server and how to put one back.

## Make one and save it on your computer

```bash
capibox admin backup create
capibox admin backup
capibox admin backup download capibox-20261228-030000.tar.gz -o ~/
```

The first makes a backup now, the second lists them, and the third downloads one. The name has the date and the time it was made. Everything goes on running meanwhile. In the panel, the same is in **Settings**, **Server**, **Backups**, and only administrators of the server see it.

| In the backup | Not in the backup |
|---|---|
| Containers, domains, jobs and all the other definitions | The [master key](install.md#keep-a-copy-of-the-master-key) |
| Accounts, workspaces and the activity log | `config.yaml` and `capibox.env` |
| The files of volumes | What a program writes outside a volume |
| Passwords and keys, still encrypted | Images from a registry: they are downloaded again |
| Certificates, and the images built here that something uses | The database, when capibox keeps its data in Postgres or MySQL |

A backup is only useful together with the master key. Without the key, nobody can read the passwords inside it again.

> [!WARNING]
> Only the passwords are encrypted. Whoever has the file can read the files of your volumes, so keep the copies in a place that only you can open.

## When they are made

A new server makes one every day at 3:00 by its own clock, and keeps the newest 7 in `/opt/capibox/data/backups`. It also makes one before each update. This changes it, and the panel has the same fields:

```bash
capibox admin backup settings --schedule "30 2 * * *" --keep 14 --keep-days 30
```

A `0` in `--keep` or `--keep-days` removes that limit. The newest backup is never deleted. The limits also count the ones you make by hand, so download those you want to keep for good.

To keep them on another disk, write its folder in `backup.dir`, in the [settings](settings.md). The user `capibox` has to be able to write there.

## Keep a copy somewhere else

A backup that is only on the server is lost with the server. Another machine that is always on can fetch the newest one every day:

1. Make a [key](people.md#api-keys) with the access **Terminal and REST API**, and turn on **Read-only: can look, cannot change or run**. It has to be of an administrator.
2. On the other machine, install `jq` and the `capibox` command, run `capibox login https://capibox.example.com --name harbor --with-token` and paste the key.
3. Save this as `copy-backup.sh`, and make the folder with `mkdir -p ~/capibox-copies`:

```bash
#!/bin/sh
set -e
PATH="$HOME/.local/bin:$PATH"
name=$(capibox admin backup --context harbor -o json | jq -r '.backups[0].name')
capibox admin backup download "$name" --context harbor -o "$HOME/capibox-copies/"
```

4. Run `crontab -e` and add the line `0 5 * * * sh $HOME/copy-backup.sh`. It then runs every day at 5:00.

The script does not delete old copies, so look at the folder from time to time.

## Databases

The files of a volume are copied while the program works, all as they were at one instant. A database opens such a copy as it would after a power cut, and most of them recover well. For one that matters, also [make a copy every night](jobs.md#copy-a-database-every-night) with the tool of the database.

## Put a backup back

A restore replaces what the server has now with what it had then. What it replaces is moved aside, not deleted.

1. On the server, stop capibox with `sudo capibox local stop`.
2. Run `sudo -u capibox capibox local restore /opt/capibox/data/backups/FILE`, with the name of the file.
3. Read what it is about to replace, and type `yes`.
4. Start it again with `sudo capibox local start`, and open the panel.

```text
Backup made 2026-12-28 03:00 by capibox v0.2.0 (schedule).
It replaces, in /opt/capibox/data:
  - the database
  - certificates, templates and the lists of addresses
  - volumes: ws-7a378ac2c2b0b200a19d_uploads (the containers that use them stop, and start again with capibox)
What it replaces is moved aside, not deleted. Restore? Type yes: yes
Restored. What was there before is in /opt/capibox/data/before-restore-20261228-101500.
Start capibox with the same master key as when the backup was made.
```

Delete that last folder by hand when you no longer need it. Volumes that are not in the backup stay as they are.

### On another server

1. On the new server, write your copy of the master key in a file with `sudo nano /root/key`.
2. Run `sudo mkdir -p -m 700 /etc/credstore.encrypted`.
3. Run `sudo systemd-creds encrypt --name=master_key /root/key /etc/credstore.encrypted/capibox.master_key`, and then `sudo rm /root/key`.
4. [Install capibox](install.md#on-a-server). It uses the key it finds.
5. From your computer, send the backup with `scp FILE root@192.0.2.20:/root/`.
6. On the new server, run `sudo install -o capibox -m 600 /root/FILE /opt/capibox/data/`, and restore that file as above.
7. Repeat your changes to `config.yaml`, which is not in the backup, and point your domains to the new server.

## See whether a backup works

Try one before you need it, on a computer with Linux and the `capibox` command. You need the file and your copy of the master key:

```bash
export CAPIBOX_DATA_DIR=~/restore-test CAPIBOX_PORT=7172
capibox local restore capibox-20261228-030000.tar.gz
capibox local run --paused --master-key-file ~/capibox.key
```

Open `http://127.0.0.1:7172`, sign in and look at your domains, jobs and volumes. With `--paused` nothing starts by itself, so the copy does not do the work of the real server a second time. Containers are listed and stay off, and the files of the volumes are in `~/restore-test/containers/volumes`. `Ctrl+C` stops it.

## When it does not work

| What you see | What to do |
|---|---|
| `is running on 127.0.0.1:7171: stop it first` | Run `sudo capibox local stop` |
| `the backup is damaged, nothing was changed` | The file is incomplete. Download it again, or use another |
| `CAPIBOX_MASTER_KEY does not match` | The server has another key. Put back the one it had when the backup was made |
| `not allowed: this API key is read-only` | That key can only list and download |
