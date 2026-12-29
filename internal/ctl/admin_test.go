package ctl

import (
	"reflect"
	"strings"
	"testing"
)

// The accounts, invites and keys of the server.
func TestAccounts(t *testing.T) {
	const ana = `{"id":"u1","name":"Ana Lima","email":"ana@example.com","isAdmin":true,"createdAt":"2026-12-01T12:00:00Z"}`
	srv := play(t, map[string]string{
		"GET /users":                 `[` + ana + `,{"id":"u2","name":"Bruno Reis","email":"bruno@example.com","disabledAt":"2026-12-02T12:00:00Z","createdAt":"2026-12-01T12:00:00Z"}]`,
		"GET /users/ana@example.com": `{"user":` + ana + `,"workspaces":[{"id":"w1","name":"Shop","role":"owner"}]}`, "PATCH /users/ana@example.com": `{}`,
		"POST /users/ana@example.com/signout": `{}`, "DELETE /invites/i1": `{}`,
		"GET /invites":  `[{"id":"i1","label":"Ana Lima","expiresAt":"2099-01-01T12:00:00Z","createdAt":"2026-12-01T12:00:00Z"},{"id":"i2","label":"Bruno Reis","usedAt":"2026-12-02T12:00:00Z","usedBy":"bruno@example.com","createdAt":"2026-12-01T12:00:00Z"},{"id":"i3","label":"nobody","expiresAt":"2020-01-01T00:00:00Z","createdAt":"2026-12-01T12:00:00Z"}]`,
		"GET /api-keys": `[{"name":"laptop","prefix":"cbx_1a2b3c","scopes":["api"],"lastUsedAt":"2026-12-02T12:00:00Z","createdAt":"2026-12-01T12:00:00Z"},{"name":"agent","prefix":"cbx_9f8e7d","scopes":["mcp"],"readOnly":true,"createdAt":"2026-12-01T12:00:00Z"}]`})
	for args, want := range map[string]string{
		"admin user":                      "EMAIL NAME ADMIN STATE LAST SIGN-IN CREATED ana@example.com Ana Lima yes active - 2026-12-01 bruno@example.com Bruno Reis no disabled - 2026-12-01",
		"admin user show ana@example.com": "Ana Lima <ana@example.com> administrator: yes state: active last sign-in: - created: 2026-12-01 workspaces: Shop (owner)",
		"admin invite":                    "ID FOR STATE CREATED i1 Ana Lima open until 2099-01-01 2026-12-01 i2 Bruno Reis used by bruno@example.com 2026-12-01 i3 nobody expired 2026-12-01",
		"admin invite delete i1":          "Invite cancelled.",
		"key":                             "NAME STARTS WITH FOR READ ONLY LAST USED CREATED laptop cbx_1a2b3c… api no 2026-12-02 2026-12-01 agent cbx_9f8e7d… mcp yes never 2026-12-01",

		"admin user signout ana@example.com": "ana@example.com was signed out everywhere.",
	} {
		if out, _, err := run(t, strings.Fields(args)...); err != nil || flat(out) != want {
			t.Errorf("capibox %s: %v\n%s\nwant %s", args, err, flat(out), want)
		}
	}
	if out, _, err := run(t, "admin", "user", "show", "ana@example.com", "-o", "json"); err != nil || !strings.Contains(out, `"workspaces": [`) {
		t.Errorf("for programs: %v\n%s", err, out)
	}
	for args, want := range map[string]struct {
		out  string
		sent map[string]any
	}{
		"disable":                        {"ana@example.com is disabled.\n", map[string]any{"disabled": true}},
		"enable":                         {"ana@example.com can sign in again.\n", map[string]any{"disabled": false}},
		"edit --name Ana":                {"Updated ana@example.com.\n", map[string]any{"name": "Ana"}},
		"edit --email ana.b@example.com": {"Updated ana@example.com.\n", map[string]any{"email": "ana.b@example.com"}},
	} {
		out, _, err := run(t, append([]string{"admin", "user"}, append(strings.Fields(args), "ana@example.com")...)...)
		if got := srv.sent(t, "PATCH /users/ana@example.com"); err != nil || out != want.out || !reflect.DeepEqual(got, want.sent) {
			t.Errorf("%s: %q %v, sent %v", args, out, err, got)
		}
	}
	if _, _, err := run(t, "admin", "user", "edit", "ana@example.com"); err == nil || err.Error() != "nothing to change: use --name or --email" {
		t.Errorf("nothing to change: %v", err)
	}
	refused := refusing(403, "only administrators of the server")
	for what, args := range map[string]string{"GET /users": "admin user", "GET /users/ana@example.com": "admin user show ana@example.com", "PATCH /users/ana@example.com": "admin user disable ana@example.com",
		"POST /users/ana@example.com/signout": "admin user signout ana@example.com", "GET /invites": "admin invite", "DELETE /invites/i1": "admin invite delete i1", "GET /api-keys": "key",
		"GET /manifests": "admin manifest", "GET /https": "admin https", "GET /backups": "admin backup", "POST /backups": "admin backup create", "DELETE /backups/b": "admin backup delete b",
		"GET /backups/b": "admin backup download b", "POST /https/renew": "admin https renew", "DELETE /https": "admin https off", "GET /audit": "admin audit"} {
		play(t, map[string]string{what: refused})
		if _, _, err := run(t, strings.Fields(args)...); err == nil || !strings.HasPrefix(err.Error(), "not allowed: only administrators of the server") {
			t.Errorf("capibox %s, not allowed: %v", args, err)
		}
	}
}

