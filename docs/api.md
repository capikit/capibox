# API and AI agents

Your own programs can ask capibox for all that the panel does, and an AI agent can do it for you. Both need a key, which acts as the person who made it.

## Make a key and try it

A REST API is a set of web addresses that answer programs. You send a request, and the answer comes as JSON, a text format that every language reads. The examples use `curl`, which makes requests from a terminal, and `jq`, which picks parts of the answer.

1. Make a key with the access **Terminal and REST API**. [API keys](people.md#api-keys) says how.
2. Put it in a variable and ask for your workspaces:

```bash
export CAPIBOX_TOKEN="the key you copied"
API=https://capibox.example.com/api/v1
AUTH="Authorization: Bearer $CAPIBOX_TOKEN"
curl -s $API/workspaces -H "$AUTH"
```

```json
[{"id": "01a2ba52-5792-7971-a4fc-2625ab08b549", "name": "Harbor Coffee", "createdAt": "2026-12-01T12:00:00Z", "role": "owner"}]
```

Almost every address has the workspace in it, by its `id`. Keep it for the next examples:

```bash
WS=01a2ba52-5792-7971-a4fc-2625ab08b549
```

## See and change things

```bash
# every container, and how it is
curl -s $API/workspaces/$WS/infra/container -H "$AUTH" |
  jq -r '.[] | "\(.name)  \(.status.state)  \(.status.summary)"'

# change one field, and keep the others
curl -s -X PATCH $API/workspaces/$WS/infra/container/site -H "$AUTH" \
  -H "Content-Type: application/json" -d '{"copies": 3}'

# restart it
curl -s -X POST $API/workspaces/$WS/infra/container/site/actions/restart -H "$AUTH"

# apply a file, like capibox apply
jq -n --rawfile yaml site.yaml '{yaml: $yaml}' |
  curl -s -X POST $API/workspaces/$WS/infra/apply -H "$AUTH" \
    -H "Content-Type: application/json" -d @-
```

The fields are those of the [files](files.md), in JSON. Every kind has the same addresses: put `domain`, `job`, `volume` or another in the place of `container`. The state is `ready`, `progressing`, `failed`, `stopped`, `idle` or `unknown`. When something is wrong, `status.reason` and `status.message` say what.

### Apply files that others write

A repository that many people change should not reach every secret that your key does. Add `secrets` to the request, with the names of the only secrets that the files may change, or give to programs that did not read them:

```bash
jq -n --rawfile yaml site.yaml '{yaml: $yaml, secrets: ["shop-db"]}' |
  curl -s -X POST $API/workspaces/$WS/infra/apply -H "$AUTH" \
    -H "Content-Type: application/json" -d @-
```

With `secrets: []` they touch none. Without it, the role of the key decides. `infra/diff` takes it too.

## Run something and read its answer

This runs a container once, waits for the end and removes it. It takes the fields of a [job](jobs.md), and `stdin`, a text that the program reads:

```bash
curl -s -X POST "$API/workspaces/$WS/run?wait=1" -H "$AUTH" \
  -H "Content-Type: application/json" \
  -d '{"image": "alpine:3", "command": ["wc", "-w"], "stdin": "one two three", "timeoutSec": 60}'
```

```json
{"exitCode": 0, "durationMs": 158, "stdout": "3\n", "stderr": "", "truncated": false}
```

Without `?wait=1` the answer comes little by little, one JSON object for each line that the program writes, and the exit code in the last one. Closing the request ends the container. Empty lines may come in between while the program is silent, so that no proxy cuts the answer. `files` takes up to 32 MB of files for the container, and `stdin` up to 8 MB.

## Send a folder to a volume

This puts the files of a `.tar.gz` in the folder `site` of the volume `uploads`, in place of what the folder had. `strip=1` leaves out the first folder of every path, which the archive of a repository has:

```bash
curl -s -X PUT "$API/workspaces/$WS/volumes/uploads/files/archive?path=site&strip=1" \
  -H "$AUTH" --data-binary @code.tar.gz
```

## When a request is refused

An error has a code for programs and a message for people:

```json
{"error": {"code": "invalid", "field": "copy", "message": "copy: unknown field; container takes image, port, copies"}}
```

| HTTP code | What to look at |
|---|---|
| 400 | Something in the request is wrong. The message says what |
| 401 | The key is missing, mistyped or was deleted |
| 403 | Your role, or the kind of key, does not allow it |
| 404 | The address, or a name that is not there. A workspace that is not yours answers this too |
| 409 | It clashes with what exists, such as a name already in use |
| 503 | The server is restarting. Try again in 30 seconds |

## Find any other address

The server describes its own API: every address, what it does and who may call it. The command shows it by subject, or writes it all to a file:

```bash
capibox api resources
capibox api "POST /workspaces/{ws}/run"
capibox api -o markdown > api.md
```

Without the command, ask for `/api/v1/reference?format=markdown` with your key. A few things, such as making keys and creating accounts, need a person signed in to the panel. The reference marks them with `person`.

## Connect an AI agent

An agent that runs on your computer, such as a coding assistant, can look after the containers for you. It connects through MCP, an open way for agents to use other programs, at the address of your panel followed by `/api/v1/mcp`.

1. In your agent, add an MCP server of the HTTP kind with the address `https://capibox.example.com/api/v1/mcp`. Give it no key.
2. The agent opens your browser on the page **Connect an AI agent**. Go on only if it was you who connected it, a moment ago.
3. Choose the workspace it may use. Turn on **Read-only** if it only has to look.
4. Press **Allow**. The page says **Agent connected**, and the agent can start.

An agent connected this way reaches only that workspace. It renews its own access while you use it, and loses it after 30 days without being used.

On a machine without a browser, make a key with the access **AI agents (MCP)**. Many agents keep their servers in a file like this one:

```json
{
  "mcpServers": {
    "capibox": {
      "type": "http",
      "url": "https://capibox.example.com/api/v1/mcp",
      "headers": {"Authorization": "Bearer YOUR_KEY"}
    }
  }
}
```

### What it can do

| Subject | To look | To change |
|---|---|---|
| Containers, domains and every other kind | `overview`, `list_resources`, `get_resource`, `diff_resources`, `list_events` | `create_resource`, `edit_resource`, `apply_resources`, `delete_resource`, `resource_action` |
| What is running now | `list_running`, `running_logs` | `running_action`, `run_container` |
| The workspace | `list_projects`, `get_quota` | `create_project` |
| How things are written | `explain`, `api_reference` | |

It has your role in the workspace, and nothing more. With read-only access it does not even see the tools of the last column. It is not given the passwords you saved, but it can read what your programs write. It cannot make keys or accounts, nor update the server.

### Before you trust it with real work

- Start with **Read-only**, or in a workspace made for trying things.
- capibox does not ask you before each thing an agent does. It tells the agent which tools delete, and many agents use that to ask you first: see how yours is set.
- What the agent reads goes to whoever runs its model, often another company.
- Texts written by strangers, such as the visits of a site, can carry orders meant to mislead an agent. Ask to see what it is going to change.

What it did is in [Activity](people.md#see-who-did-what), with your name and **via an AI agent (MCP)**. To end its access, delete its key in **Settings**, **My account**, **API keys**. One that signed in through the browser has the mark **Agent sign-in**.

### When it does not connect

| What the agent says | What to do |
|---|---|
| `this API key has no MCP access` | Make another key, with the access **AI agents (MCP)** |
| `unknown or expired API key` | The key was deleted, or was not used for 30 days. Connect the agent again |
| `the MCP endpoint is turned off` | An administrator turned it off with `mcp.enabled`, in the [settings](settings.md) |
| `origin not allowed` | The agent runs inside a web page. Add its address to `mcp.allowed_origins` |
| An address that does not match | There is a proxy in front of the server. Put its address in `trusted_proxies` |
