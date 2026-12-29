package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

// What a tool does to the server: it only reads, it changes something, or it
// may take away what cannot be put back.
type effect int

const (
	reads effect = iota
	changes
	deletes
)

// mcpTool is one thing an agent can do: its name and words, what it takes, and
// the requests to the REST API it is made of.
type mcpTool struct {
	name, title, help string
	does              effect
	input             map[string]any
	required          []string
	run               func(c *mcpCaller, a args) (string, error)
}

// sdk is the tool as the MCP SDK describes it.
func (t mcpTool) sdk() *mcp.Tool {
	schema := map[string]any{"type": "object", "properties": t.input, "additionalProperties": false}
	if len(t.required) > 0 {
		schema["required"] = t.required
	}
	lose, outside := t.does == deletes, false
	return &mcp.Tool{Name: t.name, Title: t.title, Description: t.help, InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: t.does == reads, DestructiveHint: &lose, OpenWorldHint: &outside}}
}

// args are the arguments of a call.
type args map[string]any

func (a args) text(k string) string {
	v, _ := a[k].(string)
	return strings.TrimSpace(v)
}

func (a args) yes(k string) bool {
	v, _ := a[k].(bool)
	return v
}

func (a args) number(k string, unset int) int {
	if v, ok := a[k].(float64); ok && v >= 1 {
		return int(v)
	}
	return unset
}

// --- what a tool takes ----------------------------------------------------

func textArg(help string) map[string]any {
	return map[string]any{"type": "string", "description": help}
}

func yesArg(help string) map[string]any {
	return map[string]any{"type": "boolean", "description": help}
}

func numberArg(help string, most int) map[string]any {
	return map[string]any{"type": "integer", "minimum": 1, "maximum": most, "description": help}
}

func oneOf(help string, names ...string) map[string]any {
	return map[string]any{"type": "string", "enum": names, "description": help}
}

var (
	anyKind = oneOf("Its kind", resource.KindNames()...)
	dryRun  = yesArg("Only check; change nothing")
)

// ofWorkspace adds the workspace every tool about its resources takes.
func ofWorkspace(input map[string]any) map[string]any {
	input["workspace"] = textArg("Workspace name; default: the first workspace of the key's user")
	return input
}

// fieldArg describes a field of the catalog as an argument.
func fieldArg(f resource.Field) map[string]any {
	out := map[string]any{"description": f.Help}
	switch f.Type {
	case "int":
		out["type"] = "integer"
	case "bool":
		out["type"] = "boolean"
	case "string", "number":
		out["type"] = f.Type
	case "strings":
		out["type"] = "array"
	case "map":
		out["type"] = "object"
	}
	return out
}

// runInput are the fields of a container that runs once.
func runInput() map[string]any {
	in := map[string]any{"stdin": textArg("Text the program reads from its standard input")}
	for _, f := range resource.RunFields() {
		in[f.Name] = fieldArg(f)
	}
	return ofWorkspace(in)
}

// resourceGuide is how a resource is written, for the tools that take one.
const resourceGuide = `A resource is flat YAML: kind, name, optional project and labels, then its fields. Example:
kind: container
name: api
image: ghcr.io/me/api:1.2
port: 8080
copies: 2
env:
  LOG_LEVEL: info
  DB_PASSWORD: {secret: db, key: password}
volumes: [/var/lib/app]
---
kind: domain
name: api.example.com
to: api
Other containers reach it at NAME:PORT; a domain leads people to it (to: the name of a container, or {/: site, /api: api}); publish: 30432:5432 on the container opens a port of the server for programs that are not a browser. A volume given by path only is made with the container; volumes with a name, secrets, configs and networks are created first (they are never made by mistake). Changing copies or the image is changing that field.`

// mcpTools are the tools, in the order agents see them.
var mcpTools []mcpTool

func init() { mcpTools = capiboxTools() }