func TestManifestFolder(t *testing.T) {
	srv := play(t, map[string]string{"GET /manifests": `{"enabled":true,"dir":"/opt/capibox/data/manifests","files":[
		{"path":"site.yaml","workspace":"Shop","status":"applied","messages":["container/site created","domain/shop.example.com created"],"appliedAt":"2026-12-01T12:00:00Z"},
		{"path":"Bakery/oven.yaml","workspace":"Bakery","status":"failed","messages":["x"],"error":"image is required","appliedAt":"2026-12-01T12:00:00Z"}]}`})
	srv.answers["GET /manifests"] = []string{oneLine(strings.Join(srv.answers["GET /manifests"], " "))}
	out, _, err := run(t, "admin", "manifest")
	if text := flat(out); err != nil || !strings.Contains(text, "FILE WORKSPACE STATUS WHEN RESULT site.yaml Shop applied 2026-12-01") || !strings.Contains(text, " container/site created; domain/shop.example.com created Bakery/oven.yaml Bakery failed") ||
		!strings.HasSuffix(text, " image is required Folder: /opt/capibox/data/manifests") {
		t.Errorf("%v\n%s", err, out)
	}
	srv.answers["GET /manifests"] = []string{`{"enabled":false}`}
	if out, _, err := run(t, "admin", "manifest"); err != nil || out != "The manifests folder is turned off (manifests.dir: off).\n" {
		t.Errorf("turned off: %v %q", err, out)
	}
}

