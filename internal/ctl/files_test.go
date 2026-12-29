package ctl

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/infra/resource"
)

const (
	siteFile = "kind: container\nname: site\nimage: nginx:1.27-alpine\nport: 80\n"
	twoKinds = siteFile + "---\nkind: domain\nname: shop.example.com\nto: site\n"
	secret   = "kind: secret\nname: db\ndata: {password: hunter2}\n"
)

// sentObjects are the resources of a request, as kind/name.
func sentObjects(t *testing.T, m map[string]any) []string {
	t.Helper()
	list, _ := m["objects"].([]any)
	var out []string
	for _, x := range list {
		o, ok := x.(map[string]any)
		if !ok {
			t.Fatalf("sent %v", m)
		}
		out = append(out, o["kind"].(string)+"/"+o["name"].(string))
	}
	return out
}

// All the files are checked together, then applied together: one question and
// one change, whatever the number of files.
func TestApplyFiles(t *testing.T) {
	dir := inFolder(t, map[string]string{"shop/b.yml": twoKinds, "shop/a.yaml": secret, "shop/notes.txt": "kind: nothing", "shop/.hidden.yaml": "kind: nothing",
		"shop/old/c.yaml": siteFile, "volume.yaml": "kind: volume\nname: data\n"})
	shop := filepath.Join(dir, "shop")
	would := `{"results":[{"kind":"secret","name":"db","action":"created","dryRun":true},{"kind":"container","name":"site","action":"updated","dryRun":true,"changes":[{"field":"image","before":"nginx:1.26","after":"nginx:1.27-alpine"}]}]}`
	did := strings.ReplaceAll(would, `,"dryRun":true`, "")
	answers := map[string]string{"POST ws/infra/diff": would, "POST ws/infra/apply": did}
	srv := play(t, answers)

	out, errOut, err := run(t, "apply", "-f", shop, "-f", filepath.Join(dir, "volume.yaml"), filepath.Join(shop, "a.yaml")) // as the shell writes shop*.yaml
	if err != nil || out != "secret/db created\ncontainer/site updated\n  ~ image: \"nginx:1.26\" -> \"nginx:1.27-alpine\"\n" {
		t.Errorf("wrote %q, %v", out, err)
	}
	if !strings.Contains(errOut, "Note: "+shop+": folders inside it are not read, name them too: -f "+filepath.Join(shop, "old")+"\n") || !strings.Contains(errOut, ", workspace Shop\n") {
		t.Errorf("said %q", errOut)
	}
	want := []string{"secret/db", "container/site", "domain/shop.example.com", "volume/data"} // by file name; a.yaml only once
	for _, what := range []string{"POST ws/infra/diff", "POST ws/infra/apply"} {
		if got := sentObjects(t, srv.sent(t, what)); !slices.Equal(got, want) {
			t.Errorf("%s sent %v, want %v", what, got, want)
		}
	}
	if got := srv.took(); !slices.Equal(got, []string{"POST ws/infra/diff", "POST ws/infra/apply"}) {
		t.Errorf("asked %v", got)
	}

	// diff and --dry-run only ask, and answer the same.
	for _, args := range [][]string{{"apply", "-f", shop, "--dry-run"}, {"diff", "-f", shop}, {"diff", shop}} {
		out, errOut, err := run(t, args...)
		if err != nil || !strings.HasPrefix(out, "secret/db would be created\ncontainer/site would be updated\n") || strings.Contains(errOut, "→") {
			t.Errorf("%v: %q %q %v", args, out, errOut, err)
		}
		if got := srv.took(); !slices.Equal(got, []string{"POST ws/infra/diff"}) {
			t.Errorf("%v asked %v", args, got)
		}
	}
	if out, errOut, err := run(t, "apply", "-f", shop, "-o", "json"); err != nil || !strings.HasPrefix(out, "[") || !strings.Contains(out, `"action": "updated"`) || strings.Contains(errOut, "→") {
		t.Errorf("as json: %q %q %v", out, errOut, err)
	}
	srv.took()

	typeIn(t, siteFile)
	if _, _, err := run(t, "apply", "-f", "-"); err != nil || !slices.Equal(sentObjects(t, srv.sent(t, "POST ws/infra/apply")), []string{"container/site"}) {
		t.Errorf("standard input: %v", err)
	}
	// Nobody signed in.
	scratch(t)
	for _, args := range [][]string{{"apply", "-f", shop}, {"diff", "-f", shop}, {"export"}} {
		if _, _, err := run(t, args...); err == nil || !strings.Contains(err.Error(), "not logged in") {
			t.Errorf("%v without a login: %v", args, err)
		}
	}
}