func capiboxTools() []mcpTool {
	return []mcpTool{
		{name: "explain", title: "Explain the files and the kinds", does: reads,
			help:  "How a resource is written. With a kind (" + strings.Join(resource.KindNames(), ", ") + "): what it is for, its fields and its actions with their arguments.",
			input: map[string]any{"kind": textArg("One kind; empty for the format and all of them")},
			run: func(_ *mcpCaller, a args) (string, error) {
				name := a.text("kind")
				if name == "" {
					return resource.Reference(), nil
				}
				k := resource.KindOf(name)
				if k == nil {
					return "", fmt.Errorf("unknown kind %q (the kinds are %s)", name, strings.Join(resource.KindNames(), ", "))
				}
				return resource.KindReference(*k), nil
			}},
		{name: "overview", title: "How things are", does: reads,
			help:  "Every kind counted by state (ok, busy, bad, off), the containers, and what failed with its reason: the first look before going into one kind.",
			input: ofWorkspace(map[string]any{}),
			run: func(c *mcpCaller, _ args) (string, error) {
				return c.answer("GET", c.in("infra", "summary"), nil)
			}},
		{name: "list_resources", title: "List resources", does: reads,
			help:  "Lists the resources of the workspace (every kind, or one): project, state, summary and, for what is not ready, the reason.",
			input: ofWorkspace(map[string]any{"kind": textArg("Only this kind"), "project": textArg("Only this project (name); \"none\" for what is in no project")}),
			run:   listResources},
		{name: "get_resource", title: "Get a resource", does: reads, required: []string{"kind", "name"},
			help:  "Returns a resource as YAML (ready to change and apply again) with its status. A secret comes without its values.",
			input: ofWorkspace(map[string]any{"kind": anyKind, "name": textArg("Its name")}),
			run: func(c *mcpCaller, a args) (string, error) {
				var o resource.Object
				if err := c.call("GET", c.in("infra", a.text("kind"), a.text("name")), nil, &o); err != nil {
					return "", err
				}
				y, err := resource.EncodeYAML(o.Clean())
				if err != nil {
					return "", err
				}
				st, _ := json.Marshal(o.Status)
				return string(y) + "\n# status: " + string(st) + "\n", nil
			}},
		{name: "create_resource", title: "Create a resource", does: changes, required: []string{"yaml"},
			help:  "Creates one resource from YAML; refused when the name exists. " + resourceGuide,
			input: ofWorkspace(map[string]any{"yaml": textArg("The resource"), "dry_run": dryRun}),
			run: func(c *mcpCaller, a args) (string, error) {
				objs, err := resource.Decode([]byte(a.text("yaml")))
				if err != nil {
					return "", err
				}
				if len(objs) != 1 {
					return "", errors.New("create_resource makes one resource; apply_resources takes several")
				}
				return c.answer("POST", c.in("infra", objs[0].Kind)+a.dry(), objs[0])
			}},
		{name: "edit_resource", title: "Change fields of a resource", does: changes, required: []string{"kind", "name", "changes"},
			help:  "Changes the given fields of a resource; the others keep their values (null removes one). Changing copies or the image is changing that field.",
			input: ofWorkspace(map[string]any{"kind": anyKind, "name": textArg("Its name"), "changes": textArg("The fields to change, as YAML"), "dry_run": dryRun}),
			run: func(c *mcpCaller, a args) (string, error) {
				return c.answer("PATCH", c.in("infra", a.text("kind"), a.text("name"))+a.dry(), map[string]any{"yaml": a.text("changes")})
			}},
		{name: "delete_resource", title: "Delete a resource", does: deletes, required: []string{"kind", "name"},
			help:  "Deletes a resource. A volume, secret, config or network in use is refused. Ask the person first.",
			input: ofWorkspace(map[string]any{"kind": anyKind, "name": textArg("Its name"), "dry_run": dryRun}),
			run: func(c *mcpCaller, a args) (string, error) {
				return c.answer("DELETE", c.in("infra", a.text("kind"), a.text("name"))+a.dry(), nil)
			}},
		{name: "apply_resources", title: "Create or update resources from YAML", does: changes, required: []string{"yaml"},
			help:  "Creates or updates resources by name (several YAML documents separated by ---); fields a document leaves out keep their values, and applying the same file again changes nothing. Use dry_run (or diff_resources) to see the changes first. " + resourceGuide,
			input: ofWorkspace(map[string]any{"yaml": textArg("One or more resources"), "dry_run": dryRun}),
			run: func(c *mcpCaller, a args) (string, error) {
				return c.answer("POST", c.in("infra", "apply"), map[string]any{"yaml": a.text("yaml"), "dryRun": a.yes("dry_run")})
			}},
		{name: "diff_resources", title: "Show what applying YAML would change", does: reads, required: []string{"yaml"},
			help:  "What apply_resources would change, field by field, without changing anything.",
			input: ofWorkspace(map[string]any{"yaml": textArg("One or more resources")}),
			run: func(c *mcpCaller, a args) (string, error) {
				return c.answer("POST", c.in("infra", "diff"), map[string]any{"yaml": a.text("yaml")})
			}},
		{name: "resource_action", title: "Run an action of a resource", does: deletes, required: []string{"kind", "action"},
			help: "Runs an action of a resource: logs, exec, restart, stop, start, rollback, revisions, events, request (an HTTP request from inside a copy or service: the way to test it), run and runs (a job), check (a domain: a request through it), files/read/write/remove (a volume), tag and prune (images)… explain with the kind lists its actions and arguments.",
			input: ofWorkspace(map[string]any{"kind": anyKind, "name": textArg("The resource; empty for an action of the whole kind"), "action": textArg("The action"),
				"args": map[string]any{"type": "object", "description": "The action's arguments"}, "dry_run": dryRun}),
			run: func(c *mcpCaller, a args) (string, error) {
				path := []string{"infra", a.text("kind")}
				if n := a.text("name"); n != "" {
					path = append(path, n)
				}
				return c.answer("POST", c.in(append(path, "actions", a.text("action"))...), map[string]any{"args": a["args"], "dryRun": a.yes("dry_run")})
			}},
		{name: "list_events", title: "What happened lately", does: reads,
			help: "The latest events of the workspace (newest first): what started, failed, restarted or went back to the version before.",
			input: ofWorkspace(map[string]any{"kind": textArg("Only this kind: container, job, domain or image"), "name": textArg("Only this resource"),
				"warnings": yesArg("Only warnings"), "limit": numberArg("How many; default 50", 500)}),
			run: func(c *mcpCaller, a args) (string, error) {
				q := url.Values{"kind": {a.text("kind")}, "name": {a.text("name")}, "limit": {strconv.Itoa(a.number("limit", 50))}}
				if a.yes("warnings") {
					q.Set("type", "warning")
				}
				return c.answer("GET", c.in("infra", "events")+"?"+q.Encode(), nil)
			}},
		{name: "list_running", title: "List what is running", does: reads,
			help:  "Everything running in the workspace (the copies of containers, job runs, containers that run once) with its state and, when the server measures it, CPU and memory.",
			input: ofWorkspace(map[string]any{}),
			run:   listRunning},
		{name: "running_logs", title: "Read what a running copy wrote", does: reads, required: []string{"container"},
			help:  "The last lines one copy wrote. resource_action logs joins the copies of a container.",
			input: ofWorkspace(map[string]any{"container": textArg("Id or name, from list_running"), "tail": numberArg("How many lines; default 300", 5000)}),
			run: func(c *mcpCaller, a args) (string, error) {
				return c.answer("GET", c.in("containers", a.text("container"), "logs")+"?tail="+strconv.Itoa(a.number("tail", 300)), nil)
			}},
		{name: "running_action", title: "Stop, start or remove a running copy", does: deletes, required: []string{"container", "action"},
			help:  "Stops, starts or removes one running copy. A container puts its copies back: to turn it off or restart it, use resource_action.",
			input: ofWorkspace(map[string]any{"container": textArg("Id or name, from list_running"), "action": oneOf("What to do", "stop", "start", "remove")}),
			run: func(c *mcpCaller, a args) (string, error) {
				id := a.text("container")
				switch action := a.text("action"); action {
				case "stop", "start":
					return c.answer("POST", c.in("containers", id, action), nil)
				case "remove":
					if err := c.call("DELETE", c.in("containers", id), nil, nil); err != nil {
						return "", err
					}
					return jsonText(map[string]any{"removed": id}), nil
				}
				return "", errors.New("action is stop, start or remove")
			}},
		{name: "run_container", title: "Run a container once", does: changes, required: []string{"image"},
			help:  "Runs a container to its end, removes it, and answers its exit code and what it wrote. For something to do now (a check, a conversion, a command against a volume); what should stay running is a container, and what repeats is a job.",
			input: runInput(),
			run: func(c *mcpCaller, a args) (string, error) {
				body := maps.Clone(a)
				delete(body, "workspace")
				return c.answer("POST", c.in("run")+"?wait=1", body)
			}},
		{name: "list_projects", title: "List projects", does: reads,
			help:  "Lists the projects of the workspace and how many resources of each kind they hold.",
			input: ofWorkspace(map[string]any{}),
			run: func(c *mcpCaller, _ args) (string, error) {
				return c.answer("GET", c.in("projects"), nil)
			}},
		{name: "create_project", title: "Create a project", does: changes, required: []string{"name"},
			help:  "Creates a project, which groups resources. Nothing happens when one with this name exists: the answer gives its id. Then put things in it: project: NAME in their YAML.",
			input: ofWorkspace(map[string]any{"name": textArg("Its name"), "description": textArg("One line on what it is for")}),
			run:   createProjectTool},
		{name: "get_quota", title: "Read the workspace's quota", does: reads,
			help:  "The workspace's quota (memory, CPUs, copies) and how much of it is in use. Check it before adding copies. Only an administrator of the server changes it.",
			input: ofWorkspace(map[string]any{}),
			run: func(c *mcpCaller, _ args) (string, error) {
				return c.answer("GET", c.in("quota"), nil)
			}},
		{name: "api_reference", title: "List the REST API's routes", does: reads,
			help:  "Lists capibox's REST routes (/api/v1): method, path, who may call it and what it does. For scripts and integrations; the other tools cover the usual work.",
			input: map[string]any{"filter": textArg("Optional: keep routes whose group, path or description contains this")},
			run: func(c *mcpCaller, a args) (string, error) {
				var out string
				err := c.call("GET", "/reference?"+url.Values{"format": {"markdown"}, "q": {a.text("filter")}}.Encode(), nil, &out)
				return out, err
			}},
	}
}

