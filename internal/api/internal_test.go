package api

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
)

// The manifests folder applies files through the API in the process: it acts
// as the given person, without a token, and the activity log names it.
func TestInProcess(t *testing.T) {
	f := newServer(t)
	as := f.api.InProcess(f.admin, "manifests")
	ask := func(method, path, body string) (int, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, "http://capibox/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer someone-else")
		res, err := as.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	menu := `{"objects":[{"kind":"config","name":"menu","spec":{"data":{"COFFEE":"3"}}}]}`
	apply := "/workspaces/" + f.ws + "/infra/apply"
	if code, body := ask("POST", apply, menu); code != http.StatusOK || !strings.Contains(body, `"created"`) {
		t.Fatalf("apply: %d %s", code, body)
	}
	if code, body := ask("POST", apply, menu); code != http.StatusOK || !strings.Contains(body, `"unchanged"`) {
		t.Fatalf("again: %d %s", code, body)
	}
	evs, err := f.st.ListAudit(t.Context(), domain.AuditQuery{WorkspaceID: f.ws, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range evs {
		found = found || ev.Via == "manifests" && ev.UserID == f.admin.ID
	}
	if !found {
		t.Fatalf("not in the log as manifests: %+v", evs)
	}
	// Routes that need a person signed in stay closed to it.
	if code, body := ask("POST", "/api-keys", `{"name":"x"}`); code < 400 {
		t.Fatalf("a request made here got an API key: %d %s", code, body)
	}
}
