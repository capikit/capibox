package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/capikit/capibox/internal/infra/resource"
)

// The API reference: every route of /api/v1 with what it does and who may
// call it, served to signed-in users at GET /api/v1/reference (JSON, or
// Markdown with ?format=markdown) and printed by "capibox api".
// TestReferenceCoversRoutes fails when a route is added without an entry
// here, or an entry outlives its route.

// endpoint documents one route. Access is who may call it: public, signedIn
// (any user or API key), agent (an API key with the mcp scope), person (a user
// signed in to the panel, not a key),
// administrator (of the server), or the workspace permission it needs (view,
// edit, manageSecrets, manageMembers, manageWorkspace). Paths are relative to
// /api/v1.
type endpoint struct {
	Group   string `json:"group"`
	Method  string `json:"method"`
	Path    string `json:"path"`
	Access  string `json:"access"`
	Summary string `json:"summary"`
}

var reference = []endpoint{
	{"System", "GET", "/reference", "signedIn", "this reference (?format=markdown, ?q= to filter): {base, intro, endpoints, outside}; outside: the addresses that are not under the base"},
	{"System", "GET", "/health", "public", "whether the server is up: {status}, \"draining\" while it finishes its work before a restart. Signed in, or asked on the server itself: also version, database and, while draining, running (runs of jobs, image builds and containers that run once still going) and until (when it stops waiting at the latest; POST /restart/now stops it at once). Without a session every other unknown or protected route answers 401 alike"},
	{"System", "GET", "/setup", "public", "whether the first administrator still has to be created, and who runs the server {legal: {operator, contact}}"},
	{"System", "POST", "/setup", "public", "create the first administrator"},
	{"System", "GET", "/update", "signedIn", "installed and latest release"},
	{"System", "POST", "/update", "signedIn", "install a newer release {version} (administrators; a person in the panel or an API key of capibox that is not read-only, never MCP): a backup is made first and the server restarts"},
	{"System", "GET", "/update/releases", "signedIn", "the releases this server can install, newest first, and the one it runs {current, releases: [{version, name, notes, url, publishedAt}]}; ?refresh=1 looks again now (administrators)"},
	{"System", "GET", "/update/auto", "signedIn", "automatic updates: mode (notify | auto), schedule (a cron line of 5 fields, in the server's time), where the setting comes from (panel | config), whether this server can install on its own, the next planned check and the last automatic attempt (administrators)"},
	{"System", "POST", "/restart/now", "signedIn", "while the server is restarting (GET /health says draining), stop waiting for the runs of jobs and image builds still going: it stops now and they are cut {cut: how many}; 409 when it is not restarting (administrators; a person in the panel or an API key of capibox that is not read-only, never MCP)"},
	{"System", "PUT", "/update/auto", "signedIn", "only notify or install new releases automatically {mode: notify | auto, schedule: cron line of 5 fields, in the server's time (default 0 4 * * *)}; wins over update.auto / update.auto_schedule (administrators; a person in the panel or an API key of capibox that is not read-only, never MCP)"},
	{"System", "GET", "/schedule/next", "signedIn", "preview a cron line: the next times it comes in the server's local time {cron, next: [...]} (?cron=, ?n= 1 to 10, default 3; ?timezone=America/Sao_Paulo reads the line in that zone's clock); 400 with why when it does not parse"},
	{"System", "GET", "/manifests", "signedIn", "the manifests folder: files applied automatically when they change, and what each did (administrators)"},
	{"System", "GET", "/https", "signedIn", "HTTPS on a private network: the name at a DNS service, its certificate (state off, pending, issued or error), the addresses capibox answers at (urls; when the network reaches none, closed says what is missing: ports, the right to open 443, or address, which lets only this machine in) and whether the name resolves here (administrators)"},
	{"System", "PUT", "/https", "signedIn", "turn it on or change it {provider (duckdns | desec), domain (my-home, my-home.duckdns.org, my-home.dedyn.io), token (of the account at the DNS service; empty keeps the saved one), ip (optional; empty follows the server's address)}: points the name at the server and requests a certificate for it and *.name through a DNS challenge, so nothing has to be reachable from the internet (administrators)"},
	{"System", "DELETE", "/https", "signedIn", "turn it off: forgets the token and deletes the certificate (administrators)"},
	{"System", "POST", "/https/renew", "signedIn", "request the certificate again now (administrators)"},
	{"System", "GET", "/audit", "signedIn", "what happened to the server itself: sign-ins, accounts, invites, backups, updates (administrators; the filters of a workspace's audit log)"},
	{"System", "GET", "/backups", "signedIn", "backups of the whole server, the schedule, where they are kept and how full the disks are (administrators)"},
	{"System", "POST", "/backups", "signedIn", "start a backup now, in the background (GET /backups shows running and lastError): database, volumes, certificates and the images built here (administrators)"},
	{"System", "PUT", "/backups/settings", "signedIn", "when backups are made and how long they are kept {schedule (cron; empty: off), keep (count; 0: no limit), keepDays (0: no limit)}; applies at once (administrators)"},
	{"System", "GET", "/backups/{name}", "signedIn", "download a backup (.tar.gz; administrators)"},
	{"System", "DELETE", "/backups/{name}", "signedIn", "delete a backup (administrators)"},
	{"System", "GET", "/users", "signedIn", "users of this server"},
	{"System", "POST", "/users", "person", "add a user (administrators)"},
	{"System", "GET", "/users/{uid}", "signedIn", "an account (by id or e-mail) and the workspaces it belongs to (administrators)"},
	{"System", "PATCH", "/users/{uid}", "signedIn", "change an account: name, email, disabled (it cannot sign in; its sessions and keys stop) and isAdmin (only a person signed in to the panel); a person, or an administrator's own key that is not read-only (administrators)"},
	{"System", "POST", "/users/{uid}/password", "person", "give an account a new password and sign it out everywhere (administrators)"},
	{"System", "POST", "/users/{uid}/signout", "signedIn", "end every session of an account and revoke its API keys; a person, or an administrator's own key that is not read-only (administrators)"},
	{"System", "GET", "/invites", "signedIn", "invites: single-use links that let a person create their own account (administrators)"},
	{"System", "POST", "/invites", "person", "create an invite; the answer has its link, shown this once (administrators)"},
	{"System", "DELETE", "/invites/{id}", "signedIn", "cancel an invite (administrators)"},
	{"System", "GET", "/invite/{token}", "public", "whether an invite link still works"},
	{"System", "POST", "/invite/{token}", "public", "create an account from an invite link and sign in"},
	{"Account", "GET", "/api-keys", "signedIn", "your API keys"},
	{"Account", "POST", "/api-keys", "person", "create an API key {name, scopes, readOnly}; the secret is shown once"},
	{"Account", "POST", "/cli-auth", "public", "a terminal asks to sign in (capibox login URL): returns a code to show and a secret only it keeps"},
	{"Account", "POST", "/cli-auth/poll", "public", "the terminal asks whether its code was authorized; once, it receives its new API key"},
	{"Account", "GET", "/cli-auth/{code}", "person", "a terminal's waiting sign-in request, to show before answering"},
	{"Account", "POST", "/cli-auth/{code}", "person", "authorize (a new API key for the chosen workspace) or refuse a terminal's sign-in"},
	{"Account", "GET", "/oauth/requests/{id}", "person", "an agent's waiting MCP sign-in request, to show on the consent page: {clientName (what the agent says it is, unverified), redirectUri, redirectHost, loopback, expiresAt}"},
	{"Account", "POST", "/oauth/requests/{id}", "person", "allow {approve: true, workspace, readOnly} or refuse an agent's MCP sign-in; answers {status, redirect}, the address to send the browser back to the agent (with a single-use code, or error=access_denied). Never answered on its own"},
	{"Account", "DELETE", "/api-keys/{id}", "person", "revoke an API key (a key of MCP sign-in: its refresh token stops working too)"},
	{"Account", "POST", "/mcp", "agent", "MCP for external agents: API keys with the mcp scope, from Settings or from MCP sign-in; without one, 401 with WWW-Authenticate naming the metadata at /.well-known/oauth-protected-resource"},
	{"Account", "POST", "/auth/login", "public", "sign in; sets the session cookie"},
	{"Account", "POST", "/auth/logout", "signedIn", "sign out"},
	{"Account", "GET", "/auth/me", "signedIn", "the signed-in user and their workspaces; paused: true on a server where nothing starts by itself (its setting paused)"},
	{"Account", "PATCH", "/auth/me", "person", "change your name, language or password, or mark the first-visit tour as seen (welcomed)"},
	{"Workspaces", "GET", "/workspaces", "signedIn", "workspaces you belong to"},
	{"Workspaces", "POST", "/workspaces", "signedIn", "create a workspace {name}"},
	{"Workspaces", "GET", "/workspaces/{ws}", "view", "a workspace, your role in it and what it holds {contents: {projects, members, infra (its resources by kind), manifests (files of the server's manifests folder applied to it)}}"},
	{"Workspaces", "PATCH", "/workspaces/{ws}", "manageWorkspace", "rename a workspace {name}"},
	{"Workspaces", "DELETE", "/workspaces/{ws}", "manageWorkspace", "delete a workspace with everything in it, for good (?name=: its exact name); 409 with what to do first while it has resources or files in the manifests folder (a person in the panel or an API key of capibox that is not read-only, never MCP)"},
	{"Workspaces", "POST", "/workspaces/{ws}/owner", "manageWorkspace", "pass a workspace on to one of its admins {userId}: they become the owner and you an admin (a person in the panel or an API key of capibox that is not read-only, never MCP)"},
	{"Workspaces", "POST", "/workspaces/{ws}/leave", "view", "leave a workspace; its owner passes it on first (a person in the panel or an API key of capibox that is not read-only, never MCP)"},
	{"Workspaces", "GET", "/workspaces/{ws}/audit", "manageMembers", "audit log, newest first (?action= how an action starts, several with commas; ?actor=, ?before=, ?limit=; ?format=csv)"},
	{"Workspaces", "GET", "/workspaces/{ws}/members", "view", "members and their roles"},
	{"Workspaces", "POST", "/workspaces/{ws}/members", "manageMembers", "add a member {email, role}"},
	{"Workspaces", "PATCH", "/workspaces/{ws}/members/{userId}", "manageMembers", "change a member's role"},
	{"Workspaces", "DELETE", "/workspaces/{ws}/members/{userId}", "manageMembers", "remove a member"},
	{"Workspaces", "GET", "/workspaces/{ws}/quota", "view", "the workspace's quota (CPUs, memory, and replicas: the copies of its containers; 0 = no cap) and what is in use (members, and administrators of the server of any workspace)"},
	{"Workspaces", "PUT", "/workspaces/{ws}/quota", "signedIn", "set the workspace's quota; all zero removes it (administrators of the server, members or not; a person in the panel or an API key of capibox that is not read-only, never MCP)"},
	{"Projects", "GET", "/workspaces/{ws}/projects", "view", "projects, each with how many resources it holds (infra) and of which kinds (kinds)"},
	{"Projects", "POST", "/workspaces/{ws}/projects", "edit", "create a project"},
	{"Projects", "GET", "/workspaces/{ws}/projects/{pid}", "view", "a project, how many resources it holds (infra) and of which kinds (kinds)"},
	{"Projects", "PATCH", "/workspaces/{ws}/projects/{pid}", "edit", "change a project {name, description}"},
	{"Projects", "DELETE", "/workspaces/{ws}/projects/{pid}", "edit", "delete a project; refused while it holds resources (move or delete them first)"},
	{"Projects", "GET", "/workspaces/{ws}/projects/{pid}/activity", "view", "what was done in a project, newest first (the filters of the workspace's audit log; ?actor=agent: only by AI agents, over /mcp)"},
	{"Resources", "GET", "/workspaces/{ws}/infra", "view", "what this server can run (engine, limits)"},
	{"Resources", "GET", "/workspaces/{ws}/infra/kinds", "view", "the kinds of resources (" + strings.Join(resource.KindNames(), ", ") + "): their fields, actions and which verbs they take; the command line and MCP are built from it"},
	{"Resources", "POST", "/workspaces/{ws}/infra/apply", "edit", "create or update resources from files {yaml | objects, dryRun, secrets}, in dependency order; fields a file leaves out keep their value. secrets: [NAME], when it is there, names the only secrets that the files may change or hand to programs that did not read them (for files that others write). Answers {results: [{kind, name, action: created|updated|unchanged|deleted, changes}]}, and for a refusal also {error: {code, message, resource: KIND/NAME}} with what was applied before it; secrets and registry logins need manageSecrets"},
	{"Resources", "POST", "/workspaces/{ws}/infra/diff", "view", "what apply would change {yaml | objects}, without changing anything"},
	{"Resources", "GET", "/workspaces/{ws}/infra/export", "view", "resources as a file (?kind=KIND&name=NAME; no name: every resource of the kind; no kind: everything that can be created); secrets without values"},
	{"Resources", "GET", "/workspaces/{ws}/infra/{kind}", "view", "resources of a kind with their status {state, reason, message, summary, details}; ?project=ID|NAME|none filters. The details of a domain have url, the address it opens at (https://shop.example.com), left out while nobody can open it: it waits for its certificate, it leads nowhere yet, or its name is a wildcard"},
	{"Resources", "POST", "/workspaces/{ws}/infra/{kind}", "edit", "create a resource (the body is the object; ?dryRun=1 only checks); secrets and registry logins need manageSecrets. One that exists is refused with 409, except an image: it is downloaded again, and the answer {action, note} says updated when its registry had a newer one, unchanged when it is the newest already"},
	{"Resources", "POST", "/workspaces/{ws}/infra/{kind}/actions/{action}", "view", "an action of the whole kind {args, dryRun} (image prune, for instance; actions that change something need edit)"},
	{"Resources", "GET", "/workspaces/{ws}/infra/{kind}/{name}", "view", "a resource and its status; ?format=yaml for its file (names are URL-escaped: images hold / and :)"},
	{"Resources", "PATCH", "/workspaces/{ws}/infra/{kind}/{name}", "edit", "change fields of a resource (JSON merge: null removes a field; ?dryRun=1 only checks); answers the changes"},
	{"Resources", "DELETE", "/workspaces/{ws}/infra/{kind}/{name}", "edit", "delete a resource; refused while it is in use (a volume, secret, config or network a container uses)"},
	{"Resources", "POST", "/workspaces/{ws}/infra/{kind}/{name}/actions/{action}", "view", "an action {args, dryRun}: restart, stop, start, rollback, run, check, request, revisions, events, files, read, write, tag… (see /infra/kinds; actions that change something need edit)"},
	{"Resources", "GET", "/workspaces/{ws}/infra/{kind}/{name}/logs", "view", "logs of a container, every copy's lines marked with its name (?copy=NAME: only one's), or of a job's last run (?run=ID: another), also while it goes on; ?tail=N lines, ?follow=1 keeps streaming, ?format=json: a JSON object per line {copy, time, stream, text}"},
	{"Resources", "POST", "/workspaces/{ws}/infra/{kind}/{name}/exec", "edit", "run a command in a copy of a container (?copy=NAME, the first ready one by default) {cmd, env, stdin, user, workDir}; answers newline-delimited JSON, {stream, text} or for what is not text {stream, base64}, and last {exitCode} or {error}"},
	{"Resources", "GET", "/workspaces/{ws}/infra/{kind}/{name}/exec", "edit", "the same joined to a WebSocket, for input that comes little by little and for any bytes, as /containers/{cid}/exec. Not for read-only keys"},
	{"Resources", "GET", "/workspaces/{ws}/infra/{kind}/{name}/shell", "edit", "a terminal in a copy over a WebSocket, as /containers/{cid}/shell. Not for read-only keys"},
	{"Resources", "GET", "/workspaces/{ws}/infra/{kind}/{name}/port-forward", "edit", "a TCP tunnel to a port of a container or service over a WebSocket (?port=N; binary messages carry the bytes). Not for read-only keys"},
	{"Resources", "GET", "/workspaces/{ws}/infra/events", "view", "event history (filter by kind and name)"},
	{"Resources", "GET", "/workspaces/{ws}/infra/usage", "view", "CPU and memory of what runs, summed over the copies of each container (top)"},
	{"Resources", "GET", "/workspaces/{ws}/infra/summary", "view", "Overview: every kind counted by state (ok, busy, bad, off), the containers, and the resources that failed; ?project=ID|NAME|none counts only that project's (the containers are always the whole workspace's)"},
	{"Resources", "GET", "/domains", "administrator", "domains of every workspace, the system one included: [{workspace, workspaceId, domain}]"},
	{"Resources", "GET", "/workspaces/{ws}/volumes/{vol}/files", "view", "list a folder of a volume (?path=, relative; empty for the root): [{name, dir, size, modTime}], folders first. Built-in engine only (501 for Docker volumes)"},
	{"Resources", "GET", "/workspaces/{ws}/volumes/{vol}/files/content", "view", "download a file of a volume (?path=), streamed as an attachment"},
	{"Resources", "PUT", "/workspaces/{ws}/volumes/{vol}/files/content", "edit", "upload a file into a volume (?path=; the body is the file, streamed): the volume must exist; makes missing folders and replaces a file there; larger than containers.volume_upload_max_mb (512 MB) answers 413. Returns {volume, path, size}"},
	{"Resources", "PUT", "/workspaces/{ws}/volumes/{vol}/files/archive", "edit", "put the files of an archive in a folder of a volume (?path=; the body is a .tar.gz, streamed), in place of everything the folder had; ?strip=N leaves out the first N folders of every path (1 for the archive of a repository). The volume must exist; at most containers.build_context_max_mb (1024 MB), sent and unpacked. Returns {volume, path, files, bytes}"},
	{"Resources", "DELETE", "/workspaces/{ws}/volumes/{vol}/files", "edit", "delete a file of a volume (?path=), or a folder and what it holds with ?recursive=true"},
	{"Running", "POST", "/workspaces/{ws}/run", "edit", "run a container once, to its end, and remove it: the fields of a job, flat, as in a file {image, command, env, volumes, timeoutSec…}, files up to 32 MB together, stdin (text for its standard input, up to 8 MB; other bytes in base64, with stdinEncoding: base64) and name (what it is called while it runs). Answers one JSON object per line as things happen: {message} (pulling the image), {stream: stdout|stderr, text} (with encoding: base64 when it is not text), and last {exitCode, durationMs}, or {error, exitCode: -1} when it could not run or ran out of time; closing the request ends the container. With ?wait=1 a single object at the end {exitCode, stdout, stderr, durationMs, truncated, error} (stdoutEncoding, stderrEncoding: base64 when it is not text)"},
	{"Running", "GET", "/workspaces/{ws}/containers", "view", "every container of the workspace, running or not: copies of containers, runs of jobs, containers that run once"},
	{"Running", "DELETE", "/workspaces/{ws}/containers/{cid}", "edit", "remove a container"},
	{"Running", "POST", "/workspaces/{ws}/containers/{cid}/exec", "edit", "run a command in a container {cmd, env, stdin, user, workDir}"},
	{"Running", "GET", "/workspaces/{ws}/containers/{cid}/exec", "edit", "run a command in a container over a WebSocket: first a text message {cmd, env, user, workDir}; then binary messages are its input, which text {type: eof} ends; what it writes comes as binary messages whose first byte is 1 (output) or 2 (errors), and the server ends with {type: exit, code} or {type: error, message}. Not for read-only keys"},
	{"Running", "GET", "/workspaces/{ws}/containers/{cid}/shell", "edit", "a terminal in a running container, over a WebSocket: first a text message {cmd (none: a shell), user, rows, cols}; then binary messages are the keys typed and the screen, text {type: resize, rows, cols} follows the window, and the server ends with {type: exit, code} or {type: error, message}. Not for read-only keys; closed after 30 minutes with nothing typed"},
	{"Running", "GET", "/workspaces/{ws}/containers/{cid}/logs", "view", "logs of a container"},
	{"Running", "POST", "/workspaces/{ws}/containers/{cid}/{action:stop|start}", "edit", "stop or start a container"},
	{"Running", "POST", "/workspaces/{ws}/images/build", "edit", "build an image now from a Dockerfile or recipe: a multipart form {name, version, dockerfile | recipe, args (JSON), nocache: 1, context (the folder as .tar.gz)}. It is named local/NAME:latest, and local/NAME:VERSION too when version is there. Answers the output as text; the last line is result: ok or result: error and why"},
}

