package ctl

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	meInShop = `{"user":{"name":"Ana Lima","email":"ana@example.com"},"workspaces":[{"id":"` + testWorkspace + `","name":"Shop","role":"editor"}]}`
	someFail = `{"kinds":{"container":{"total":5,"ok":2,"busy":1,"bad":1,"off":1},"job":{"total":1,"bad":1},"domain":{"total":0}},"containers":{"total":4,"ok":3},
		"failed":[{"kind":"container","name":"api","reason":"ImageError","message":"there is no image api:2"},{"kind":"job","name":"nightly report","reason":"LastRunFailed"},{"kind":"build","name":"site"}]}`
	allWell = `{"kinds":{"container":{"total":1,"ok":1}},"containers":{"total":1,"ok":1},"failed":[]}`
	nothing = `{"kinds":{},"containers":{},"failed":[]}`
)

// oneLine is an answer of the played server, which gives one per line.
func oneLine(answer string) string { return strings.ReplaceAll(answer, "\n", " ") }

// status says where one is, how much there is of each kind and how it does,
// and what does not work, with the command that shows more.
func TestStatus(t *testing.T) {
	old := Version
	Version = "v0.2.0"
	defer func() { Version = old }()
	srv := play(t, map[string]string{"GET /auth/me": meInShop, "GET ws/infra/summary": oneLine(someFail)})
	srv.version = "v0.2.0"
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, err := run(t, "status")
	want := `Server:    ` + s.Context + ` (` + s.Server + `), chosen by the environment of this terminal
Version:   v0.2.0
Workspace: Shop (your role: editor)

KIND       TOTAL  OK  BUSY  FAILED  IDLE
container  5      2   1     1       1
job        1      -   -     1       -

Running now: 3 containers (to see them: capibox running)

Not working (3):
  container/api: there is no image api:2
      capibox container show api
  job/nightly report: LastRunFailed
      capibox job logs "nightly report"
  build/site: it does not say why
      capibox build logs site
`
	if err != nil || out != want || errOut != "" {
		t.Errorf("%v %q\n%s\nwant:\n%s", err, errOut, out, want)
	}
	// Each command it names is one.
	root := wholeTree()
	for _, l := range lines(out) {
		if _, typed, ok := strings.Cut(l, "      capibox "); ok {
			if c, _, err := root.Find(shellWords(typed)); err != nil || c.Parent() == root {
				t.Errorf("capibox %s is not a command: %v", typed, err)
			}
		}
	}

	srv.version = "v0.3.0"
	srv.answers["GET ws/infra/summary"] = []string{allWell}
	if out, errOut, err := run(t, "status"); err != nil || errOut != "" || !strings.HasSuffix(out, "\nEverything works.\n") ||
		!strings.Contains(out, "Version:   v0.3.0; this command is v0.2.0 (update it with: capibox local update)\n") || !strings.Contains(out, "Running now: 1 container (") {
		t.Errorf("all well: %v %q\n%s", err, errOut, out)
	}
	srv.version = "v0.1.0" // nothing to do here about a server that is older
	if out, _, _ := run(t, "status"); !strings.Contains(out, "Version:   v0.1.0; this command is v0.2.0\n") {
		t.Errorf("an older server:\n%s", out)
	}
	srv.answers["GET ws/infra/summary"] = []string{`{"kinds":{"container":{"total":3,"ok":1,"busy":2}},"containers":{"total":3,"ok":1},"failed":[]}`}
	if out, _, _ := run(t, "status"); !strings.HasSuffix(out, "\nNothing failed; 2 are still starting or changing.\n") {
		t.Errorf("two that start:\n%s", out)
	}
	// Nothing runs: with nothing at all, and with what every workspace has.
	for _, empty := range []string{nothing, `{"kinds":{"network":{"total":1,"off":1}},"failed":[]}`} {
		srv.answers["GET ws/infra/summary"] = []string{empty}
		if out, _, err := run(t, "status"); err != nil || !strings.Contains(out, "\n\nNothing runs here yet. A first container: capibox container create site --image ") || strings.Contains(out, "Everything works") || strings.Contains(out, "\n\n\n") {
			t.Errorf("a new workspace: %v\n%s", err, out)
		}
	}
	srv.answers["GET ws/infra/summary"] = []string{`{"kinds":{"secret":{"total":1,"ok":1}},"unavailable":["container","job"],"failed":[]}`}
	if out, _, err := run(t, "status"); err != nil || !strings.Contains(out, "This server cannot run containers now, so it says nothing about: container, job\n") {
		t.Errorf("without an engine: %v\n%s", err, out)
	}
	if _, _, err := run(t, "status", "container"); err == nil {
		t.Error("status takes no word")
	}
}

// Of one project, or of what is in none.
func TestStatusOfAProject(t *testing.T) {
	srv := play(t, map[string]string{"GET /auth/me": meInShop, "GET ws/infra/summary": strings.Join([]string{allWell, nothing}, "\n")})
	out, _, err := run(t, "status", "--project", "Site & Shop")
	if err != nil || !strings.Contains(out, "Running now in the whole workspace: 1 container") {
		t.Errorf("%v\n%s", err, out)
	}
	if got := srv.took(); got[len(got)-1] != "GET ws/infra/summary?project=Site+%26+Shop" {
		t.Errorf("asked %v", got)
	}
	for project, want := range map[string]string{"Site": "\nNothing in the project Site yet.\n", "none": "\nNothing outside the projects.\n"} {
		if out, _, err := run(t, "status", "--project", project); err != nil || !strings.Contains(out, want) {
			t.Errorf("--project %s: %v\n%s", project, err, out)
		}
	}
}

