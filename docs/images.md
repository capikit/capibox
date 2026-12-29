# Images

An image is a program packed with all it needs. capibox downloads one from a registry, a service that keeps images, or builds one on the server from your code.

## From a registry

`nginx:1.27-alpine` is an image and its version. The server downloads it the first time a container or a job needs it, and keeps it. A name without an address, like this one, comes from the public registry where most ready programs are; others say where they come from, such as `ghcr.io/harbor-coffee/shop:1.4`.

It does not download again a name that it already has, unless you ask. So write the version in the name, and to get a newer one change it:

```bash
capibox container edit site --image nginx:1.29-alpine
```

In a file, this downloads an image before anything needs it:

```yaml
kind: image
name: nginx:1.29-alpine
```

When the registry has something new under the same name, such as `latest`, download the image again and restart the container:

```bash
capibox image create nginx:latest
capibox container restart site
```

The first command says if there was a newer one. The images are shared by the whole server, so other containers with this name take it too, each one the next time it is restarted.

### Private images

Save the login of the registry once. It asks for the password, which in most registries is an access token:

```bash
capibox registry create ghcr --server ghcr.io --username ana
```

From then on, everything in the workspace that comes from `ghcr.io` uses it. With two logins for the same registry, a container says which one with `registry: ghcr`. In a file, a login is written without its password, which stays on the server:

```yaml
kind: registry
name: ghcr
server: ghcr.io
username: ana
```

## Build an image on the server

Your computer needs only the code and the `capibox` command.

### From the folder of your code

A Dockerfile is a text file that says how to pack a program: what to start from, what to copy and what to run. This one, in the folder `shop`, puts a page in a web server:

```text
FROM nginx:1.27-alpine
COPY index.html /usr/share/nginx/html/
```

```bash
capibox image build -t shop ./shop
capibox container create shop --image local/shop --port 80
```

The folder goes to the server, and you see each step. The last line says `built local/shop:latest`. When the code changes, build again and run `capibox container restart shop`.

Images built on the server have names that start with `local/`. The folder may have up to 1,024 MB; what `.dockerignore` lists stays out. `-f` takes a Dockerfile in another place, `--build-arg VERSION=1.5` gives a value to its `ARG`, and `--no-cache` runs every step again.

### From a definition kept on the server

A build is a definition that the whole workspace can see, change and run again. It suits a small tool that has no folder of code, such as this one, which writes a PDF:

```yaml
# report.yaml
kind: build
name: report
recipe: |
  from: python:3.13-slim
  pip: [reportlab]
  files:
    /app/report.py: |
      from reportlab.pdfgen import canvas
      page = canvas.Canvas("/out/report.pdf")
      page.drawString(72, 750, "Harbor Coffee")
      page.save()
  cmd: [python, /app/report.py]
```

```bash
capibox apply -f report.yaml
capibox build wait report
```

It is built when you apply it, and again each time you change it. The second command waits for the end, and `capibox build logs report` shows each step. A [job](jobs.md) with `image: local/report` and a volume at `/out` can now write the report every morning. In the panel, open **Builds** and choose **New build**.

A recipe says what the image needs, and capibox works out how to install it. Only `from` is required, and `capibox explain build` lists every key:

| Key | What it does |
|---|---|
| `packages` | Installs packages of the system |
| `pip`, `npm` | Installs packages of Python and of JavaScript |
| `copy` | Brings files of the folder: `[{from: src, to: /app}]` |
| `files` | Writes files whose text is in the recipe |
| `run` | Runs commands, after all of the above |
| `workdir`, `env`, `user`, `expose` | The folder, the variables, the user and the ports of the program |
| `entrypoint`, `cmd` | What the image runs |

A build may have a `dockerfile` in place of the `recipe`. With a folder of code, a recipe works too: `capibox image build -t shop --recipe recipe.yaml ./shop`.

### From a volume

With `context`, a build reads its files from a [volume](volumes-and-secrets.md):

```yaml
kind: build
name: shop
context: {volume: code, path: shop, dockerfile: Dockerfile}
```

It uses the Dockerfile in the folder `shop` of the volume. It is not built when you save it, because the files may still be on their way. This builds it, waits for the end and restarts the container only if the build went well:

```bash
capibox build run shop --wait && capibox container restart shop
```

To build at each change of the code, see [Deliver from Git](files.md#deliver-from-git).

## Keep earlier versions

`local/shop` is always the newest build. A container keeps the image it started with until you restart or change it. To be able to go back to any build, give each one a version, and use the name with the version:

```bash
capibox image build -t shop:1.5 ./shop
capibox container edit shop --image local/shop:1.5
```

The build is then `local/shop:1.5` and `local/shop:latest`. To give a version to an image that is built already, run `capibox image tag local/shop:latest --as local/shop:1.5`.

## See and remove images

```bash
capibox image list
capibox image delete local/shop:1.4
capibox image prune --all
```

The last one removes every image that no container, job or build uses. Only an administrator of the server may delete images, because the workspaces share them.

You rarely need it. When the disk is 85% full, capibox removes unused images by itself, the ones unused for longest first, until it is below 80%. An earlier version with a name of its own counts as unused too, so keep its code as well.

## When it fails

A build stops at the step that failed, with what that step wrote. For one kept on the server, `capibox build logs report` shows it.

| What you see | What to do |
|---|---|
| `the registry refused access` | The name is misspelt, or the image is private: save the login of that registry |
| `was never built on this server, or was removed from it` | Build it again, or check its name |
| `the command failed with exit code 1` | The lines above it are what that command wrote |
| `waiting for another build to finish` | Definitions are built one at a time, each for up to 2 hours |
| `ONBUILD is not supported` | Write its commands as `RUN` in your Dockerfile |
| A file from a web address is refused | `ADD` and `COPY` take files of the folder. Download it in a `RUN` |
| `HEALTHCHECK` or `VOLUME` has no effect | Use `health` and `volumes` in the [container](containers.md#the-fields-you-use-most) |
