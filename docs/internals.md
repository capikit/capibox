# Internals

How the parts of capibox fit, from a file to a running container. It is for who changes the code; [AGENTS.md](../AGENTS.md) says in which folder each thing is.

```text
   capibox (the command)   panel   manifests folder   AI agents (/api/v1/mcp)
              \              |            |              /
               `-------------+--- REST API ------------'     internal/api
                                    |
                                 Manager                     internal/infra
            .---------------.-------+-------.---------------.
          engine          manager        gateway          access
       images, builds    containers      domains         firewalls
     volumes, networks   jobs, secrets   ports, HTTPS     addresses
```

## From a file to a running container

What happens after `capibox apply -f shop.yaml`:

1. The command (`internal/ctl`) reads the file and sends it to `POST /workspaces/{ws}/infra/apply`. The panel, the manifests folder and `/api/v1/mcp` call the same API; the last two do it inside the process, as the person they act for.
2. `internal/api` finds out who asks, by the session or the key, and what that role may do there. Every route is in `reference.go`, with the access it needs.
3. `infra.Manager.Apply` puts the resources in order: networks, volumes, secrets and logins first, then images, builds and firewalls, then containers and jobs, services, and domains at the end. Each one finds what it uses, and nothing opens before who may come in is known.
4. For each resource it reads the one there is, puts the fields of the file over it, checks the result and compares. A field that the file leaves out keeps its value. When nothing changes, nothing is done.
5. The part that keeps the kind saves it. A container is written in one transaction with its new version, and the ten last versions are kept.
6. The orchestrator (`internal/orchestrator`) wakes up. It compares what is saved with what runs, at once after a change and every 5 seconds, and does what is missing.
7. It downloads the image, asks `internal/runconfig` for the variables and files that come from secrets, and tells the engine to start a copy.
8. When the new copy answers its health check, the old one stops receiving visitors, has 5 seconds to end what it was doing, and is told to stop.
9. The router (`internal/routing`) sends visitors to the copies that are ready.

`capibox diff` and `--dry-run` go the same way, with a plan in place of the last steps.

## The kinds

`internal/infra/resource` describes every kind once: its fields, their help and their checks, and its actions. The flags of the command, `capibox explain`, the forms of the panel, the files and the tools of `/api/v1/mcp` are all made from it. So a new field is written there, in the type of the kind, and in the part that uses it, and then it is everywhere.

All kinds answer the same calls (`desk.Ops`): list, get, save and remove. Some have actions, such as `restart` or `run`, and those are described in the same place, with their arguments and the role they need.

## The four parts

They are one program, and each has one job. A part asks another through a small interface that it declares itself, never reads the records of another, and is tested alone. `internal/parts` has the test that fails when one imports another that it may not.

| Part | Its job | Packages |
|---|---|---|
| Engine | Run containers, and have what they are made of: images, builds, volumes, networks | `container`, `oci`, `build`, `runc`, `runconfig`, `infra/supply` |
| Manager | Keep them as asked: copies, versions, health, jobs, secrets | `orchestrator`, `jobs`, `imagepull`, `infra/workload` |
| Gateway | Receive visitors: domains, published ports, certificates | `routing`, `dnscert`, `infra/gateway` |
| Access | Say who may come in | `firewall`, `auth`, `infra/access` |

`internal/infra` is in front of them: it checks what all kinds share, finds the part and hands the request on. What crosses the parts is there too, such as `why.go`, which follows the path of a visitor and says where it breaks. `internal/app` puts everything together (`New`), starts it and stops it (`Run`).

## The engine

`container.Engine` is what the rest of the program sees. The engine of capibox needs no root and nothing installed, only Linux. Another one can take its place on a machine that already has it (`container_engine`).

- Images (`internal/oci`). They come from any registry, with each layer checked by its sum. A layer is unpacked once and shared by all the images that have it. `access.json` remembers which workspace may use each image, because one that came with a login, or was built here, is only of that workspace.
- A container is the capibox binary started again as its first process, in namespaces of its own. It stacks the layers of the image with a folder on top for what the program writes, and calls runc, which prepares the folders and devices, takes privileges away and starts the program.
- runc is the official program, inside the binary (`internal/runc`). Its sum is checked when capibox is built and each time the server starts.
- Users: root in a container is the user of capibox on the server. The other users of an image get a range of numbers of their own when the system gives one (`/etc/subuid`).
- Networks: each has a small network stack inside the capibox process (`network_linux.go`), with the names of its containers. It carries what goes out, and refuses the server itself and the other networks. There is no rule in the firewall of the system.
- Limits of memory, processor and processes are held by the groups of the kernel, which systemd hands to the service. Without the service they do not hold, and capibox says so.
- Containers outlive the server: their first process keeps their log and state on the disk, so a new capibox finds them running and goes on looking after them.

`internal/build` reads a Dockerfile or a recipe and makes one plan of both. Each step runs in a container and becomes a layer, named after what it was made from, so a step that did not change is not run again.

## Keeping them running

- Health: `probes.go` asks each copy every 5 seconds. Three failures in a row take it out of the way of visitors (`readiness`) or start it again (`liveness`).
- Restarts: a copy that ends is started again after 2 seconds, then 4, up to a minute. The wait begins again after a minute without trouble.
- Updates (`rollout.go`): a new version fails when its copies end three times, or none is ready in 10 minutes. The last version that worked then comes back, as a new version, with the same image it had (`image.go`), even if the name of the image now means another.
- Sleep (`sleep.go`): connections are counted, and a container without one for the time it says is stopped until the next arrives.
- Jobs (`internal/jobs`): a run is a container that ends. Its exit code and the end of what it wrote are kept.
- History (`internal/events`): what happened to each resource, with equal things counted as one. The activity log is another thing: it says who changed what.

## From an address to a container

There are two ways in, kept apart (`internal/app/planes.go`):

- The own port (`address`, `port`) shows the panel and the API. A request there for an address of the machine never asks the domains, so a wrong domain does not lock anybody out.
- The public ports (80 and 443) serve the domains, and the panel only at the domain that leads to it. Anything else is not found.

For each request the router finds the domain and the longest path that fits, asks the firewalls (`firewall.Guard`) and passes it to a ready copy. When the rules of the firewalls cannot be read, everybody is refused until they can. A request that only reads is asked again of another copy when the first goes away before it answers.

Certificates come from Let's Encrypt with the library certmagic (`routing/acme.go`), ahead of the first visitor and only for the domains there are. `internal/dnscert` gets one for a server without an open port, proved through DNS. Both keep their keys sealed, like the secrets.

## Who may do what

- Signing in (`kit/auth`): passwords are kept as argon2id. Sessions and API keys are random, and only their hash is kept.
- Roles: `domain.Role.Can` has the table of viewer, editor, admin and owner. A route under `/workspaces/{ws}` first checks that the person is a member and then loads what is asked within that workspace, so the id of another one is not found.
- Secrets: a container only stores the names. Giving it a secret that it did not read before needs the right to manage secrets, because a container can print what it gets.
- The way out (`kit/netguard`): every connection to an address that a person chose, and all that containers open, is checked by the address it resolves to, at the moment of connecting. The server itself and private networks are refused.

## Secrets and the master key

`internal/crypto`, over `kit/vault`, seals values with AES-256-GCM. Each workspace has a data key, kept in the database, sealed by the master key. The master key is only in memory: it comes from the environment or from a file, and a service gets it from systemd, which keeps it encrypted for that machine.

Changing the master key seals the data keys again, and touches no secret. A sealed value also carries its workspace, so it does not open in another. The server does not start with a wrong key.

## What is kept, and where

Everything is in the data folder: `/opt/capibox/data` on a server.

| Where | What |
|---|---|
| `capibox.db` | The database: people, resources, versions, runs, history. Postgres or MySQL can take its place |
| `containers/images`, `containers/volumes`, `containers/run` | Images by layer, the files of volumes, and the containers with their logs |
| `acme` | Certificates and their keys, sealed |
| `backups`, `manifests`, `templates`, `firewall` | Backups, the folder that the server applies, templates, and the lists of addresses that were read |
| `ctl.yaml` | A key of an administrator, for the command on the server itself |

`internal/store` has a file for each table, with its queries. The four parts reach it through interfaces of their own. Volumes, secrets, configs, networks, domains and the like share one table, `infra_resources`.

A backup (`internal/backup`) copies the database without stopping it, and each volume at one instant: the containers that write to it are frozen for a moment. It has the images built here, because no registry has them, and never the master key.

## Stopping, restarting, updating

When it is asked to stop, the server starts nothing new and waits for the runs of jobs and the builds under way (`internal/drain`), while it goes on answering. A schedule that comes due meanwhile is written down, and starts when it is back. The ports belong to systemd (`capibox.socket`), so a visitor who arrives in between waits, and is not refused.

An update (`autoupdate` and `release` of [kit](https://github.com/capikit/kit)) begins with a backup. The server cannot replace its own program: it writes the version it wants in a file, and a unit that runs as root downloads it, checks the signature and the sum, replaces the program and restarts it. When the new version does not answer in two minutes, the one before comes back.

## The panel

It is a Svelte application in `internal/ui/web`, built as plain files that go inside the binary. It has no way in of its own: all it knows comes from `/api/v1`, and the forms come from the description of the kinds. [Development](development.md#the-panel) says how to change it.
