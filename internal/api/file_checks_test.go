package api

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// The files of a command are read and checked together: when one is wrong,
// what is wrong is said, with its place, and nothing of the others is done.
func TestFilesAreCheckedBeforeAnything(t *testing.T) {
	s := restServer(t)
	dir := t.TempDir()
	file := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	menu := file("menu.yaml", "kind: config\nname: menu\ndata:\n  COFFEE: \"3\"\n")
	untouched := func(after string) {
		t.Helper()
		if code, body := s.restDo(t, "GET", "/infra/config/menu", s.viewer, ""); code != http.StatusNotFound {
			t.Errorf("%s: the other file was applied: %d %s", after, code, body)
		}
	}
	for what, c := range map[string]struct{ file, says string }{
		"a field that does not exist": {file("typo.yaml", "kind: config\nname: hours\ndatta:\n  OPEN: \"8\"\n"), "datta"},
		"a value of another kind":     {file("many.yaml", "kind: container\nname: site\nimage: nginx:1\ncopies: many\n"), "container/site"},
		"a kind that does not exist":  {file("kind.yaml", "kind: flow\nname: a\n"), "flow"},
		"a file that is not there":    {filepath.Join(dir, "nowhere.yaml"), "nowhere.yaml"},
		"a project that is not there": {file("project.yaml", "kind: config\nname: hours\nproject: Nowhere\ndata:\n  a: b\n"), "Nowhere"},
	} {
		for _, command := range []string{"diff", "apply"} {
			cliFails(t, c.says, command, "-f", menu, "-f", c.file)
			untouched(command + ", " + what)
		}
	}
	has(t, cliOK(t, "apply", "-f", menu), "config/menu created")
}