var referenceIntro = `Base path: /api/v1. Send a session cookie (the panel) or an API key
as "Authorization: Bearer <key>". Bodies and answers are JSON. Workspace
routes start with /workspaces/{ws}, where {ws} is the workspace id. Errors
come as {"error": {"code": "invalid|not_found|conflict|forbidden|unauthorized|internal",
"message": "...", "field": "..."}}; field names the parameter at fault.

Access: public (no sign-in), signedIn (any user or API key), agent (an API key
with the mcp scope), person (a user
signed in to the panel; API keys are refused), or the workspace permission
the route needs: view (every role), edit (editor, admin, owner),
manageSecrets and manageMembers (admin, owner), manageWorkspace (owner);
administrator is an administrator of the whole server.

Other entry points, outside /api/v1:` + entryPointsText()

// entryPoint documents a route outside /api/v1. TestReferenceCoversRoutes
// checks these too.
type entryPoint struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Summary string `json:"summary"`
}

var entryPoints = []entryPoint{
	{"GET", "/.well-known/oauth-protected-resource", "MCP sign-in: protected resource metadata (RFC 9728) of /api/v1/mcp"},
	{"GET", "/.well-known/oauth-protected-resource/api/v1/mcp", "the same, at the address made from /api/v1/mcp"},
	{"GET", "/.well-known/oauth-authorization-server", "MCP sign-in: authorization server metadata (RFC 8414)"},
	{"*", "/.well-known/*", "anything else there: 404"},
	{"POST", "/oauth/register", "MCP sign-in: an agent registers itself (RFC 7591; public clients, redirect to loopback http or https; rate-limited)"},
	{"GET", "/oauth/authorize", "MCP sign-in: authorization request (code, PKCE S256, state, resource); sends the browser to the consent page"},
	{"POST", "/oauth/token", "MCP sign-in: a code or refresh token for a key of the mcp scope (form-encoded)"},
}