// What can be seen to be wrong is said at once, all of it, and nothing is
// asked of the server.
func TestFilesThatCannotBeRead(t *testing.T) {
	srv := play(t, nil)
	dir := inFolder(t, map[string]string{"site.yaml": siteFile, "two.yaml": twoKinds, "broken.yaml": "kind: [\n", "nokind.yaml": siteFile + "---\nname: x\n",
		"empty.yaml": "", "none/readme.md": "x", "deep/in/a.yaml": siteFile, "same.yaml": "kind: Containers\nname: Site\nimage: a\n"})
	at := func(names ...string) []string {
		args := []string{"apply"}
		for _, n := range names {
			args = append(args, "-f", filepath.Join(dir, n))
		}
		return args
	}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"apply"}, []string{"name a file or a folder with -f (-f - for standard input)"}},
		{[]string{"diff"}, []string{"name a file or a folder with -f (-f - for standard input)"}},
		{at("missing.yaml"), []string{"missing.yaml: no such file"}},
		{at("none"), []string{"no .yaml or .yml file in " + filepath.Join(dir, "none")}},
		{at("deep"), []string{"no .yaml or .yml file in " + filepath.Join(dir, "deep") + "; folders inside it are not read, name them too: -f " + filepath.Join(dir, "deep", "in")}},
		{at("site.yaml", "two.yaml"), []string{filepath.Join(dir, "two.yaml") + ", document 1 (container/site): it is described twice, here and in " + filepath.Join(dir, "site.yaml") + ": keep one of them"}},
		// Each file's own trouble, together. "document 1" is only said of a
		// file with more than one.
		{at("broken.yaml", "nokind.yaml", "empty.yaml", "missing.yaml"), []string{
			filepath.Join(dir, "broken.yaml") + ": yaml:", filepath.Join(dir, "nokind.yaml") + ": document 2: say what it is with kind:",
			filepath.Join(dir, "empty.yaml") + ": the file is empty", "missing.yaml: no such file"}},
	} {
		_, _, err := run(t, c.args...)
		for _, want := range c.want {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("capibox %v: %v\nwant: %s", c.args, err, want)
			}
		}
	}
	if got := srv.took(); len(got) != 0 {
		t.Errorf("the server was asked %v", got)
	}
	if _, err := readFiles([]string{filepath.Join(dir, "missing.yaml")}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is not there: %v", err)
	}
	if os.Getuid() != 0 {
		closed := filepath.Join(dir, "none")
		if err := os.Chmod(closed, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(closed, 0o755)
		if _, err := readFiles([]string{closed}); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("a folder that may not be read: %v", err)
		}
	}
}

// The server names what it refuses by kind and name; the person gets the file,
// and which one in it.
func TestRefusedFileIsNamed(t *testing.T) {
	refused := func(status int, resource, message, results string) string {
		return refusing(status, message)[:len(refusing(status, message))-2] + `,"resource":"` + resource + `"},"results":[` + results + `]}`
	}
	dir := inFolder(t, map[string]string{"two.yaml": twoKinds, "db.yaml": secret,
		"wrong.yaml": "kind: container\nname: api\nimagem: x\n---\nkind: deployment\nname: x\n---\nkind: secret\nname: not a name\n---\nkind: volume\nname: ok\nlabels: {a b: c}\n"})
	two, db, wrong := filepath.Join(dir, "two.yaml"), filepath.Join(dir, "db.yaml"), filepath.Join(dir, "wrong.yaml")

	srv := play(t, map[string]string{"POST ws/infra/diff": refused(400, "domain/shop.example.com", "domain/shop.example.com: to: there is no container site", "")})
	out, _, err := run(t, "apply", "-f", two)
	if err == nil || err.Error() != two+", document 2 (domain/shop.example.com): to: there is no container site" || out != "" {
		t.Errorf("one of two: %q %v", out, err)
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 400 {
		t.Errorf("the server's own error is lost: %#v", err)
	}
	if got := srv.took(); !slices.Equal(got, []string{"POST ws/infra/diff"}) {
		t.Errorf("something was changed: %v", got)
	}
	// The only one of its file; not allowed, instead of wrong.
	play(t, map[string]string{"POST ws/infra/diff": refused(403, "secret/db", "secrets need the admin role", "")})
	if _, _, err := run(t, "diff", "-f", db, "-f", two); err == nil || err.Error() != db+" (secret/db): not allowed: secrets need the admin role" {
		t.Errorf("not allowed: %v", err)
	}
	// The server stops at the first; the others that are wrong are told too.
	play(t, map[string]string{"POST ws/infra/diff": refused(400, "container/api", `container/api: imagem: unknown field`, "")})
	_, _, err = run(t, "diff", "-f", wrong)
	for _, want := range []string{wrong + ", document 1 (container/api): imagem: unknown field", wrong + ", document 2 (deployment/x): there is no kind deployment: a program kept running is a container",
		wrong + ", document 3 (secret/not a name): ", wrong + ", document 4 (volume/ok): "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v\nlacks: %s", err, want)
		}
	}
	if err != nil && strings.Count(err.Error(), "container/api") != 1 {
		t.Errorf("told twice: %v", err)
	}
	// Refused as a whole: what it says is said as it is.
	play(t, map[string]string{"POST ws/infra/diff": refusing(409, "the server is restarting")})
	if _, _, err := run(t, "diff", "-f", two); err == nil || err.Error() != "the server is restarting" {
		t.Errorf("refused as a whole: %v", err)
	}
	// Something in the way only when it was already at it.
	done := `{"kind":"container","name":"site","action":"created"}`
	play(t, map[string]string{"POST ws/infra/diff": `{"results":[]}`, "POST ws/infra/apply": refused(409, "domain/shop.example.com", "domain/shop.example.com: another workspace has it", done)})
	out, _, err = run(t, "apply", "-f", two)
	if out != "container/site created\n" || err == nil || err.Error() != two+", document 2 (domain/shop.example.com): another workspace has it\nwhat is listed above was done before it" {
		t.Errorf("half done: %q %v", out, err)
	}
	// A server newer than this command may know a field that this one does not.
	play(t, map[string]string{"POST ws/infra/diff": `{"results":[]}`})
	if _, _, err := run(t, "diff", "-f", wrong); err != nil {
		t.Errorf("the server takes it: %v", err)
	}
}