// dry is what a request that changes nothing has at its end.
func (a args) dry() string {
	if a.yes("dry_run") {
		return "?dryRun=1"
	}
	return ""
}

func listResources(c *mcpCaller, a args) (string, error) {
	kinds := resource.KindNames()
	if k := a.text("kind"); k != "" {
		kinds = []string{k}
	}
	q := ""
	if p := a.text("project"); p != "" {
		q = "?project=" + url.QueryEscape(p)
	}
	rows := []map[string]any{}
	for _, k := range kinds {
		var list []resource.Object
		if err := c.call("GET", c.in("infra", k)+q, nil, &list); err != nil {
			if len(kinds) > 1 {
				continue // one kind that fails to list does not hide the others
			}
			return "", err
		}
		for _, o := range list {
			rows = append(rows, resourceRow(o))
		}
	}
	return jsonText(map[string]any{"resources": rows}), nil
}

// resourceRow is a resource in a list: what it is and how it is.
func resourceRow(o resource.Object) map[string]any {
	row := map[string]any{"kind": o.Kind, "name": o.Name}
	if o.Project != "" {
		row["project"] = o.Project
	}
	if st := o.Status; st != nil {
		row["state"] = st.State
		if st.Summary != "" {
			row["summary"] = st.Summary
		}
		if st.Reason != "" {
			row["reason"], row["message"] = st.Reason, st.Message
		}
	}
	if o.Meta != nil && o.Meta.Owner != "" {
		row["owner"] = o.Meta.Owner
	}
	return row
}

