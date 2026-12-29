# Troubleshooting

Find here what you see, what it means and what to do. Begin with the first command: it lists everything that does not work, with the reason and the next command to run.

```bash
capibox status
capibox container show site
capibox container logs site --tail 50
capibox events --warnings
```

On the server itself, `sudo capibox local status` says whether capibox runs and answers, and `sudo capibox local logs -n 200` shows what it wrote.

## A container does not work

`capibox container show site` names the cause when the server can see one, with the command that solves it. So does the page of the container in the panel.

| What you see | What to do |
|---|---|
| `the program ended (exit code 1)` | Read the last lines it wrote, below the reason. Often a variable or a password is missing |
| `its program ended (exit code 0), and restart: on-failure does not start it again` | It did its work. `capibox container restart site` runs it again. For work that ends, make a [job](jobs.md) |
| `the program listens on port 80, not on 8081` | Run the command it shows, which corrects `port` |
| `nothing answers on port 80` | The program takes long to start, or answers only inside itself: it has to listen on `0.0.0.0`, not on `127.0.0.1` |
| `there is no image … in its registry` | Correct the name or the version of the image |
| `the registry refused access` | The image is private: [save a login](images.md) for its registry |
| `was never built on this server, or was removed from it` | [Build the image](images.md#build-an-image-on-the-server) again |
| It needs more memory than its limit | Raise `memoryMb` |
| A volume is full | Delete files from it, or raise its limit |
| A secret or config is missing | Create it with the name that the message says |
| It went back to an earlier version | The new version did not start. The one before is working, and the page says what was wrong |
| `Permission denied` when it writes to a volume | The program runs as a user that is not the owner of the folder: see [Volumes](volumes-and-secrets.md) |

A container that ends again and again is started after a wait that grows up to one minute. Once you correct it, `capibox container restart site` starts it at once.

## An address does not open

`capibox domain show shop.example.com` follows the way of a visitor and marks where it breaks. `capibox domain check shop.example.com` asks the container for a page from inside the server.

| What you see | What to do |
|---|---|
| `this server finds no DNS record for it` | Make the record where you bought the domain, or correct it. It takes from minutes to a day |
| `the certificate is being made` | Look again in a minute |
| `automatic HTTPS is not set up on this server` | [Turn it on](install.md#give-the-panel-an-address) |
| `FAILED` in the HTTPS line | The line says why. Check that the record leads to this server and that ports 80 and 443 are open. It tries again by itself |
| `every name under a domain needs one certificate for them all` | It is a domain such as `*.example.com`: see [Domains](domains.md) |
| 404 | No path of the domain fits, or it leads nowhere yet. Correct `to` |
| 502, or "The program behind this address is not answering" | The domain is right and the container is off or broken. Look at the container |
| `visitors go round in circles and never arrive` | The domain sends visitors to one that sends them back. Correct `redirect` in one of the two |
| `Forbidden` | A [firewall](firewall.md) refuses the address of the visitor |
| Nothing, until the browser gives up | The server is off, or the ports 80 and 443 are closed at the company where it is |

## I cannot do something

| What you see | What to do |
|---|---|
| `wrong e-mail or password` | Check the e-mail too. An administrator can give you a new password |
| `too many attempts` | Wait a minute. Your account is not blocked |
| `this account was disabled` | An administrator of the server can turn it on again |
| This invite is no longer valid | It was used, or its time ended. Ask for another |
| `not allowed: your role in this workspace only looks` | Ask the owner of the workspace for the role of editor |
| `needs the permission to manage secrets` | Only an admin or the owner makes secrets, or gives one to a container |
| `this workspace has a quota` | Write `memoryMb` and `cpus` in the container, or ask an administrator for a [larger limit](people.md#limits-for-a-workspace) |
| My things are not there | You are in another workspace, or looking at one project. Check both names at the top of the panel, or run `capibox status` |

## The server

| What you see | What to do |
|---|---|
| Containers are unavailable on this server | Its Linux does not let a normal user run containers, or capibox runs as root. For a trial on your computer, run `sudo ~/.capibox/bin/capibox local allow-containers` and start it again. In the other cases, what it wrote says what is missing |
| `memory and CPU limits do not hold here` | capibox was started by hand. [Installed on a server](install.md#on-a-server), it holds them |
| It is slow | `capibox top` shows how much memory and processor each container uses |
| The disk is full | `capibox image prune --all` removes the images that nothing uses. Keep fewer [backups](backups.md), or keep them on another disk |
| capibox does not start | `sudo capibox local config validate` names a setting that is wrong. If it is another thing, `sudo capibox local logs -n 200` says what |
| It stopped working after an update | [Go back to the version before](update.md#go-back-to-the-version-before) |

## Ask for help

Open an issue at `https://github.com/capikit/capibox/issues`. Say what you did, what you expected and what happened, with the exact message and what `capibox version` prints. Leave out passwords, keys and private addresses.