// For programs: the server, the workspace and the counts, once each.
func TestStatusForPrograms(t *testing.T) {
	srv := play(t, map[string]string{"GET /auth/me": strings.Replace(meInShop, `"email"`, `"isAdmin":true,"email"`, 1), "GET ws/infra/summary": oneLine(someFail),
		"GET /update": `{"current":"v0.2.0","available":true,"latest":{"version":"v0.4.0"}}`})
	srv.version = "v0.2.0"
	out, errOut, err := run(t, "status", "-o", "json")
	var got struct {
		Server struct {
			Address         string `json:"server"`
			Account, Latest string
			Reachable       bool
			Workspaces      []any
		}
		Workspace struct{ Name, Role string }
		CLI       struct{ Version string }
		Kinds     map[string]map[string]int
		Failed    []map[string]string
	}
	if err != nil || errOut != "" || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("%v %q\n%s", err, errOut, out)
	}
	if !got.Server.Reachable || got.Server.Account != "ana@example.com" || got.Server.Latest != "v0.4.0" || len(got.Server.Workspaces) != 0 || got.Workspace.Name != "Shop" ||
		got.CLI.Version != Version || got.Kinds["container"]["bad"] != 1 || len(got.Failed) != 3 {
		t.Errorf("%+v\n%s", got, out)
	}
	if out, _, err := run(t, "status", "-o", "yaml"); err != nil || !strings.Contains(out, "workspace:\n") || !strings.Contains(out, "kinds:\n") {
		t.Errorf("yaml: %v\n%s", err, out)
	}
	if out, _, _ := run(t, "status"); !strings.Contains(out, "v0.4.0 is out (capibox admin update)") {
		t.Errorf("a release that is out:\n%s", out)
	}
	if _, _, err := run(t, "status", "-o", "xml"); err == nil || !strings.Contains(err.Error(), `unknown output "xml"`) {
		t.Errorf("-o xml: %v", err)
	}
}

// When the server does not answer, or not as it should, status still says
// which one is in use, and fails.
func TestStatusOfAServerThatDoesNotAnswer(t *testing.T) {
	scratch(t)
	if _, err := Save(Settings{Server: "http://127.0.0.1:1", Token: "cbx_ok", Workspace: "w", Context: "prod"}); err != nil {
		t.Fatal(err)
	}
	out, _, err := run(t, "status")
	if out != "Server:    prod (http://127.0.0.1:1)\n" || err == nil || !strings.Contains(err.Error(), "cannot reach http://127.0.0.1:1") {
		t.Errorf("%v\n%s", err, out)
	}
	out, _, err = run(t, "status", "-o", "json")
	var got struct {
		Server struct {
			Name, Error string
			Reachable   bool
		}
		Kinds any
	}
	if err == nil || json.Unmarshal([]byte(out), &got) != nil || got.Server.Name != "prod" || got.Server.Error != "unreachable" || got.Server.Reachable || got.Kinds != nil {
		t.Errorf("json: %v\n%s", err, out)
	}
	for name, c := range map[string]struct {
		me, summary, workspace string
		out, err               string
	}{
		"the key is refused":      {me: refusing(401, "x"), out: "Server:    ", err: "run capibox login again"},
		"its answer is a failure": {me: meInShop, summary: refusing(500, "the database is locked"), out: "Workspace: Shop (your role: editor)\n", err: "the database is locked"},
		"no workspace":            {me: `{"user":{"name":"Ana Lima"}}`, workspace: "-", out: "Workspace: none yet: capibox workspace create NAME\n"},
		"several workspaces": {me: `{"user":{},"workspaces":[{"id":"a","name":"Shop"},{"id":"b","name":"Bakery"}]}`, workspace: "-",
			out: "Workspace: none chosen: capibox use NAME (yours: Shop, Bakery)\n"},
		"a workspace that is not there": {me: meInShop, workspace: "Garden", out: "Workspace: none chosen", err: `no workspace named "Garden" in `},
		"paused":                        {me: strings.Replace(meInShop, "{", `{"paused":true,`, 1), summary: allWell, out: "Paused:    it starts nothing by itself"},
	} {
		answers := map[string]string{"GET /auth/me": c.me}
		if c.summary != "" {
			answers["GET ws/infra/summary"] = c.summary
		}
		play(t, answers)
		if c.workspace != "" {
			t.Setenv("CAPIBOX_WORKSPACE", strings.Trim(c.workspace, "-"))
		}
		out, _, err := run(t, "status")
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) || !strings.Contains(out, c.out) {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
	scratch(t)
	if _, _, err := run(t, "status"); err == nil || !strings.Contains(err.Error(), "not logged in: run capibox login URL") {
		t.Errorf("nobody signed in: %v", err)
	}
}
