package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"slices"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/dnscert"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/routing"
)

const dnsName = "harbor-coffee.duckdns.org"

// keptCert is a cache that holds one certificate, whatever is asked for.
type keptCert []byte

func (c keptCert) Get(context.Context, string) ([]byte, error) {
	if c == nil {
		return nil, autocert.ErrCacheMiss
	}
	return c, nil
}
func (keptCert) Put(context.Context, string, []byte) error { return nil }
func (keptCert) Delete(context.Context, string) error      { return nil }

func madeCert(t *testing.T) keptCert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: dnsName}, DNSNames: []string{dnsName, "*." + dnsName},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return keptCert(slices.Concat(
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
}

// panelAt lists one domain, which leads to the panel ("" for none).
type panelAt string

func (p *panelAt) Routes(context.Context, string) ([]domain.Route, error) {
	if *p == "" {
		return nil, nil
	}
	return []domain.Route{{WorkspaceID: domain.SystemWorkspaceID, Host: string(*p), Path: "/", Panel: true}}, nil
}

func addressApp(t *testing.T, cfg config.Config, cert keptCert) (*App, *panelAt) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	src := new(panelAt)
	a := &App{Cfg: &cfg, Log: log, Routes: routing.New(src, routing.NoServices{}, log), DNSCert: &dnscert.Manager{Cache: cert, Log: log}}
	a.DNSCert.URLs = a.dnsCertURLs
	a.DNSCert.Load(t.Context(), &dnscert.Settings{Provider: "duckdns", Domain: dnsName})
	a.setupRouteTLS(nil)
	return a, src
}

// The panel's own domain is followed when it changes.
func TestPanelHostIsFollowed(t *testing.T) {
	a, src := addressApp(t, config.Config{Address: "0.0.0.0", Port: "7171"}, nil)
	for _, host := range []string{"", "panel.example.com", "office.example.com", ""} {
		*src = panelAt(host)
		if err := a.Routes.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := a.panelHost(); got != host {
			t.Errorf("the panel is at %q, want %q", got, host)
		}
	}
}

func TestDNSNameSaysWhereItOpens(t *testing.T) {
	refused := &net.OpError{Op: "listen", Err: syscall.EACCES}
	for _, c := range []struct {
		name   string
		cfg    config.Config
		port   string
		err    error
		urls   []string
		closed string
	}{
		{"the usual port", config.Config{Address: "127.0.0.1", Port: "7171"}, "443", nil, []string{"https://" + dnsName}, ""},
		{"open on the network", config.Config{Port: "7171"}, "443", nil, []string{"https://" + dnsName, "https://" + dnsName + ":7171"}, ""},
		{"a public listener", config.Config{Address: "127.0.0.1", Port: "7171", HTTPSAddr: ":8443"}, "", nil, []string{"https://" + dnsName + ":8443"}, ""},
		{"a public listener for this machine", config.Config{Address: "127.0.0.1", Port: "7171", HTTPSAddr: "127.0.0.1:8443"}, "", nil, nil, dnscert.ClosedAddress},
		{"a service that may not open 443", config.Config{Address: "127.0.0.1", Port: "7171", UpdateRequestFile: "x"}, "", refused, nil, dnscert.ClosedPorts},
		{"443 is another program's", config.Config{Address: "::1", Port: "7171", UpdateRequestFile: "x"}, "", syscall.EADDRINUSE, nil, dnscert.ClosedAddress},
		{"started by hand", config.Config{Address: "localhost", Port: "7171"}, "", refused, nil, dnscert.ClosedAddress},
		{"started by hand, open on the network", config.Config{Address: "0.0.0.0", Port: "7171"}, "", refused, []string{"https://" + dnsName + ":7171"}, ""},
	} {
		a, _ := addressApp(t, c.cfg, nil)
		a.privPort, a.privErr = c.port, c.err
		if st := a.DNSCert.Status(); !slices.Equal(st.URLs, c.urls) || st.Closed != c.closed {
			t.Errorf("%s: %q %q, want %q %q", c.name, st.URLs, st.Closed, c.urls, c.closed)
		}
	}
}

// The ports of the DNS name are bound first, so its status names it from the
// start, and answer once there is a handler.
func TestDNSNamePortsOpenBeforeTheyAnswer(t *testing.T) {
	https, plain := webHTTPS, webHTTP
	webHTTPS, webHTTP = "127.0.0.1:0", "127.0.0.1:0"
	defer func() { webHTTPS, webHTTP = https, plain }()
	a, _ := addressApp(t, config.Config{Address: "127.0.0.1", Port: "7171"}, madeCert(t))
	a.privateListeners()
	if got := a.DNSCert.Status().URLs; !slices.Equal(got, []string{"https://" + dnsName}) {
		t.Fatalf("before serving, it opens at %q", got)
	}
	addr := map[string]string{"https": a.privHTTPS.Addr().String(), "http": a.privHTTP.Addr().String()}
	a.publicHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "panel") })
	a.privateListeners()
	a.privateListeners() // as when the name changes: nothing is opened twice
	if len(a.privServers) != 2 {
		t.Fatalf("%d servers", len(a.privServers))
	}
	defer func() {
		for _, s := range a.privServers {
			s.Close()
		}
	}()
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
			_, port, _ := net.SplitHostPort(to)
			return (&net.Dialer{}).DialContext(ctx, network, addr[map[string]string{"80": "http", "443": "https"}[port]])
		}}}
	res, err := c.Get("http://" + dnsName) // sent on to HTTPS
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); string(b) != "panel" || res.Request.URL.Scheme != "https" {
		t.Errorf("%s answered %q", res.Request.URL, b)
	}
}

// A port that does not open is tried once and said once.
func TestDNSNamePortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	https := webHTTPS
	webHTTPS = ln.Addr().String()
	defer func() { webHTTPS = https }()
	a, _ := addressApp(t, config.Config{Address: "127.0.0.1", Port: "7171"}, madeCert(t))
	var said bytes.Buffer
	a.Log = slog.New(slog.NewTextHandler(&said, nil))
	a.privateListeners()
	a.privateListeners()
	if a.privPort != "" || bytes.Count(said.Bytes(), []byte("port 443 is not available")) != 1 {
		t.Errorf("port %q, said:\n%s", a.privPort, said.String())
	}
}

// A copy of a server keeps its domains and asks for no certificate of theirs.
func TestAPausedCopyAsksForNoCertificates(t *testing.T) {
	for _, paused := range []bool{false, true} {
		a, _ := addressApp(t, config.Config{DataDir: t.TempDir(), HTTPSAddr: ":443", ACMEEnabled: true, Paused: paused}, nil)
		if certs := a.setupRouteTLS(nil); (certs == nil) != paused {
			t.Errorf("paused %v: %v", paused, certs)
		}
	}
}
