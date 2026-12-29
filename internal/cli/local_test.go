package cli

import (
	"strings"
	"testing"
)

// The commands are where the help says, under the names the panel uses, and
// names of things capibox does not have answer nothing.
func TestCommandSections(t *testing.T) {
	root := newRoot()
	for _, path := range []string{
		"login", "logout", "status", "use",
		"container create", "container why", "container templates", "domain check", "job run", "run",
		"image list", "build run", "registry create", "volume file write", "secret create", "config edit",
		"network list", "service request", "firewall edit", "addresses refresh",
		"events", "top", "running stop",
		"key", "workspace member add", "workspace project list", "workspace quota", "workspace audit",
		"admin update list", "admin user signout", "admin invite", "admin backup settings", "admin https renew", "admin manifest", "admin audit",
		"apply", "diff", "export", "explain", "api", "version",
		"local install", "local run", "local start", "local user create", "local config init",
		"local recover", "local restore", "local keygen", "local rotate-master-key", "local update",
	} {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) != 0 || c.Hidden || c.CommandPath() != "capibox "+path {
			t.Errorf("capibox %s: found %q rest %v hidden %v err %v", path, c.CommandPath(), rest, c != nil && c.Hidden, err)
		}
	}
	for _, path := range []string{"server", "install", "update", "ctl", "serve", "user", "infra", "pod", "deployment", "route",
		"app", "table", "workflow", "module", "room", "assistant"} {
		if c, _, _ := root.Find([]string{path}); c != nil && c != root {
			t.Errorf("capibox %s answers", path)
		}
	}
	// The service commands under capibox local never read the server's config.
	c, _, _ := root.Find([]string{"local", "install"})
	if c.Annotations[noConfig] == "" {
		t.Error("capibox local install reads the config")
	}
}