func entryPointsText() string {
	var b strings.Builder
	for _, e := range entryPoints {
		fmt.Fprintf(&b, "\n- %s %s: %s", e.Method, e.Path, e.Summary)
	}
	return b.String()
}

func (s *Server) apiReference(w http.ResponseWriter, r *http.Request) {
	list := reference
	if q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))); q != "" {
		list = nil
		for _, e := range reference {
			if strings.Contains(strings.ToLower(e.Group+" "+e.Method+" "+e.Path+" "+e.Summary), q) {
				list = append(list, e)
			}
		}
	}
	if r.URL.Query().Get("format") == "markdown" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(referenceMarkdown(list)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"base": "/api/v1", "intro": referenceIntro, "endpoints": list, "outside": entryPoints})
}

func referenceMarkdown(list []endpoint) string {
	var b strings.Builder
	b.WriteString("# capibox REST API\n\n" + referenceIntro + "\n")
	group := ""
	for _, e := range list {
		if e.Group != group {
			group = e.Group
			fmt.Fprintf(&b, "\n## %s\n\n| Method | Path | Access | What it does |\n|---|---|---|---|\n", group)
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", e.Method, e.Path, e.Access, strings.ReplaceAll(e.Summary, "|", "\\|"))
	}
	return b.String()
}
