package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/kit/auth"
)

// What an agent changes over /api/v1/mcp is told apart from what a person changes: in
// the log of the workspace, and in that of the project where it was done.
func TestTheActivityTellsAgentsApart(t *testing.T) {
	s := restServer(t)
	s.api.MCP = true
	var shop domain.Project
	code, body := s.restDo(t, "POST", "/projects", s.editor, `{"name":"Shop"}`)
	restWant(t, code, body, 201)
	if err := json.Unmarshal([]byte(body), &shop); err != nil {
		t.Fatal(err)
	}
	code, body = s.restDo(t, "POST", "/infra/config", s.editor, `{"name":"by-hand","project":"Shop","data":{"A":"1"}}`)
	restWant(t, code, body, 200, "created")

	token, shown, hash, err := auth.NewKey(domain.KeyPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.CreateAPIKey(context.Background(), s.editorUser.ID, "agent", shown, hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	call := func(tool string, args map[string]any) {
		t.Helper()
		msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		req, _ := http.NewRequest("POST", s.server+"/api/v1/mcp", strings.NewReader(string(msg)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			Result *struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Result == nil || out.Result.IsError {
			t.Fatalf("%s: %d %+v %v", tool, res.StatusCode, out, err)
		}
	}
	call("create_resource", map[string]any{"yaml": "kind: config\nname: by-agent\nproject: Shop\ndata: {A: \"1\"}\n"})
	call("create_resource", map[string]any{"yaml": "kind: config\nname: elsewhere\ndata: {A: \"1\"}\n"})

	const byHand, byAgent, elsewhere = "user ui infra.config.created by-hand", "agent mcp infra.config.created by-agent", "agent mcp infra.config.created elsewhere"
	for path, want := range map[string][]string{
		"/audit?action=infra.":                              {elsewhere, byAgent, byHand},
		"/audit?actor=agent":                                {elsewhere, byAgent},
		"/audit?actor=agent&action=job.":                    {},
		"/projects/" + shop.ID + "/activity?action=infra.":  {byAgent, byHand},
		"/projects/" + shop.ID + "/activity?actor=agent":    {byAgent},
		"/projects/" + shop.ID + "/activity?actor=somebody": {},
	} {
		code, body := s.restDo(t, "GET", path, s.admin, "")
		restWant(t, code, body, 200)
		var list []domain.AuditEvent
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, e := range list {
			got = append(got, strings.Join([]string{e.Actor, strings.Replace(e.Via, "api-key", "ui", 1), e.Action, e.TargetName}, " "))
			if e.UserName != s.editorUser.Name {
				t.Errorf("%s: %s by %q, want the person whose key it was", path, e.TargetName, e.UserName)
			}
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", path, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	// The file has the same as the list.
	if _, body := s.restDo(t, "GET", "/projects/"+shop.ID+"/activity?actor=agent&format=csv", s.viewer, ""); !strings.Contains(body, ",by-agent,") || strings.Contains(body, "by-hand") {
		t.Errorf("the CSV:\n%s", body)
	}
}
