package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capibox diff says each field that differs, of every kind of file, and changes
// nothing; apply --dry-run is the same.
func TestDiffEveryKind(t *testing.T) {
	cliInfraServer(t, true)
	cliOK(t, "workspace", "project", "create", "Finance")
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	job := write("job.yaml", "kind: job\nname: report\nimage: test/app:1\ncommand: [/bin/app, echo, one]\nenv: {PLACE: a.example.com}\n")
	menu := write("menu.yaml", "kind: config\nname: menu\ndata: {COFFEE: \"3\"}\n")
	key := write("key.yaml", "kind: secret\nname: key\ndata: {TOKEN: first-made-up}\n")

	out := cliOK(t, "diff", "-f", job, menu, key)
	has(t, out, "job/report would be created", "config/menu would be created", "secret/key would be created")
	has(t, cliOK(t, "diff", "-f", job), "would be created") // nothing was made
	cliOK(t, "apply", "-f", job, menu, key)
	has(t, cliOK(t, "diff", "-f", job, menu), "job/report unchanged", "config/menu unchanged")

	write("job.yaml", "kind: job\nname: report\nproject: Finance\nimage: test/app:1\ncommand: [/bin/app, echo, two]\nenv: {PLACE: b.example.com}\n")
	write("menu.yaml", "kind: config\nname: menu\ndata: {COFFEE: \"4\", TEA: \"2\"}\n")
	for _, args := range [][]string{{"diff", "-f", job, menu}, {"apply", "--dry-run", "-f", job, menu}} {
		has(t, cliOK(t, args...),
			"job/report would be updated", `~ env.PLACE: "a.example.com" -> "b.example.com"`, `~ project: "" -> "Finance"`,
			"config/menu would be updated", `~ data.COFFEE: "3" -> "4"`, `+ data.TEA: "2"`)
	}
	has(t, cliOK(t, "diff", "-f", menu, "-o", "json"), `"field": "data.COFFEE"`, `"dryRun": true`)
	cliFails(t, "say what it is with kind:", "diff", "-f", write("none.yaml", "x: 1\n"))

	// A secret in a file is never in what diff shows.
	write("key.yaml", "kind: secret\nname: key\ndata: {TOKEN: second-made-up}\n")
	if out := cliOK(t, "diff", "-f", key); strings.Contains(out, "made-up") || !strings.Contains(out, "secret/key") {
		t.Errorf("a secret was printed, or nothing was:\n%s", out)
	}
}

func TestAPICommand(t *testing.T) {
	newServer(t)
	out := cliOK(t, "api")
	has(t, out, "SECTION", "Resources", "capibox api backup")
	for _, line := range strings.Split(out+cliOK(t, "api", "resources"), "\n") {
		if len([]rune(line)) > 80 {
			t.Errorf("wider than a terminal: %q", line)
		}
	}
	has(t, cliOK(t, "api", "resources"), "RESOURCES", "/workspaces/{ws}/infra", "One in full")
	has(t, cliOK(t, "api", "POST", "/update"), "Who: anyone signed in, or an API key", "made first and the server restarts")
	has(t, cliOK(t, "api", "/setup", "-o", "json"), `"path": "/setup"`)
	has(t, cliOK(t, "api", "-o", "markdown"), "| Method | Path | Access |")
	cliFails(t, "no route of the API is about", "api", "nothing-like-it")
	cliFails(t, "unknown output", "api", "-o", "xml")
}
