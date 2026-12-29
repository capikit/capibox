package api

import (
	"encoding/json"
	"testing"

	"github.com/capikit/capibox/internal/routing"
)

// A domain says the address it opens at, to the API and to the command; and
// nothing while its certificate is still to come.
func TestADomainSaysItsAddress(t *testing.T) {
	f := cliInfraServer(t, false)
	s := &restSetup{fixture: f, admin: f.key(t, f.admin.ID, "admin")}
	capiOK(t, "container", "create", "shop", "--image", "example.com/shop:1", "--port", "80", "--stopped")
	capiOK(t, "domain", "create", "shop.localhost", "--to", "shop")
	capiOK(t, "domain", "create", "example.com", "--to", "/menu=shop", "--to", "/menu/today=shop", "--tls", "off")
	capiOK(t, "domain", "create", "*.example.com", "--to", "shop")
	capiOK(t, "domain", "create", "later.example.com")
	capiOK(t, "domain", "create", "www.example.org", "--redirect", "example.com")

	said := func() map[string]string {
		t.Helper()
		code, body := s.restDo(t, "GET", "/infra/domains", s.admin, "")
		restWant(t, code, body, 200)
		var list []struct {
			Name   string `json:"name"`
			Status struct {
				Details struct {
					URL *string `json:"url"`
				} `json:"details"`
			} `json:"status"`
		}
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, d := range list {
			out[d.Name] = "(nothing)"
			if d.Status.Details.URL != nil {
				out[d.Name] = *d.Status.Details.URL
			}
		}
		return out
	}
	const nothing = "(nothing)"
	for name, c := range map[string]struct {
		tls  routing.TLSOptions
		want map[string]string
	}{
		"capibox's own port": {routing.TLSOptions{OwnPort: "7171"}, map[string]string{
			"shop.localhost": "http://shop.localhost:7171", "example.com": "http://example.com:7171/menu", "www.example.org": "http://www.example.org:7171"}},
		"public ports, with automatic HTTPS": {routing.TLSOptions{HTTPPort: "80", HTTPS: true, HTTPSPort: "443", ACME: routing.NewCerts(routing.ACMEConfig{})}, map[string]string{
			"shop.localhost": "http://shop.localhost", "example.com": "http://example.com/menu", "www.example.org": nothing}},
		"nowhere": {routing.TLSOptions{}, map[string]string{"shop.localhost": nothing, "example.com": nothing, "www.example.org": nothing}},
	} {
		f.api.Infra.Routes.SetTLS(c.tls)
		got := said()
		c.want["*.example.com"], c.want["later.example.com"] = nothing, nothing
		for domain, want := range c.want {
			if got[domain] != want {
				t.Errorf("%s: %s opens at %q, want %q", name, domain, got[domain], want)
			}
		}
	}

	f.api.Infra.Routes.SetTLS(routing.TLSOptions{OwnPort: "7171"})
	cliHas(t, capiOK(t, "domain", "list"), "OPENS AT", "http://shop.localhost:7171")
	cliHas(t, capiOK(t, "domain", "show", "shop.localhost"), "opens at http://shop.localhost:7171")
	cliHas(t, capiOK(t, "container", "show", "shop"), "opens at http://shop.localhost:7171")
}
