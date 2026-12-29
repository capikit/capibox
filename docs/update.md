# Update

New versions bring corrections and new things. An update takes a few seconds, containers go on running meanwhile, and a version that does not start is taken back by itself.

## In the panel

The server looks for new versions twice a day. When there is one, administrators see a notice at the top of the panel, with **Review**.

1. Open **Settings**, **Server**, **Updates**. It shows the version you have and the latest one.
2. Read **Release notes**, which say what changed.
3. Press the button that names the new version. The panel loads again by itself and shows it.

capibox makes a [backup](backups.md) before anything else, and installs nothing if the backup fails. Every version is signed by the people who make capibox, and the server refuses one without that signature.

## In a terminal

```bash
capibox admin update
```

It says which server and which versions, asks before it goes on, and waits until the new version answers:

```text
Server: v0.1.9 → v0.2.0. Back up, install and restart? [y/N] y
Backing up and asking for v0.2.0...
backup: capibox-20261228-140312.tar.gz
Installing and restarting; waiting for v0.2.0 to answer...
The server runs v0.2.0.
```

| I want to | Command |
|---|---|
| See the versions there are | `capibox admin update list` |
| Install a certain one | `capibox admin update v0.2.0` |
| Update without the question, in a script | `capibox admin update --yes` |
| Update on the server itself | `sudo capibox local update` |
| Update the command of my own computer | `capibox local update` |

The server and the command of your computer are updated apart. When yours is older than the server, it says so in a line that starts with `Warning`.

## What happens meanwhile

| What | During the update |
|---|---|
| Containers | They go on running |
| Visitors of your domains | They wait during the few seconds of the restart |
| Runs of jobs and builds of images under way | The server waits for them to end, for up to 10 minutes |
| Jobs whose time comes meanwhile | They start when the server is back |

**Restart now**, in the panel, or `capibox admin update --now` cuts the runs and the builds instead of waiting for them.

## Let it update by itself

In **Settings**, **Server**, **Updates**, find **When a new version comes out** and choose **Install automatically**, with a time when nobody works. Or in a terminal:

```bash
capibox admin update --auto 04:00 --days mon-fri
capibox admin update --auto show
capibox admin update --auto off
```

It makes the same backup, and the version before comes back in the same way when the new one does not start. A version that failed is not tried again by itself.

## Go back to the version before

This is done in the terminal of the server:

```bash
sudo capibox local stop
sudo capibox local recover --install v0.1.9
sudo capibox local start
```

Your data stays where it is. If something is missing or wrong, [put back the backup](backups.md#put-a-backup-back) that was made before the update. That takes away what was created or changed after it.

## When it does not work

| What you see | What to do |
|---|---|
| Could not check for updates | See whether the server reaches the internet. It looks for versions on GitHub |
| The update did not start, so capibox went back | Nothing is lost. `sudo capibox local logs -n 200` says why it did not start. Wait for the next version |
| The server cannot update itself | It was not installed as a service. Update it with `capibox local update` and start it again |
| The server does not answer at all | On it, run `sudo capibox local recover --install latest`, and then `sudo capibox local restart` |
