# Files

Everything you make with a command or in the panel can also be a file: a container, its domain, a job, a volume. Keep the files in Git, see what a change would do before it happens, and use the same files on more than one server.

The file, the command and the panel act on the same things, so you can use all three.

## Write, compare, apply

```yaml
# shop.yaml
kind: secret
name: shop-keys
generate: [session]
---
kind: container
name: shop
image: nginx:1.27-alpine
port: 80
copies: 2
env:
  LANGUAGE: en
  SESSION_KEY: {secret: shop-keys, key: session}
---
kind: domain
name: shop.example.com
to: shop
```

```bash
capibox diff -f shop.yaml
capibox apply -f shop.yaml
```

`diff` checks the file and says what would change, without changing anything. `apply` does it. After the first time, only what is different changes:

```text
secret/shop-keys unchanged
container/shop would be updated
  ~ copies: 2 -> 3
  + memoryMb: 256
domain/shop.example.com unchanged
```

A `+` is something new, a `-` is something that leaves, and a `~` is something that changes.

`-f` also takes a folder, and you may repeat it: `capibox apply -f site/ -f shop.yaml`. All the files are checked together before anything changes, so one mistake stops them all, and their order does not matter.

## How a file is written

| Line | What it is |
|---|---|
| `kind` | What it describes: `container`, `domain`, `job`, `volume`, `secret` and the others |
| `name` | Its name in the workspace. For a domain, the address |
| `project` | The [project](people.md#projects) it is in, if any. The project has to exist |
| `labels` | Words of your own, such as `{team: sales}` |
| The rest | The fields of that kind |

Several things go in one file, separated by a line with `---`. To see the fields of a kind, without looking for a page:

```bash
capibox explain
capibox explain container
```

## What applying does to what exists

- A thing is found by its kind and name. When there is none, it is created.
- A field in the file replaces the one on the server, also when somebody changed it in the panel meanwhile. `capibox diff` shows it before it happens.
- A field you leave out keeps its value. To clear one, write `null`: `memoryMb: null`.
- A list, such as `volumes`, is replaced whole.
- Nothing is deleted for not being in a file. To remove something, use `capibox container delete shop` or the panel.

## Write files from what exists

```bash
capibox export -o everything.yaml
capibox export container -o containers.yaml
capibox export container shop -o shop.yaml
```

The first writes the whole workspace. The file has the names of secrets and never their values: on another server, save those first with `capibox secret create`. This copies the containers from one server you are [signed in to](command.md#sign-in-to-a-server) to another:

```bash
capibox export container --context test | capibox apply --context harbor -f -
```

What you typed in an ordinary field, such as a password in `env`, goes out as it is. Keep passwords in [secrets](volumes-and-secrets.md#secrets), and read a file before you put it in Git.

## Deliver from Git

Keep the files next to the code, and let the service where the code is kept apply them after each change. It needs only the `capibox` command and a key.

1. In the panel, open **Settings**, **My account**, **API keys**. Make a key with the access **Terminal and REST API**.
2. Save it among the secrets of the repository, with the name `CAPIBOX_TOKEN`.
3. Put this file in the repository. It is for GitHub; other services take the same commands:

```yaml
# .github/workflows/deliver.yml
name: Deliver
on:
  push:
    branches: [main]
concurrency: deliver
jobs:
  deliver:
    runs-on: ubuntu-latest
    env:
      CAPIBOX_SERVER: https://capibox.example.com
      CAPIBOX_TOKEN: ${{ secrets.CAPIBOX_TOKEN }}
      CAPIBOX_WORKSPACE: Harbor Coffee
    steps:
      - uses: actions/checkout@v4
      - name: Install capibox
        run: |
          curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - name: Build the image on the server
        run: capibox image build -t "shop:$GITHUB_SHA" .
      - name: Apply the files
        run: sed "s/VERSION/$GITHUB_SHA/" deploy/shop.yaml | capibox apply -f -
      - name: Wait until it works
        run: capibox container wait shop
```

In `deploy/shop.yaml`, the container has `image: local/shop:VERSION`. Each delivery puts the id of the commit there, so every version has an image of its own. The code needs a [Dockerfile](images.md#build-an-image-on-the-server).

If the new version does not work, the one before stays, and the last step ends with an error and says why.

The key can do what the person who made it can. For a delivery, [invite](people.md#invite-somebody) an account of its own with the role editor, and make the key there: whoever may push to the repository can use it.

An editor cannot change secrets, nor give them to programs that did not read them. When the files need that, make the key with an admin and apply them [through the API](api.md#apply-files-that-others-write), which takes the names of the only secrets they may touch.

## A folder that the server applies

The server watches a folder of its own, and applies each file a few seconds after it changes. On an installed server it is `/opt/capibox/data/manifests`:

```bash
sudo cp shop.yaml /opt/capibox/data/manifests/
sudo capibox admin manifest
```

The second command lists the files and what each one did. In the panel, this is in **Settings**, **Server**, **Manifests folder**.

- A file directly in the folder goes to the oldest workspace. For another one, put it in a folder with the name of that workspace.
- A file with a mistake is tried again every minute, and when it changes.
- Deleting a file deletes nothing on the server.

`manifests.dir`, in the [settings](settings.md), chooses another folder, and `off` turns this off.

## When a file is refused

| What you see | What to do |
|---|---|
| `imagem: unknown field; container takes template, with, image` … | The name of a field is misspelt. The message lists the right ones |
| `there is no secret named "shop-keys" in this workspace` | Create it first, or put it in the same file |
| `it is described twice, here and in shop.yaml: keep one of them` | Two files describe the same thing |
| `no workspace named "Sales"` | In the folder of the server, the name of a folder has to be the name of a workspace |
| `yaml: line 3:` … | That line is not valid YAML. Often a space is missing after `:`, or a text with `:` or `#` needs quotes |
