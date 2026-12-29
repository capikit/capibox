# Safety

capibox runs programs, keeps passwords and answers the internet. This page says what it protects by itself, and what is up to you.

## What capibox does by itself

| What | How it is protected |
|---|---|
| Containers | They run without administrator powers on the server. Each one sees only its own files, its own programs and its volumes |
| Workspaces | The containers of one never reach those of another, not even by address |
| Your network | Containers do not reach the server itself nor the machines around it, until you [allow it](settings.md#what-containers-may-reach) |
| Secrets | They are encrypted with the [master key](install.md#keep-a-copy-of-the-master-key). No screen, command or file shows them again |
| Passwords of accounts | Only a code made from each one is kept, and it cannot be turned back into the password |
| Signing in | 10 tries a minute for each account, and 20 for each address |
| New accounts | Nobody makes one alone. An invite works once and has an end date |
| The panel | It answers only inside the server, until you give it an address |
| New versions | Each one is signed, and the server refuses what lacks the signature |

Containers of all workspaces run as one user of the server. This is enough between people who trust each other. Do not give a workspace to strangers: they need a server of their own.

## What is up to you

| Do this | Where |
|---|---|
| Keep the master key away from the server | [Install](install.md#keep-a-copy-of-the-master-key) |
| Use HTTPS before other people sign in | [Install](install.md#give-the-panel-an-address) |
| Open only the ports you need | [Install](install.md#ports-to-open) |
| Enter the server with an SSH key, never with a password | [Below](#protect-the-way-into-the-server) |
| Install new versions soon, or let the server do it | [Update](update.md#let-it-update-by-itself) |
| Keep a copy of the backups on another machine | [Backups](backups.md) |
| Give each person the smallest role that works | [People](people.md#what-each-role-may-do) |
| Do not publish the port of a database. The other containers reach it by name | [Containers](containers.md) |
| Limit who opens a panel or a tool of yours | [Firewalls](firewall.md) |

There is no second step when signing in, such as a code on the phone. So ask everyone for a long password that they use nowhere else, and keep few administrators: they can set a new password for any account, and the backups they make hold everything.

An image is a program that somebody else made. Use the ones published by whoever makes the program, and write their version.

## Protect the way into the server

Whoever enters the server over SSH and may use `sudo` can do everything in capibox, without an account. So let people in with a key, a file that only their computer has. The steps are for a server with Ubuntu or Debian.

1. On your computer, run `ssh-keygen -t ed25519`, unless you already have a key.
2. Run `ssh-copy-id root@192.0.2.10`, with your user and the address of your server.
3. Open another terminal and connect. The server no longer asks for its password.
4. In that terminal, turn passwords off:

```bash
echo "PasswordAuthentication no" | sudo tee /etc/ssh/sshd_config.d/00-only-keys.conf
sudo systemctl restart ssh
```

5. Before you close anything, open one more terminal and see that you still get in.

## If something leaks

First see [who did what](people.md#see-who-did-what), and when.

| What leaked | What to do |
|---|---|
| The password of a person | `capibox admin user signout ana@example.com`, and give the person a new password |
| An API key | Delete it in **Settings**, **My account**, **API keys**. It stops working at once |
| The password in a secret | Change it in the program first, and then in the secret |
| A backup | Treat the files of its volumes as seen by others. The secrets stay closed while the master key is safe |
| The master key | Change it, as below, and then every secret it protected |

When somebody leaves, use **Disable account** the same day, and change the secrets that person knew.

### Change the master key

On the server, run `sudo -i` and then these lines, one by one. They stop capibox, make a new key, put it in place of the old one and start again. Containers go on running meanwhile:

```bash
umask 077
capibox local stop
systemd-creds decrypt --name=master_key /etc/credstore.encrypted/capibox.master_key old.key
capibox local keygen > new.key
CAPIBOX_MASTER_KEY_FILE=old.key CAPIBOX_NEW_MASTER_KEY_FILE=new.key capibox local rotate-master-key
systemd-creds encrypt --name=master_key new.key /etc/credstore.encrypted/capibox.master_key
capibox local start
```

If the line with `rotate-master-key` fails, stop there and run only the last one: the old key goes on working. In the end, copy what is in `new.key` to your password manager and delete both files. Keep the old key too, because the backups made before need it.
