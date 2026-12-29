# People

Each person has an account of their own, and sees only the workspaces they belong to. This page gives somebody an account, brings them into a workspace, and says what each one may do.

## Workspaces and projects

A workspace keeps the containers of one client, company or team apart from everything else. Inside it, a project puts together what belongs together.

| | Workspace | Project |
|---|---|---|
| What it does | Separates | Groups |
| Who sees it | Only its members | Every member of the workspace |
| Its containers reach those of another | Never | Yes, by name |

- You look after three clients: make one workspace for each. Their containers, passwords and people stay apart, and you can invite a client to theirs only.
- One company has a shop and a blog, and everybody may see both: one workspace is enough, with a project for each.

A new account starts with a workspace of its own. The name of the workspace, at the top of the panel, is a menu: change workspace there, or choose **New workspace**. In a command:

```bash
capibox workspace create "Harbor Coffee"
capibox use "Harbor Coffee"
```

## Invite somebody

First the person gets an account on the server. Then you add that account to your workspace.

1. An administrator of the server opens **Settings**, **Server**, **Invites**, writes who the invite is for and chooses **Create invite link**.
2. Send the link to that person yourself, because capibox sends no e-mail. It is shown only once, and it works once, for 1, 7 or 30 days.
3. The person opens the link, and chooses a name, an e-mail and a password.
4. The owner or an admin of the workspace opens **Settings**, **Workspace**, **Members**, writes that e-mail, chooses a role and presses **Add member**.

> [!WARNING]
> Whoever opens the link first can create the account. Send it to one person only.

The same with commands. The first runs on the server, and prints the end of the link: put the address of your panel before it. The second runs from anywhere:

```bash
sudo capibox local user invite --for "Bruno Reis" --days 7
capibox workspace member add bruno@example.com --role editor
```

## What each role may do

| What | Viewer | Editor | Admin | Owner |
|---|---|---|---|---|
| See containers, their logs, the visits and the files of volumes | Yes | Yes | Yes | Yes |
| Create, change and delete containers, domains, jobs and volumes | No | Yes | Yes | Yes |
| Open a terminal in a container | No | Yes | Yes | Yes |
| Make and change secrets and logins of registries | No | No | Yes | Yes |
| Give a secret to a container that did not read it before | No | No | Yes | Yes |
| Add people, change their roles, see who did what | No | No | Yes | Yes |
| Rename the workspace, delete it, or pass it on | No | No | No | Yes |

Give the smallest role that lets the person work. An editor can delete every container and volume of the workspace.

Administrators of the server are apart from this: they look after accounts, updates, backups and limits. They do not see the workspaces of other people, but the backups they make hold everything.

## Change a role, leave, pass on

```bash
capibox workspace member edit bruno@example.com --role viewer
capibox workspace member delete bruno@example.com
capibox workspace leave "Harbor Coffee"
capibox workspace member edit ana@example.com --role owner
```

Somebody who is removed stops seeing the workspace at once, and what they made there goes on running. The owner cannot leave before passing the workspace on to one of its admins, which is what the last command does. Only the new owner can undo it.

## Projects

```bash
capibox workspace project create Shop --description "The shop and its database"
capibox container edit site --project Shop
capibox status --project Shop
```

In a file, write `project: Shop` after the name. In the panel, choose a project at the top: every page then shows only what is in it, and what you create goes into it.

To take something out of its project, write `--project none`, or `project: none` in the file. A project is deleted only when nothing is left in it, and each one has a name of its own in the workspace.

## Limits for a workspace

An administrator of the server can say how much memory, how many cores and how many copies the containers and the running jobs of a workspace may use in all:

```bash
capibox workspace quota --memory 4096 --cpus 4 --copies 10
```

From then on each container and job there needs `memoryMb` and `cpus`, and a change that would go over is refused. What is already running is not stopped. `capibox workspace quota` shows how much is in use, and `--clear` removes the limits. In the panel, it is **Workspace quota**, in **Settings**, **Workspace**.

## Your account

In **Settings**, **My account** you change your name, the language, the colors and the password. A new password signs you out everywhere else, and a session ends by itself after 30 days.

Your e-mail is changed by an administrator of the server, who also gives you a new password when you forget yours. When nobody can sign in, do it on the server:

```bash
sudo capibox local user password --email ana@example.com
```

## API keys

A key lets a program act as you, without your password: a script, a delivery, an AI agent.

1. Open **Settings**, **My account**, **API keys**, and write a name that says what will use the key.
2. Choose what it opens: **Terminal and REST API**, **AI agents (MCP)**, or both.
3. Turn on **Read-only: can look, cannot change or run** when the program only has to read.
4. Choose **New key** and copy it. It is shown only once.

> [!WARNING]
> A key can do almost everything you can, in every workspace you belong to. Give each program a key of its own, and never put one in a file that others read.

The list says when each key was last used, and deleting one stops it at once. A new password does not stop your keys. Each `capibox login` also makes one, named after the computer.

## The accounts of the server

Administrators see every account in **Settings**, **Server**, **Users**. The menu of each one has these options:

| Option | What it does |
|---|---|
| **Edit name and e-mail** | Corrects the name, or the address used to sign in |
| **Set a new password** | For somebody who forgot theirs. Tell them the new one yourself |
| **Sign out everywhere** | Ends every session and revokes the person's keys |
| **Make administrator** | Lets the person look after accounts, updates, backups and the server |
| **Disable account** | The person cannot sign in, and their keys stop. Their containers go on running |

An account is never deleted, only disabled, so that what it did keeps its name. `capibox admin user` does the same from a terminal, except for passwords and administrators, which need a person in the panel or on the server.

## See who did what

**Activity** lists who created, changed or ran each thing, newest first. The one in **Settings**, **Workspace** is for the admins of the workspace, and the one in **Server** has sign-ins, accounts, backups and updates.

```bash
capibox workspace audit --limit 20
capibox workspace audit -o csv > activity.csv
```

## Rename or delete a workspace

```bash
capibox workspace edit "Harbor Coffee" --name "Harbor"
capibox workspace delete "Old client"
```

Only the owner can do this. A workspace is deleted when nothing is left in it, and the command says what to delete first. A folder with its name in the [folder that the server applies](files.md#a-folder-that-the-server-applies) has to be renamed with it.
