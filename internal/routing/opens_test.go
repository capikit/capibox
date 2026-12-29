package routing

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/caddyserver/certmagic"

	"github.com/capikit/capibox/internal/domain"
)

// notReady is the DNS certificate before it is there.
type notReady struct{ fakePrivate }

func (notReady) Ready() bool                   { return false }
func (notReady) CertStatus() domain.CertStatus { return domain.CertStatus{State: "pending"} }

// A domain says the address people really open it at: over what the server
// answers there, and nothing while nobody can open it.
func TestOpens(t *testing.T) {
	acme := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	own := selfSigned(t, "shop.example.com", "local.localhost")
	at := func(host, path, tls string) domain.Route {
		return domain.Route{Name: host + path, Host: host, Path: path, Service: "shop", Port: 80, TLS: tls}
	}
	shop, blog, plain := at("shop.example.com", "/", domain.TLSAuto), at("blog.example.com", "/", ""), at("shop.example.com", "/", domain.TLSOff)
	here := at("shop.localhost", "/", domain.TLSAuto)
	dns := at("shop.home.duckdns.org", "/", domain.TLSAuto)
	both := func(o TLSOptions) TLSOptions {
		o.HTTPS, o.HTTPSPort, o.HTTPPort = true, "443", "80"
		return o
	}
	for name, c := range map[string]struct {
		route domain.Route
		tls   TLSOptions
		want  string
	}{
		"with a certificate":                  {shop, both(TLSOptions{Manual: own}), "https://shop.example.com"},
		"HTTPS on another port":               {shop, TLSOptions{HTTPS: true, HTTPSPort: "8443", Manual: own}, "https://shop.example.com:8443"},
		"the certificate is still to come":    {shop, both(TLSOptions{ACME: acme}), ""},
		"HTTPS turned off for it":             {plain, both(TLSOptions{ACME: acme}), "http://shop.example.com"},
		"automatic HTTPS is not set up":       {blog, both(TLSOptions{Manual: own}), "http://blog.example.com"},
		"HTTP only, on another port":          {shop, TLSOptions{HTTPPort: "8080"}, "http://shop.example.com:8080"},
		"HTTP is off and it has no HTTPS":     {plain, TLSOptions{HTTPS: true, HTTPSPort: "443"}, ""},
		"its own certificate does not fit":    {at("blog.example.com", "/", domain.TLSManual), both(TLSOptions{Manual: own}), ""},
		"capibox's own port":                  {shop, TLSOptions{OwnPort: "7171"}, "http://shop.example.com:7171"},
		"capibox's own port, over HTTPS":      {blog, TLSOptions{OwnPort: "7171", OwnHTTPS: true, Manual: own}, "https://blog.example.com:7171"},
		"public ports before its own":         {shop, TLSOptions{HTTPPort: "80", OwnPort: "7171"}, "http://shop.example.com"},
		"its own port beside HTTPS alone":     {plain, TLSOptions{HTTPS: true, HTTPSPort: "443", OwnPort: "7171"}, "http://shop.example.com:7171"},
		"domains do not answer anywhere":      {shop, TLSOptions{}, ""},
		"a certificate through DNS":           {dns, both(TLSOptions{Private: fakePrivate{}}), "https://shop.home.duckdns.org"},
		"the same, with no public port":       {dns, TLSOptions{Private: fakePrivate{}, OwnPort: "7171"}, "https://shop.home.duckdns.org:7171"},
		"the same, not there yet":             {dns, both(TLSOptions{Private: notReady{}}), ""},
		"a name of this machine":              {here, both(TLSOptions{ACME: acme}), "http://shop.localhost"},
		"a name of this machine, on own port": {here, TLSOptions{OwnPort: "7171"}, "http://shop.localhost:7171"},
		"one with a certificate all the same": {at("local.localhost", "/", ""), both(TLSOptions{Manual: own}), "https://local.localhost"},
		"every name under a domain":           {at("*.example.com", "/", ""), both(TLSOptions{Manual: own}), ""},
		"only a path of a domain":             {at("shop.example.com", "/menu/", ""), both(TLSOptions{Manual: own}), "https://shop.example.com/menu"},
		"a path that is not plain letters":    {at("shop.example.com", "/cardápio", ""), TLSOptions{HTTPPort: "80"}, "http://shop.example.com/card%C3%A1pio"},
		"a published port has no address":     {domain.Route{Protocol: domain.ProtocolTCP, ListenPort: 30001, Service: "db", Port: 5432}, both(TLSOptions{Manual: own}), ""},
	} {
		r := New(routes{c.route}, NoServices{}, quietLog())
		r.SetTLS(c.tls)
		if err := r.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := r.Opens(c.route); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// What Opens says is what the public HTTP listener does: a name with no
// certificate to show is answered there, not sent to HTTPS.
func TestPublicHTTPKeepsWhatHasNoCertificate(t *testing.T) {
	acme := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	r := New(routes{
		{Name: "a", Host: "blog.example.com", Path: "/", Service: "web", Port: 80, TLS: domain.TLSAuto},
		{Name: "b", Host: "shop.example.com", Path: "/", Service: "web", Port: 80, TLS: domain.TLSAuto},
		{Name: "c", Host: "corp.example.com", Path: "/", Service: "web", Port: 80, TLS: domain.TLSManual},
		{Name: "d", Host: "shop.localhost", Path: "/", Service: "web", Port: 80, TLS: domain.TLSAuto},
	}, NoServices{}, quietLog())
	if err := r.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	own := selfSigned(t, "shop.example.com")
	for name, c := range map[string]struct {
		tls  TLSOptions
		want map[string]int
	}{
		"its own certificate, for one of them": {TLSOptions{HTTPS: true, HTTPSPort: "443", Manual: own},
			map[string]int{"blog.example.com": 200, "shop.example.com": 308, "corp.example.com": 308, "shop.localhost": 200}},
		"automatic HTTPS": {TLSOptions{HTTPS: true, HTTPSPort: "443", ACME: acme},
			map[string]int{"blog.example.com": 308, "shop.example.com": 308, "corp.example.com": 200, "shop.localhost": 200}},
	} {
		r.SetTLS(c.tls)
		h := r.PublicHTTP(next)
		for host, want := range c.want {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/", nil))
			if w.Code != want {
				t.Errorf("%s: %s answers %d, want %d", name, host, w.Code, want)
			}
		}
	}
}