func listRunning(c *mcpCaller, _ args) (string, error) {
	var list []map[string]any
	if err := c.call("GET", c.in("containers"), nil, &list); err != nil {
		return "", err
	}
	var usage struct {
		Available  bool             `json:"available"`
		Containers []map[string]any `json:"containers"`
	}
	if c.call("GET", c.in("infra", "usage"), nil, &usage) == nil && usage.Available {
		byID := map[any]map[string]any{}
		for _, u := range usage.Containers {
			byID[u["id"]] = u
		}
		for _, ct := range list {
			if u, ok := byID[ct["id"]]; ok {
				ct["cpuPercent"], ct["memoryBytes"] = u["cpuPercent"], u["memoryBytes"]
			}
		}
	}
	return jsonText(map[string]any{"running": list}), nil
}

func createProjectTool(c *mcpCaller, a args) (string, error) {
	name := a.text("name")
	var there []domain.Project
	if err := c.call("GET", c.in("projects"), nil, &there); err != nil {
		return "", err
	}
	for _, p := range there { // asked twice, an agent gets the same project
		if strings.EqualFold(p.Name, name) {
			return jsonText(map[string]any{"id": p.ID, "name": p.Name, "existed": true}), nil
		}
	}
	var p domain.Project
	if err := c.call("POST", c.in("projects"), map[string]any{"name": name, "description": a.text("description")}, &p); err != nil {
		return "", err
	}
	return jsonText(map[string]any{"id": p.ID, "name": p.Name, "created": true}), nil
}
