package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/orchestrator"
)

// tenant is a workspace with one object of each kind, by the name of the
// path parameter that carries it in the reference.
type tenant struct {
	ws, token string
	ids       map[string]string // "/projects/{pid}" → id
	secret    string            // a word every object holds
}

func (f *fixture) tenant(t *testing.T, name string, u *domain.User) *tenant {
	t.Helper()
	ctx := t.Context()
	if err := f.st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	ws, err := f.st.CreateWorkspace(ctx, name, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	x := &tenant{ws: ws.ID, token: f.key(t, u.ID, name), ids: map[string]string{"/members/{userId}": u.ID}, secret: name}
	code, b := x.call(t, f.server, "POST", "/projects", map[string]any{"name": name + " project"})
	var project domain.Project
	if err := json.Unmarshal(b, &project); err != nil || code >= 300 || project.ID == "" {
		t.Fatalf("project: %d %s", code, b)
	}
	x.ids["/projects/{pid}"] = project.ID
	// Infrastructure goes by name, unique within its workspace.
	for _, kind := range []string{"secret", "config", "volume", "network", "registry", "container", "domain"} {
		spec := map[string]map[string]any{
			"secret": {"data": map[string]any{"k": name}}, "config": {"data": map[string]any{"k": name}},
			"registry":  {"server": name + ".example.com", "username": "ana", "password": "made-up"},
			"container": {"image": "example.com/app:1", "port": 80, "stopped": true},
			"domain":    {"to": name + "-container"},
		}[kind]
		if spec == nil {
			spec = map[string]any{}
		}
		if code, b := x.call(t, f.server, "POST", "/infra/"+kind, map[string]any{"name": objectName(name, kind), "spec": spec}); code >= 300 {
			t.Fatalf("%s: %d %s", kind, code, b)
		}
	}
	x.ids["/volumes/{vol}"] = name + "-volume"
	return x
}

// objectName is the name of a tenant's resource of a kind.
func objectName(tenant, kind string) string {
	if kind == "domain" {
		return tenant + ".localhost"
	}
	return tenant + "-" + kind
}

// call asks for a path of the tenant's own workspace.
func (x *tenant) call(t *testing.T, server, method, path string, body any) (int, []byte) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(method, server+"/api/v1/workspaces/"+x.ws+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+x.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b
}

// sweepBodies are what a route needs to get as far as looking the object up.
var sweepBodies = map[string]map[string]any{
	"PATCH /members/{userId}":    {"role": "viewer"},
	"PATCH /infra/{kind}/{name}": {"spec": map[string]any{}},
}

// Each object of a workspace, asked for by someone who owns another one,
// under their own workspace: it does not exist there. Every documented route
// that names an object takes part, so a new one does too.
func TestObjectsStayInTheirWorkspace(t *testing.T) {
	f := restServer(t).fixture
	f.api.Infra.Engine = restVolumes{folderVolumes{dir: t.TempDir()}}
	f.api.Infra.Orch = orchestrator.New(f.st, nil, f.api.Log)
	theirs := f.tenant(t, "theirs", &domain.User{Email: "ana@example.com", Name: "Ana"})
	mine := f.tenant(t, "mine", &domain.User{Email: "bia@example.com", Name: "Bia"})
	// What runs needs an engine: TestContainersRESTAndMCP has it.
	elsewhere := []string{"/containers/", "/infra/{kind}/actions/"}
	before := snapshot(t, f, theirs)
	asked := 0
	for _, e := range reference {
		path, ok := strings.CutPrefix(e.Path, "/workspaces/{ws}")
		if !ok || !strings.Contains(path, "{") || path == "/infra/{kind}" {
			continue
		}
		skip := false
		for _, p := range elsewhere {
			skip = skip || strings.HasPrefix(path, p)
		}
		if skip {
			continue
		}
		var tries []string
		if strings.HasPrefix(path, "/infra/{kind}/") {
			for kind, action := range map[string]string{"secret": "events", "config": "events", "volume": "files", "network": "events", "registry": "events", "domain": "check", "container": "restart"} {
				// Only containers have what runs inside.
				if inside := path[strings.LastIndex(path, "/"):]; (inside == "/logs" || inside == "/exec" || inside == "/shell" || inside == "/port-forward") && kind != "container" {
					continue
				}
				if action == "events" && strings.Contains(path, "{action}") {
					continue // these have no action of their own
				}
				tries = append(tries, strings.NewReplacer("{kind}", kind, "{name}", objectName("theirs", kind), "{action}", action).Replace(path))
			}
		} else {
			params := pathParam.FindAllString(path, -1)
			// Theirs all the way; then, for an object inside another, theirs
			// inside mine.
			for from := range params {
				p, ok := path, true
				for i, param := range params {
					at := strings.Index(path, param)
					seg := path[strings.LastIndex(path[:at-1], "/"):at] + param
					who := theirs
					if i < from {
						who = mine
					}
					id := who.ids[seg]
					if id == "" {
						t.Errorf("%s %s: make one %s in tenant() and give its id", e.Method, e.Path, seg)
						ok = false
					}
					p = strings.Replace(p, seg, strings.TrimSuffix(seg, param)+url.PathEscape(id), 1)
				}
				if ok {
					tries = append(tries, p)
				}
			}
		}
		for _, p := range tries {
			asked++
			body := sweepBodies[e.Method+" "+path]
			if body == nil {
				body = map[string]any{}
			}
			// What a request to a file or a port needs besides its body.
			code, b := mine.call(t, f.server, e.Method, p+"?path=x&port=80", body)
			if code != http.StatusNotFound {
				t.Errorf("%s %s answered %d %.200s, want 404", e.Method, p, code, b)
			}
		}
	}
	if asked < 30 {
		t.Errorf("only %d requests: the reference changed shape", asked)
	}
	if after := snapshot(t, f, theirs); after != before {
		t.Errorf("the other workspace changed:\n%s\n%s", before, after)
	}
}

// snapshot is what a workspace's lists show.
func snapshot(t *testing.T, f *fixture, x *tenant) string {
	t.Helper()
	var all strings.Builder
	for _, p := range []string{"/projects", "/members", "/infra/secret", "/infra/config", "/infra/volume", "/infra/network", "/infra/registry", "/infra/domain", "/infra/container"} {
		code, b := x.call(t, f.server, "GET", p, nil)
		if code != http.StatusOK || !strings.Contains(string(b), x.secret) && p != "/members" {
			t.Fatalf("GET %s: %d %s", p, code, b)
		}
		all.Write(b)
	}
	return all.String()
}

// An object of another workspace is not accepted as part of one's own.
func TestReferencesStayInTheirWorkspace(t *testing.T) {
	f := restServer(t).fixture
	f.api.Infra.Engine = restVolumes{folderVolumes{dir: t.TempDir()}}
	f.api.Infra.Orch = orchestrator.New(f.st, nil, f.api.Log)
	f.tenant(t, "theirs", &domain.User{Email: "ana@example.com", Name: "Ana"})
	mine := f.tenant(t, "mine", &domain.User{Email: "bia@example.com", Name: "Bia"})
	for kind, spec := range map[string]map[string]any{
		"domain":   {"to": "theirs-container"},
		"config":   {"project": "theirs project", "data": map[string]any{"a": "1"}},
		"firewall": {"domains": []any{"theirs.localhost"}, "deny": []any{"192.0.2.7"}},
	} {
		if code, b := mine.call(t, f.server, "POST", "/infra/"+kind, map[string]any{"name": map[string]string{"domain": "x.localhost"}[kind] + kind, "spec": spec, "project": spec["project"]}); code < 400 || code >= 500 {
			t.Errorf("%s %v answered %d %.200s", kind, spec, code, b)
		}
	}
	for what, spec := range map[string]map[string]any{
		"secret":   {"env": map[string]any{"PASSWORD": map[string]any{"secret": "theirs-secret", "key": "k"}}},
		"config":   {"envFrom": []any{map[string]any{"config": "theirs-config"}}},
		"volume":   {"volumes": []any{map[string]any{"volume": "theirs-volume", "path": "/data"}}},
		"network":  {"networks": []any{"theirs-network"}},
		"registry": {"registry": "theirs-registry"},
	} {
		spec["image"], spec["stopped"] = "example.com/app:1", true
		if code, b := mine.call(t, f.server, "POST", "/infra/container", map[string]any{"name": "uses-" + what, "spec": spec}); code < 400 || code >= 500 {
			t.Errorf("a container with their %s answered %d %.300s", what, code, b)
		}
	}
}
