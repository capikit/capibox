package ctl

import (
	"strings"
	"testing"
)

// registryServer takes what is done to registry logins.
func registryServer(t *testing.T) *played {
	t.Helper()
	return play(t, map[string]string{"POST ws/infra/registry": `{"kind":"registry","name":"ghcr","action":"created"}`,
		"PATCH ws/infra/registry/ghcr": `{"kind":"registry","name":"ghcr","action":"updated"}`})
}

// The password of a registry login is asked, or read, so that it need not be
// written in the command.
func TestRegistryPassword(t *testing.T) {
	const (
		post, patch = "POST ws/infra/registry", "PATCH ws/infra/registry/ghcr"
		asks        = "Password or access token: \n"
		asksKeeping = "Password or access token (Enter keeps the one it has): \n"
	)
	for name, c := range map[string]struct {
		args     string
		terminal []string // what is typed; nil: there is no terminal
		stdin    string
		request  string
		password any    // sent; nil: none
		said     string // the question, after the line that says where it goes
	}{
		"created: asked":              {"create ghcr --server ghcr.io --username me", []string{"hunter2"}, "", post, "hunter2", asks},
		"created: piped":              {"create ghcr --server ghcr.io --username me --password-stdin", nil, "hunter2\n", post, "hunter2", ""},
		"created: from Windows":       {"create ghcr --server ghcr.io --username me --password-stdin", nil, "hunter2\r\n", post, "hunter2", ""},
		"created: typed as if piped":  {"create ghcr --server ghcr.io --username me --password-stdin", []string{"hunter2"}, "", post, "hunter2", asks},
		"created: in the command":     {"create ghcr --server ghcr.io --username me --password hunter2", nil, "", post, "hunter2", ""},
		"created: a password of dots": {"create ghcr --server ghcr.io --username me --password=--x", nil, "", post, "--x", ""},
		"edited: another username":    {"edit ghcr --username deploy", []string{"hunter3"}, "", patch, "hunter3", asksKeeping},
		"edited: another server":      {"edit ghcr --server registry.example.com", []string{"hunter3"}, "", patch, "hunter3", asksKeeping},
		"edited: Enter keeps it":      {"edit ghcr --username deploy", []string{""}, "", patch, nil, asksKeeping},
		"edited: in a script":         {"edit ghcr --username deploy", nil, "", patch, nil, ""},
		"edited: only the password":   {"edit ghcr --password-stdin", nil, "hunter3", patch, "hunter3", ""},
		"edited: something else":      {"edit ghcr --label team=web", []string{"never read"}, "", patch, nil, ""},
	} {
		srv := registryServer(t)
		if c.terminal != nil {
			atTerminal(t, c.terminal...)
		} else {
			noTerminal(t)
		}
		typeIn(t, c.stdin)
		out, errOut, err := run(t, append([]string{"registry"}, strings.Fields(c.args)...)...)
		if err != nil || !strings.HasPrefix(out, "registry/ghcr ") {
			t.Errorf("%s: %q %v", name, out, err)
			continue
		}
		spec := srv.sent(t, c.request)
		if spec["password"] != c.password {
			t.Errorf("%s: sent %v, want the password %v", name, spec, c.password)
		}
		// Where it goes is said once, and before the question.
		where, said, _ := strings.Cut(errOut, ", workspace Shop\n")
		if !strings.HasPrefix(where, "→ ") || said != c.said {
			t.Errorf("%s: said %q", name, errOut)
		}
		if strings.Contains(out+errOut, "hunter") {
			t.Errorf("%s: the password is shown: %q %q", name, out, errOut)
		}
	}
}

// Without a password, or with two, nothing is sent.
func TestRegistryPasswordMissing(t *testing.T) {
	dir := inFolder(t, map[string]string{"ghcr.yaml": "kind: registry\nname: ghcr\nserver: ghcr.io\nusername: me\npassword: hunter2\n"})
	file := dir + "/ghcr.yaml"
	for name, c := range map[string]struct {
		args     []string
		terminal []string
		stdin    string
		err      string
	}{
		"a script":        {[]string{"create", "ghcr", "--server", "ghcr.io"}, nil, "", "a registry login needs its password: capibox registry create ... --password-stdin < FILE reads it from a file"},
		"Enter alone":     {[]string{"create", "ghcr", "--server", "ghcr.io"}, []string{""}, "", "no password was typed: nothing was created"},
		"an empty file":   {[]string{"create", "ghcr", "--password-stdin"}, nil, "\n", "standard input has no password in it"},
		"twice":           {[]string{"create", "ghcr", "--password-stdin", "--password", "x"}, nil, "y", "give the password once"},
		"in the file too": {[]string{"create", "ghcr", "-f", file, "--password-stdin"}, nil, "y", "give the password once"},
		"both from stdin": {[]string{"create", "ghcr", "-f", "-", "--password-stdin"}, nil, "kind: registry\nname: ghcr\nserver: ghcr.io\n", "standard input is the file (-f -)"},
	} {
		srv := registryServer(t)
		if c.terminal != nil {
			atTerminal(t, c.terminal...)
		} else {
			noTerminal(t)
		}
		typeIn(t, c.stdin)
		if _, _, err := run(t, append([]string{"registry"}, c.args...)...); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want %q", name, err, c.err)
		}
		if got := srv.took(); len(got) != 0 {
			t.Errorf("%s: asked %v", name, got)
		}
	}
	// The file has it, or nothing is created yet: there is nothing to ask.
	srv := registryServer(t)
	atTerminal(t, "never read")
	if _, errOut, err := run(t, "registry", "create", "ghcr", "-f", file); err != nil || strings.Contains(errOut, "Password") || srv.sent(t, "POST ws/infra/registry")["password"] != "hunter2" {
		t.Errorf("from the file: %q %v", errOut, err)
	}
	if _, errOut, err := run(t, "registry", "create", "ghcr", "--server", "ghcr.io", "--dry-run"); err != nil || errOut != "" || srv.sent(t, "POST ws/infra/registry?dryRun=1")["password"] != nil {
		t.Errorf("a dry run: %q %v", errOut, err)
	}
}
