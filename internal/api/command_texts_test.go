package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// The addresses outside /api/v1 are found like any route, in full, and stay
// apart in JSON: their paths do not follow the base.
func TestAPICommandFindsOutsideAddresses(t *testing.T) {
	newServer(t)
	has(t, cliOK(t, "api"), "Outside /api/v1")
	out := cliOK(t, "api", "oauth")
	has(t, out, "OUTSIDE /API/V1", "/oauth/register", "/oauth/token")
	has(t, cliOK(t, "api", "/mcp"), "MCP for external agents")
	var ref struct {
		Endpoints []struct{ Path, Group string } `json:"endpoints"`
		Outside   []struct{ Path, Group string } `json:"outside"`
	}
	if err := json.Unmarshal([]byte(cliOK(t, "api", "oauth", "-o", "json")), &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref.Outside) < 2 {
		t.Errorf("outside: %+v", ref.Outside)
	}
	for _, e := range ref.Endpoints {
		if e.Path == "/oauth/register" || e.Path == "/oauth/token" {
			t.Errorf("%s is given as a route under the base", e.Path)
		}
	}
	has(t, cliOK(t, "api", "/domains"), "Who: administrators of the server")
}

// --copies caps the copies of containers; a limit that is not named stays.
func TestQuotaOfCopies(t *testing.T) {
	newServer(t)
	has(t, cliOK(t, "workspace", "quota", "--copies", "4"), "copies", "0 of 4")
	has(t, cliOK(t, "workspace", "quota", "--copies", "6"), "0 of 6")
	has(t, cliOK(t, "workspace", "quota", "--cpus", "2"), "0 of 6", "0 of 2")
	if out := cliOK(t, "workspace", "quota", "--clear"); strings.Contains(out, "of 6") {
		t.Errorf("cleared: %s", out)
	}
}