// export takes words: nothing, a kind, or a kind and a name.
func TestExport(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/infra/export": "kind: container"})
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"export"}, "GET ws/infra/export"},
		{[]string{"export", "containers"}, "GET ws/infra/export?kind=container"},
		{[]string{"export", "container", "api"}, "GET ws/infra/export?kind=container&name=api"},
		{[]string{"export", "--kind", "domain"}, "GET ws/infra/export?kind=domain"},
		{[]string{"export", "--kind", "domain", "a.example.com"}, "GET ws/infra/export?kind=domain&name=a.example.com"},
	} {
		if out, _, err := run(t, c.args...); err != nil || out != "kind: container" {
			t.Errorf("%v: %q %v", c.args, out, err)
		}
		if got := srv.took(); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%v asked %v, want %s", c.args, got, c.want)
		}
	}
	file := filepath.Join(t.TempDir(), "all.yaml")
	if out, errOut, err := run(t, "export", "-o", file); err != nil || out != "" || errOut != "Wrote "+file+"\n" {
		t.Errorf("to a file: %q %q %v", out, errOut, err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "kind: container" {
		t.Errorf("the file holds %q, %v", b, err)
	}
	srv.took()
	for want, args := range map[string][]string{
		`there is no kind "table" (there are: container, `: {"export", "table"},
		"there is no kind pod":                             {"export", "pod"},
		"too many words: capibox export [KIND [NAME]]":     {"export", "container", "a", "b"},
		"name one resource, or none":                       {"export", "--kind", "container", "a", "b"},
		"not a directory":                                  {"export", "-o", filepath.Join(file, "x")},
	} {
		if _, _, err := run(t, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %s", args, err, want)
		}
	}
	play(t, map[string]string{"GET ws/infra/export": refusing(404, `container "nope" not found in this workspace`)})
	if _, _, err := run(t, "export", "container", "nope"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("one that is not there: %v", err)
	}
	// The shell completes the kinds.
	if out, _, _ := run(t, "__complete", "export", ""); !strings.HasPrefix(out, "container\n") || !strings.Contains(out, "\nregistry\n") {
		t.Errorf("completes %q", out)
	}
}

// explain needs no server: alone it is the whole reference, with a kind only
// that one.
func TestExplain(t *testing.T) {
	scratch(t)
	all, _, err := run(t, "explain")
	if err != nil || all != resource.Reference() {
		t.Errorf("alone: %d characters, %v", len(all), err)
	}
	for _, k := range resource.Kinds() {
		for _, word := range []string{k.Name, strings.ToUpper(k.Name)} {
			if out, _, err := run(t, "explain", word); err != nil || out != resource.KindReference(k) || len(out) < 100 {
				t.Errorf("explain %s: %q %v", word, out, err)
			}
		}
	}
	for want, args := range map[string][]string{
		"there is no kind deployment: a program kept running is a container": {"explain", "deployment"},
		`there is no kind "workflow" (there are: `:                           {"explain", "workflow"},
		"too many words: capibox explain [KIND]":                             {"explain", "container", "domain"},
	} {
		if _, _, err := run(t, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %s", args, err, want)
		}
	}
}