func TestHTTPSCommands(t *testing.T) {
	const (
		off = `{"enabled":false,"detected":"192.168.1.20"}`
		on  = `{"enabled":true,"provider":"duckdns","domain":"harbor-coffee.duckdns.org","ip":"192.168.1.20","state":"issued","issuer":"Example CA","notAfter":"2027-03-01T12:00:00Z","resolves":true,"urls":["https://harbor-coffee.duckdns.org","https://shop.harbor-coffee.duckdns.org"]}`
	)
	srv := play(t, map[string]string{"GET /https": off, "PUT /https": `{"enabled":true,"provider":"duckdns","domain":"harbor-coffee.duckdns.org","ip":"192.168.1.20","autoIp":true,"state":"pending"}`,
		"POST /https/renew": `{}`, "DELETE /https": `{}`})
	if out, _, err := run(t, "admin", "https"); err != nil || out != "HTTPS through DNS is off.\nThis server's address on its network is 192.168.1.20.\n" {
		t.Errorf("off: %v %q", err, out)
	}
	atTerminal(t, " tok-1 ")
	out, errOut, err := run(t, "admin", "https", "set", "--provider", "duckdns", "--domain", "harbor-coffee")
	if err != nil || !strings.Contains(out, "Certificate: being requested (takes a minute or two)\n") || !strings.HasSuffix(errOut, "Token of your duckdns account: \n") || !strings.HasPrefix(errOut, "→ ") {
		t.Errorf("turned on: %v %q %q", err, out, errOut)
	}
	if got := srv.sent(t, "PUT /https"); !reflect.DeepEqual(got, map[string]any{"provider": "duckdns", "domain": "harbor-coffee", "token": "tok-1", "ip": ""}) {
		t.Errorf("sent %v", got)
	}
	dir := inFolder(t, map[string]string{"token.txt": "tok-2\n"})
	if _, errOut, err := run(t, "admin", "https", "set", "--provider", "desec", "--domain", "harbor-coffee.dedyn.io", "--token-file", dir+"/token.txt", "--ip", "192.168.1.9"); err != nil || strings.Contains(errOut, "Token of") {
		t.Errorf("with a token file: %v %q", err, errOut)
	}
	if got := srv.sent(t, "PUT /https"); !reflect.DeepEqual(got, map[string]any{"provider": "desec", "domain": "harbor-coffee.dedyn.io", "token": "tok-2", "ip": "192.168.1.9"}) {
		t.Errorf("sent %v", got)
	}
	if _, _, err := run(t, "admin", "https", "set"); err == nil || err.Error() != "--provider (duckdns or desec) and --domain are required" {
		t.Errorf("nothing said: %v", err)
	}
	if _, _, err := run(t, "admin", "https", "set", "--provider", "duckdns", "--domain", "x", "--token-file", dir+"/nope"); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("a file that is not there: %v", err)
	}
	noTerminal(t)
	if _, _, err := run(t, "admin", "https", "set", "--provider", "duckdns", "--domain", "x"); err == nil || !strings.Contains(err.Error(), "the token is required: pass --token-file") {
		t.Errorf("a script without a token: %v", err)
	}

	// Once it is on, what is not said stays.
	srv.answers["GET /https"] = []string{on}
	out, _, err = run(t, "admin", "https")
	if want := "Name: harbor-coffee.duckdns.org (duckdns) Points at: 192.168.1.20 Certificate: issued by Example CA, valid until 2027-03-01 Open: https://harbor-coffee.duckdns.org https://shop.harbor-coffee.duckdns.org"; err != nil || flat(out) != want {
		t.Errorf("on: %v\n%s", err, out)
	}
	if _, errOut, err := run(t, "admin", "https", "set", "--domain", "harbor-bakery"); err != nil || strings.Contains(errOut, "Token of") {
		t.Errorf("another name: %v %q", err, errOut)
	}
	if got := srv.sent(t, "PUT /https"); !reflect.DeepEqual(got, map[string]any{"provider": "duckdns", "domain": "harbor-bakery", "token": "", "ip": "192.168.1.20"}) {
		t.Errorf("sent %v", got)
	}
	if out, _, err := run(t, "admin", "https", "renew"); err != nil || !strings.HasPrefix(out, "Requested;") {
		t.Errorf("renew: %v %q", err, out)
	}
	if out, _, err := run(t, "admin", "https", "off"); err != nil || out != "HTTPS through DNS is off.\n" {
		t.Errorf("off: %v %q", err, out)
	}
	srv.answers["PUT /https"] = []string{refusing(400, "domain: not one of your account")}
	if _, _, err := run(t, "admin", "https", "set", "--domain", "x"); err == nil || err.Error() != "domain: not one of your account" {
		t.Errorf("refused: %v", err)
	}
	// What went wrong, and what the network does with the name.
	no := false
	for want, st := range map[string]httpsStatus{
		"Certificate: failed: no such record":   {Enabled: true, State: "error", Error: "no such record"},
		"Last renewal failed: too many tries":   {Enabled: true, State: "issued", Error: "too many tries"},
		"This server's DNS does not answer the": {Enabled: true, State: "issued", Resolves: &no},
	} {
		if out := printed(t, func() { printHTTPS(st) }); !strings.Contains(out, want) {
			t.Errorf("%q lacks %q", out, want)
		}
	}
}
