package ctl

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

const twoWorkspaces = `[{"id":"` + testWorkspace + `","name":"Shop","role":"owner"},{"id":"ws2","name":"Back office","role":"editor"}]`

// signedIn saves a login of the server played, in the workspace Shop, so what
// a command remembers can be read back.
func signedIn(t *testing.T) {
	t.Helper()
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPIBOX_SERVER", "")
	t.Setenv("CAPIBOX_TOKEN", "")
	t.Setenv("CAPIBOX_WORKSPACE", "")
	if _, err := Save(Settings{Server: s.Server, Token: "cbx_ok", Workspace: testWorkspace, WorkspaceName: "Shop", Context: "prod"}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaces(t *testing.T) {
	srv := play(t, map[string]string{"GET /workspaces": twoWorkspaces, "POST /workspaces": `{"id":"ws3","name":"New shop"}`,
		"GET ws":              `{"id":"` + testWorkspace + `","name":"Shop","role":"owner","contents":{"projects":1,"members":2,"infra":{"container":2,"domain":1},"manifests":1}}`,
		"GET /workspaces/ws2": `{"id":"ws2","name":"Back office","role":"editor","contents":{"projects":1,"members":1}}`})
	signedIn(t)
	if out, _, err := run(t, "workspace"); err != nil || flat(out) != "NAME ROLE ID * Shop owner "+testWorkspace+" Back office editor ws2" {
		t.Errorf("list: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "-o", "json"); err != nil || !strings.Contains(out, `"name": "Back office"`) {
		t.Errorf("list for programs: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "show"); err != nil || out != "Workspace: Shop ("+testWorkspace+")\nYour role: owner\nMembers:   2\nProjects:  1\nHolds:     2 containers, 1 domain\nKept by:   1 file of the server's manifests folder\n" {
		t.Errorf("show: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "show", "back office"); err != nil || !strings.Contains(out, "Holds:     nothing yet\n") || strings.Contains(out, "Kept by") {
		t.Errorf("show another: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "show", "-o", "yaml"); err != nil || !strings.Contains(out, "contents:\n    infra:\n        container: 2\n") {
		t.Errorf("show for programs: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "create", "New shop"); err != nil || out != "Created workspace \"New shop\" (ws3). Switch to it with: capibox use \"New shop\"\n" {
		t.Errorf("create: %v %q", err, out)
	}
	if got := srv.sent(t, "POST /workspaces"); !reflect.DeepEqual(got, map[string]any{"name": "New shop"}) {
		t.Errorf("create sent %v", got)
	}
	if _, _, err := run(t, "workspace", "show", "Garden"); err == nil || err.Error() != `no workspace named "Garden" in prod (yours: Shop, Back office)` {
		t.Errorf("one that is not there: %v", err)
	}
}

// A new name goes to the logins saved here too; leaving the workspace in use
// says how to go on.
func TestWorkspaceEditAndLeave(t *testing.T) {
	srv := play(t, map[string]string{"GET /workspaces": twoWorkspaces, "PATCH ws": `{"id":"` + testWorkspace + `","name":"Shop and bakery","role":"owner"}`,
		"POST ws/leave": `{}`, "POST /workspaces/ws2/leave": `{}`})
	signedIn(t)
	if out, _, err := run(t, "workspace", "edit", "Shop", "--name", "Shop and bakery"); err != nil || out != "The workspace Shop is now called Shop and bakery.\n" {
		t.Errorf("edit: %v %q", err, out)
	}
	if got := srv.sent(t, "PATCH ws"); !reflect.DeepEqual(got, map[string]any{"name": "Shop and bakery"}) {
		t.Errorf("edit sent %v", got)
	}
	if s, err := Load(); err != nil || s.WorkspaceName != "Shop and bakery" || s.Workspace != testWorkspace {
		t.Errorf("remembered %+v, %v", s, err)
	}
	if _, _, err := run(t, "workspace", "edit", "Shop"); err == nil || err.Error() != "nothing to change: use --name" {
		t.Errorf("nothing to change: %v", err)
	}

	srv.took()
	atTerminal(t, "n", "y", "yes")
	if _, errOut, err := run(t, "workspace", "leave", "Back office"); err == nil || !strings.Contains(errOut, "You will no longer see the workspace Back office. Leave it?") {
		t.Errorf("not confirmed: %v %q", err, errOut)
	}
	if got := srv.took(); slices.Contains(got, "POST /workspaces/ws2/leave") {
		t.Error("it left anyway")
	}
	if out, _, err := run(t, "workspace", "leave", "Back office"); err != nil || out != "You left the workspace Back office.\n" {
		t.Errorf("leave another: %v %q", err, out)
	}
	if s, _ := Load(); s.Workspace != testWorkspace {
		t.Errorf("the one in use was forgotten: %+v", s)
	}
	srv.answers["GET /workspaces"] = []string{twoWorkspaces, `[{"id":"ws2","name":"Back office","role":"editor"}]`}
	if out, _, err := run(t, "workspace", "leave", "Shop"); err != nil || out != "You left the workspace Shop.\nIt was the one in use. Choose another with: capibox use \"Back office\" (yours: Back office)\n" {
		t.Errorf("leave the one in use: %v %q", err, out)
	}
	if s, _ := Load(); s.Workspace != "" || s.WorkspaceName != "" {
		t.Errorf("still in use: %+v", s)
	}
	srv.answers["GET /workspaces"] = []string{twoWorkspaces, twoWorkspaces, "[]"} // the first tells which one --workspace is
	if out, _, err := run(t, "workspace", "leave", "Shop", "--yes", "--workspace", "Shop"); err != nil || !strings.HasSuffix(out, "You are in no workspace now. Create one with: capibox workspace create NAME\n") {
		t.Errorf("leave the last one: %v %q", err, out)
	}
	if _, _, err := run(t, "workspace", "show", "Shop"); err == nil || err.Error() != `no workspace named "Shop" in prod (yours: none)` {
		t.Errorf("in none: %v", err)
	}
}

func TestMembers(t *testing.T) {
	const ana = "u-ana"
	srv := play(t, map[string]string{"GET ws/members": `[{"userId":"u-ana","role":"editor","user":{"name":"Ana Lima","email":"ana@example.com"}},{"userId":"u-gone","role":"viewer"}]`,
		"POST ws/members": `{}`, "PATCH ws/members/" + ana: `{}`, "POST ws/owner": `{}`, "DELETE ws/members/" + ana: `{}`})
	if out, _, err := run(t, "workspace", "member"); err != nil || flat(out) != "EMAIL NAME ROLE SINCE ana@example.com Ana Lima editor - u-gone - viewer -" {
		t.Errorf("list: %v\n%s", err, out)
	}
	atTerminal(t, "y", "ana@example.com", "no", "n")
	for _, c := range []struct {
		args  []string
		asked string
		sent  map[string]any
		out   string
	}{
		{[]string{"add", "bruno@example.com", "--role", "viewer"}, "POST ws/members", map[string]any{"email": "bruno@example.com", "role": "viewer"}, "Added bruno@example.com as viewer.\n"},
		{[]string{"edit", "Ana Lima", "--role", "admin"}, "PATCH ws/members/" + ana, map[string]any{"role": "admin"}, "Ana Lima is now admin.\n"},
		{[]string{"edit", "ANA@example.com", "--role", "owner"}, "POST ws/owner", map[string]any{"userId": ana}, "ANA@example.com now owns the workspace Shop; you are an admin of it.\n"},
	} {
		out, _, err := run(t, append([]string{"workspace", "member"}, c.args...)...)
		if err != nil || out != c.out || !reflect.DeepEqual(srv.sent(t, c.asked), c.sent) {
			t.Errorf("%v: %q %v, sent %v", c.args, out, err, srv.sent(t, c.asked))
		}
	}
	if out, _, err := run(t, "workspace", "member", "delete", "ana@example.com"); err != nil || out != "Removed ana@example.com from the workspace.\n" {
		t.Errorf("delete: %v %q", err, out)
	}
	srv.took()
	for want, args := range map[string][]string{
		"nothing was deleted":   {"delete", "ana@example.com"},
		`no member "nobody"`:    {"delete", "nobody"},
		`no member "somebody"`:  {"edit", "somebody", "--role", "viewer"},
		"nothing to change: us": {"edit", "ana@example.com"},
	} {
		if _, _, err := run(t, append([]string{"workspace", "member"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, _, err := run(t, "workspace", "member", "edit", "ana@example.com", "--role", "owner"); err == nil {
		t.Error("passed on without a yes")
	}
	for _, got := range srv.took() {
		if got != "GET ws/members" {
			t.Errorf("it did %s anyway", got)
		}
	}
}

const billing = `{"id":"p1","name":"Billing","description":"Invoices","infra":3,"kinds":{"container":2,"domain":1},"updatedAt":"2026-12-01T12:00:00Z"}`

func TestProjectCommands(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/projects": "[" + billing + `,{"id":"p2","name":"Old","kinds":{}}]`, "POST ws/projects": `{"id":"p3","name":"Site"}`,
		"PATCH ws/projects/p1": `{"id":"p1","name":"Finance"}`, "DELETE ws/projects/p2": `{}`,
		"GET ws/infra/container": `[{"kind":"container","name":"api","status":{"state":"ready"}},{"kind":"container","name":"db","status":{"state":"failed","reason":"ImageError"}}]`,
		"GET ws/infra/domain":    `[{"kind":"domain","name":"shop.example.com","status":{"state":"ready"}}]`})
	if out, _, err := run(t, "workspace", "project"); err != nil || flat(out) != "NAME HAS DESCRIPTION CHANGED Billing 2 containers, 1 domain Invoices 2026-12-01 Old - - -" {
		t.Errorf("list: %v\n%s", err, out)
	}
	out, _, err := run(t, "workspace", "project", "show", "billing")
	if err != nil || !strings.HasPrefix(out, "Project:     Billing (p1)\nDescription: Invoices\nChanged:     2026-12-01\n\n") ||
		!strings.HasSuffix(flat(out), "KIND NAME STATE container api ready container db failed (ImageError) domain shop.example.com ready") {
		t.Errorf("show: %v\n%s", err, out)
	}
	if got := srv.took(); !slices.Equal(got, []string{"GET ws/projects", "GET ws/projects", "GET ws/infra/container?project=p1", "GET ws/infra/domain?project=p1"}) {
		t.Errorf("show asked %v", got)
	}
	if out, _, err := run(t, "workspace", "project", "show", "Old"); err != nil || !strings.HasSuffix(out, "\nNothing is in it yet.\n") {
		t.Errorf("show an empty one: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "project", "show", "Billing", "-o", "json"); err != nil || !strings.Contains(out, `"infra": 3`) {
		t.Errorf("show for programs: %v\n%s", err, out)
	}
	if out, _, err := run(t, "workspace", "project", "create", "Site", "--description", "The web site"); err != nil || out != "Created project \"Site\" (p3).\n" ||
		!reflect.DeepEqual(srv.sent(t, "POST ws/projects"), map[string]any{"name": "Site", "description": "The web site"}) {
		t.Errorf("create: %v %q", err, out)
	}
	if out, _, err := run(t, "workspace", "project", "edit", "Billing", "--name", "Finance", "--description", ""); err != nil || out != "Updated project \"Finance\".\n" ||
		!reflect.DeepEqual(srv.sent(t, "PATCH ws/projects/p1"), map[string]any{"name": "Finance", "description": ""}) {
		t.Errorf("edit: %v %q", err, out)
	}
	atTerminal(t, "Old")
	if out, errOut, err := run(t, "workspace", "project", "delete", "old"); err != nil || out != "Deleted project \"Old\".\n" || !strings.Contains(errOut, `This deletes project "Old" for good.`) {
		t.Errorf("delete: %v %q %q", err, out, errOut)
	}
	for want, args := range map[string][]string{
		"nothing to change: use --name or --description":  {"edit", "Billing"},
		`no project named "Nope" (projects: Billing, Old`: {"show", "Nope"},
		"nothing was deleted":                             {"delete", "Old"},
	} {
		if _, _, err := run(t, append([]string{"workspace", "project"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	srv.answers["DELETE ws/projects/p2"] = []string{refusing(409, "Old still has 1 container")}
	if _, _, err := run(t, "workspace", "project", "delete", "Old", "--yes"); err == nil || err.Error() != "Old still has 1 container" {
		t.Errorf("one that is not empty: %v", err)
	}
	srv.answers["GET ws/projects"] = []string{"[]"}
	if _, _, err := run(t, "workspace", "project", "show", "Nope"); err == nil || err.Error() != `no project named "Nope": the workspace has none` {
		t.Errorf("no projects: %v", err)
	}
}

func TestQuota(t *testing.T) {
	const now = `{"quota":{"cpus":4,"memoryMb":4096},"used":{"cpus":1.5,"memoryMb":1024,"replicas":3},"unlimited":["container/api","job/backup"]}`
	srv := play(t, map[string]string{"GET ws/quota": now, "PUT ws/quota": `{"quota":{"replicas":10},"used":{"replicas":3}}`})
	if out, _, err := run(t, "workspace", "quota"); err != nil || flat(out) != "RESOURCE IN USE CPUs 1.5 of 4 memory 1024 MB of 4096 MB copies 3 (no cap) Not counted until they get a limit: container/api, job/backup" {
		t.Errorf("%v\n%s", err, out)
	}
	for args, want := range map[string]map[string]any{
		"--copies 10":            {"cpus": 4.0, "memoryMb": 4096.0, "replicas": 10.0},
		"--memory 0 --cpus 2":    {"cpus": 2.0, "memoryMb": 0.0, "replicas": 0.0},
		"--clear":                {},
		"--clear --memory 2048 ": {"memoryMb": 2048.0},
	} {
		out, _, err := run(t, append([]string{"workspace", "quota"}, strings.Fields(args)...)...)
		if got := srv.sent(t, "PUT ws/quota"); err != nil || !reflect.DeepEqual(got, want) || !strings.Contains(flat(out), "CPUs 0 (no cap) memory 0 MB (no cap) copies 3 of 10") {
			t.Errorf("quota %s sent %v, %v\n%s", args, got, err, out)
		}
	}
	srv.answers["PUT ws/quota"] = []string{refusing(403, "only an administrator of the server sets quotas")}
	if _, _, err := run(t, "workspace", "quota", "--clear"); err == nil || !strings.Contains(err.Error(), "only an administrator of the server sets quotas") {
		t.Errorf("not allowed: %v", err)
	}
}

func TestAudit(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/projects": "[" + billing + "]", "GET ws/audit": `[{"createdAt":"2026-12-01T12:00:00Z","userName":"Ana Lima","via":"cli","action":"infra.container.create","target":"r1","targetName":"api"},{"createdAt":"2026-12-01T12:00:00Z","actor":"system","action":"infra.job.run","target":"j1"}]` + "\nWHEN,WHO\n",
		"GET /audit": `[{"createdAt":"2026-12-01T12:00:00Z","userName":"Ana Lima","action":"auth.login","ip":"203.0.113.7"}]`})
	out, _, err := run(t, "workspace", "audit", "--project", "Billing", "--action", "infra.", "--actor", "user", "--limit", "5")
	if err != nil || !strings.Contains(flat(out), "WHEN WHO VIA ACTION TARGET") || !strings.Contains(flat(out), "Ana Lima cli infra.container.create api") || !strings.Contains(flat(out), "system - infra.job.run j1") {
		t.Errorf("%v\n%s", err, out)
	}
	if got := srv.took(); !slices.Equal(got, []string{"GET ws/projects", "GET ws/audit?action=infra.&actor=user&limit=5&projectId=p1"}) {
		t.Errorf("asked %v", got)
	}
	if out, _, err := run(t, "workspace", "audit", "-o", "csv"); err != nil || out != "WHEN,WHO" {
		t.Errorf("csv: %v %q", err, out)
	}
	if out, _, err := run(t, "admin", "audit"); err != nil || !strings.HasSuffix(flat(out), "Ana Lima - auth.login - 203.0.113.7") {
		t.Errorf("the server's: %v\n%s", err, out)
	}
	if got := srv.took(); !slices.Equal(got, []string{"GET ws/audit?format=csv", "GET /audit?limit=50"}) {
		t.Errorf("asked %v", got)
	}
	if _, _, err := run(t, "workspace", "audit", "--project", "Nope"); err == nil || !strings.Contains(err.Error(), `no project named "Nope"`) {
		t.Errorf("another project: %v", err)
	}
}
