package ctl

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/capikit/capibox/internal/infra/resource"
)

const (
	apiNow   = `{"kind":"container","name":"api","project":"Shop","labels":{"team":"web"},"image":"api:1","port":8080,"status":{"state":"ready","summary":"2/2 ready"},"meta":{"createdAt":"2026-12-01T12:00:00Z","updatedAt":"2026-12-02T12:00:00Z"}}`
	apiWorks = `{"name":"api","works":true,"summary":"2/2 ready","path":[{"what":"copies","state":"ok","text":"api: 2 of 2"}]}`
	apiFails = `{"name":"api","works":false,"summary":"0/2 ready","path":[{"what":"copies","state":"failed","text":"api: 0 of 2"}],"reason":{"text":"there is no image api:1"}}`
)

func TestKindListAndShow(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/infra/container": "[" + apiNow + `,{"kind":"container","name":"db","status":{"state":"failed","reason":"ImageError"}},{"kind":"container","name":"new"}]`,
		"GET ws/infra/container/api": apiNow, "POST ws/infra/container/api/actions/why": apiWorks + "\n" + apiFails,
		"GET ws/infra/secret/db": `{"kind":"secret","name":"db","data":{"password":null},"status":{"state":"ready","summary":"1 key"}}`})
	out, _, err := run(t, "container", "list", "--project", "Shop")
	if err != nil || flat(out) != "NAME STATE SUMMARY PROJECT AGE api ready 2/2 ready Shop 2026-12-01 db failed (ImageError) - - - new unknown - - -" {
		t.Errorf("%v\n%s", err, out)
	}
	if got := srv.took(); !slices.Equal(got, []string{"GET ws/infra/container?project=Shop"}) {
		t.Errorf("asked %v", got)
	}
	// As a file: what apply takes back, without how it is now.
	const file = "kind: container\nname: api\nproject: Shop\nlabels:\n  team: web\nimage: api:1\nport: 8080\n"
	if out, _, err := run(t, "container", "list", "-o", "yaml"); err != nil || !strings.HasPrefix(out, file+"---\nkind: container\nname: db\n") {
		t.Errorf("list -o yaml: %v\n%s", err, out)
	}
	if out, _, err := run(t, "container", "show", "api", "-o", "yaml"); err != nil || out != file {
		t.Errorf("show -o yaml: %v\n%s", err, out)
	}
	if out, _, err := run(t, "container", "show", "api", "-o", "json"); err != nil || !strings.Contains(out, `"summary": "2/2 ready"`) {
		t.Errorf("show -o json: %v\n%s", err, out)
	}
	// For people: the path to it first, and its fields when it works.
	if out, _, err := run(t, "container", "show", "api"); err != nil || !strings.HasPrefix(out, "api    works    2/2 ready\n") || !strings.Contains(out, "\ncontainer/api\nChanged:  2026-12-02\n\nkind: container\n") || strings.Contains(out, "State:") {
		t.Errorf("one that works: %v\n%s", err, out)
	}
	if out, _, err := run(t, "container", "show", "api"); err != nil || !strings.HasSuffix(out, "\nReason:    there is no image api:1\n") || strings.Contains(out, "kind: container") {
		t.Errorf("one that does not: %v\n%s", err, out)
	}
	if out, _, err := run(t, "secret", "show", "db"); err != nil || !strings.HasPrefix(out, "secret/db\nState:    ready, 1 key\n") {
		t.Errorf("a secret: %v\n%s", err, out)
	}
}

// A domain says the address it opens at: in the list when the lines still fit
// the screen, and on the path to it.
func TestADomainSaysWhereItOpens(t *testing.T) {
	const shop = `{"kind":"domain","name":"shop.example.com","status":{"state":"ready","summary":"→ site","details":{"url":"https://shop.example.com"}}}`
	const waits = `{"kind":"domain","name":"new.example.com","status":{"state":"ready","summary":"→ site","details":{"tls":{"state":"pending"}}}}`
	play(t, map[string]string{"GET ws/infra/domain": "[" + shop + "," + waits + "]" + "\n[" + shop + "," + waits + "]" + "\n[" + shop + "," + waits + "]" + "\n[" + waits + "]",
		"GET ws/infra/domain/shop.example.com":              shop,
		"POST ws/infra/domain/shop.example.com/actions/why": `{"name":"shop.example.com","works":true,"summary":"→ site","path":[{"what":"domain","state":"ok","text":"opens at https://shop.example.com"}]}`})
	const narrow = "NAME STATE SUMMARY PROJECT AGE shop.example.com ready → site - - new.example.com ready → site - -"
	const wide = "NAME STATE SUMMARY OPENS AT PROJECT AGE shop.example.com ready → site https://shop.example.com - - new.example.com ready → site - - -"
	old := screenWidth
	t.Cleanup(func() { screenWidth = old })
	for _, c := range []struct {
		room int
		want string
	}{{0, wide}, {72, wide}, {71, narrow}, {0, "NAME STATE SUMMARY PROJECT AGE new.example.com ready → site - -"}} {
		screenWidth = func() int { return c.room }
		if out, _, err := run(t, "domain", "list"); err != nil || flat(out) != c.want {
			t.Errorf("%d wide: %v\n%s", c.room, err, out)
		}
	}
	if out, _, err := run(t, "domain", "show", "shop.example.com"); err != nil || !strings.Contains(out, "\n  Domain     opens at https://shop.example.com  ok\n") {
		t.Errorf("show: %v\n%s", err, out)
	}
}

// Making an image that is there downloads it again, and says what came of it.
func TestAnImageIsPulledAgain(t *testing.T) {
	srv := play(t, map[string]string{"POST ws/infra/image": `{"kind":"image","name":"nginx:latest","action":"unchanged","note":"it is the newest already"}` +
		"\n" + `{"kind":"image","name":"nginx:latest","action":"updated","note":"a newer one was downloaded"}`})
	for _, c := range []struct{ verb, want string }{
		{"create", "image/nginx:latest unchanged: it is the newest already\n"},
		{"pull", "image/nginx:latest updated: a newer one was downloaded\n"},
	} {
		if out, _, err := run(t, "image", c.verb, "nginx:latest"); err != nil || out != c.want {
			t.Errorf("image %s: %q %v", c.verb, out, err)
		}
	}
	if got := srv.sent(t, "POST ws/infra/image"); !reflect.DeepEqual(got, map[string]any{"kind": "image", "name": "nginx:latest"}) {
		t.Errorf("sent %v", got)
	}
}

// Creating and changing send what was typed, and only that.
func TestKindCreateAndEdit(t *testing.T) {
	srv := play(t, map[string]string{"POST ws/infra/container": `{"kind":"container","name":"api","action":"created"}`, "PATCH ws/infra/container/api": `{"kind":"container","name":"api","action":"updated","changes":[{"field":"copies","before":1,"after":5}]}`,
		"POST ws/infra/container/api/actions/why": apiWorks, "POST ws/infra/network": `{"kind":"network","name":"backend","action":"created"}`, "GET ws/infra/container/api": apiNow})
	dir := inFolder(t, map[string]string{"api.yaml": "kind: container\nname: other\nimage: api:1\nport: 80\nlabels: {a: b}\n", "two.yaml": twoKinds, "broken.yaml": "kind: [", "fields.yaml": "copies: 5\n", "domain.yaml": "kind: domain\nname: a.example.com\nto: api\n", "none.json": "[]"})
	for _, c := range []struct {
		args []string
		what string
		want map[string]any
		out  string
	}{
		{[]string{"container", "create", "api", "--image", "api:1", "--copies", "3", "--label", "team=web", "--project", "Shop", "--set", "health.readiness.path=/ready", "-d"}, "POST ws/infra/container",
			map[string]any{"kind": "container", "name": "api", "image": "api:1", "copies": 3.0, "project": "Shop", "labels": map[string]any{"team": "web"}, "health": map[string]any{"readiness": map[string]any{"path": "/ready"}}}, "container/api created\n"},
		{[]string{"container", "edit", "api", "--copies", "5", "--label", "team-"}, "PATCH ws/infra/container/api",
			map[string]any{"kind": "container", "name": "api", "copies": 5.0, "labels": map[string]any{"team": ""}}, "container/api updated\n  ~ copies: 1 -> 5\n"},
		{[]string{"container", "edit", "api", "--copies", "5", "--dry-run"}, "PATCH ws/infra/container/api?dryRun=1", map[string]any{"kind": "container", "name": "api", "copies": 5.0}, "container/api updated\n  ~ copies: 1 -> 5\n"},
		// The name of the line is the one that counts, and flags win over the file.
		{[]string{"container", "create", "api", "-f", dir + "/api.yaml", "--port", "8080", "--label", "c=d", "--project", "none", "-d"}, "POST ws/infra/container",
			map[string]any{"kind": "container", "name": "api", "image": "api:1", "port": []any{"8080"}, "project": "none", "labels": map[string]any{"c": "d"}}, "container/api created\n"},
		// A file with just the fields to change.
		{[]string{"container", "edit", "api", "-f", dir + "/fields.yaml"}, "PATCH ws/infra/container/api", map[string]any{"kind": "container", "name": "api", "copies": 5.0}, "container/api updated\n  ~ copies: 1 -> 5\n"},
		{[]string{"network", "create", "backend"}, "POST ws/infra/network", map[string]any{"kind": "network", "name": "backend"}, "network/backend created\n"},
	} {
		out, _, err := run(t, c.args...)
		if err != nil || out != c.out {
			t.Errorf("%v: %q %v", c.args, out, err)
			continue
		}
		if got := srv.sent(t, c.what); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v sent\n%v, want\n%v", c.args, got, c.want)
		}
	}
	// Without -d it is followed until it works.
	for _, verb := range []string{"create", "run"} { // the second is only another name for it
		if out, _, err := run(t, "container", verb, "api", "--image", "api:1"); err != nil || !strings.HasPrefix(out, "container/api created\nit works: 2/2 ready\n") {
			t.Errorf("container %s, followed: %q %v", verb, out, err)
		}
	}
	for want, args := range map[string][]string{
		`--label "team": write KEY=value`:       {"container", "edit", "api", "--label", "team"},
		"say what to change (flags, --set or -": {"container", "edit", "api"},
		"the file has 2 resources, and this co": {"container", "edit", "api", "-f", dir + "/two.yaml"},
		"the file has 0 resources":              {"container", "edit", "api", "-f", dir + "/none.json"},
		"describes a domain, not a container":   {"container", "edit", "api", "-f", dir + "/domain.yaml"},
		"document 1: ":                          {"container", "edit", "api", "-f", dir + "/broken.yaml"},
		"no such file":                          {"container", "edit", "api", "-f", dir + "/nope.yaml"},
		"copies":                                {"container", "edit", "api", "--copies", "many"},
		"=":                                     {"container", "edit", "api", "--set", "copies"},
	} {
		srv.took()
		if _, _, err := run(t, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %s", args, err, want)
		}
		if got := srv.took(); len(got) != 0 {
			t.Errorf("%v asked %v", args, got)
		}
	}
	srv.answers["PATCH ws/infra/container/api"] = []string{refusing(400, "copies: at most 50")}
	if _, _, err := run(t, "container", "edit", "api", "--copies", "500"); err == nil || err.Error() != "copies: at most 50" {
		t.Errorf("refused: %v", err)
	}
}

// Without anything to change, edit opens the resource in the person's editor:
// what was taken out of it is removed.
func TestEditInTheEditor(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/infra/container/api": apiNow, "PATCH ws/infra/container/api": `{"kind":"container","name":"api","action":"updated"}`})
	dir := inFolder(t, map[string]string{"edit.sh": `[ -z "$BROKEN" ] || exit 3
grep -v "^port:\|team: web\|^labels:" "$2" > "$2.new"
[ -z "$TWO" ] || echo "---
kind: network" >> "$2.new"
echo "copies: $1" >> "$2.new"
mv "$2.new" "$2"
`})
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "sh "+filepath.Join(dir, "edit.sh")+" 4")
	t.Setenv("TMPDIR", dir)
	noTerminal(t)
	if _, _, err := run(t, "container", "edit", "api"); err == nil || !strings.Contains(err.Error(), "say what to change (flags, --set or -f FILE)") {
		t.Errorf("a script: %v", err)
	}
	atTerminal(t)
	if out, _, err := run(t, "container", "edit", "api"); err != nil || out != "container/api updated\n" {
		t.Errorf("%q %v", out, err)
	}
	want := map[string]any{"kind": "container", "name": "api", "project": "Shop", "labels": map[string]any{"team": ""}, "image": "api:1", "port": nil, "copies": 4.0}
	if got := srv.sent(t, "PATCH ws/infra/container/api"); !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v\nwant %v", got, want)
	}
	if left := onDisk(t, dir); len(left) != 1 {
		t.Errorf("the file edited was left behind: %v", left)
	}
	srv.took()
	for want, with := range map[string]string{"the editor ended with an error: exit status 3": "BROKEN", "the file has 2 resources": "TWO"} {
		t.Setenv(with, "1")
		if _, _, err := run(t, "container", "edit", "api"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", with, err)
		}
		os.Unsetenv(with)
	}
	if got := srv.took(); slices.Contains(got, "PATCH ws/infra/container/api") {
		t.Error("what went wrong was sent")
	}
}

// The examples of the help are right for each kind: its fields take them.
func TestExamplesOfKindsFitThem(t *testing.T) {
	var kind resource.Kind
	tried := 0
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		var o resource.Object
		if b, _ := io.ReadAll(r.Body); r.Method != "GET" {
			if err := json.Unmarshal(b, &o); err != nil {
				t.Errorf("sent %q: %v", b, err)
			}
			tried++
			if why := (fileObject{Object: o}).mistake(); why != "" {
				t.Errorf("an example of %s is wrong: %s\n%s", kind.Name, why, b)
			}
		}
		_, _ = fmt.Fprintf(w, `{"kind":%q,"name":%q,"action":"created"}`, o.Kind, o.Name)
	})
	for _, kind = range resource.Kinds() {
		s := samples[kind.Name]
		if s.name == "" || len(s.create) == 0 || kind.Edit != (len(s.edit) > 0) && len(kind.Fields) > 0 {
			t.Errorf("%s has no example of a name, create or edit: %+v", kind.Name, s)
		}
		for verb, list := range map[string][]string{"create": s.create, "edit": s.edit} {
			for _, line := range list {
				line, _, _ = strings.Cut(line, "   #")
				words := shellWords(line)
				if len(words) == 1 && verb == "edit" || slices.Contains(words, "-f") { // in an editor; from a file
					continue
				}
				words, _ = cutAt(words, "<")
				atTerminal(t, "x")
				if _, _, err := run(t, append([]string{kind.Name, verb}, append(words, "--dry-run")...)...); err != nil {
					t.Errorf("capibox %s %s %s: %v", kind.Name, verb, line, err)
				}
			}
		}
		for name := range s.actions {
			if !slices.ContainsFunc(kind.Actions, func(a resource.Action) bool { return a.Name == name }) {
				t.Errorf("%s has an example of %s, which is not one of its actions", kind.Name, name)
			}
		}
	}
	if tried < 30 {
		t.Errorf("only %d examples were tried", tried)
	}
}

// cutAt is what comes before a word, and whether it is there.
func cutAt(words []string, word string) ([]string, bool) {
	if i := slices.Index(words, word); i >= 0 {
		return words[:i], true
	}
	return words, false
}

// A container is deleted after its name is typed again, and the domains that
// would lead nowhere are told before.
func TestKindDelete(t *testing.T) {
	srv := play(t, map[string]string{"DELETE ws/infra/container/api": `{"kind":"container","name":"api","action":"deleted","domains":["shop.example.com"]}`,
		"DELETE ws/infra/volume/data": `{"kind":"volume","name":"data","action":"deleted"}`})
	atTerminal(t, "api", "api ", "nope", "data")
	out, errOut, err := run(t, "container", "delete", "api")
	if err != nil || !strings.HasPrefix(out, "container/api deleted\n") || !strings.HasPrefix(errOut, "shop.example.com leads to it") || !strings.Contains(errOut, `This deletes container "api" for good. Type its name to go on: `) {
		t.Errorf("%q %q %v", out, errOut, err)
	}
	if got := srv.took(); !slices.Equal(got, []string{"DELETE ws/infra/container/api?dryRun=1", "DELETE ws/infra/container/api"}) {
		t.Errorf("asked %v", got)
	}
	if _, _, err := run(t, "container", "rm", "api"); err != nil {
		t.Errorf("a space after the name: %v", err)
	}
	srv.took()
	if _, _, err := run(t, "volume", "delete", "data"); err == nil || err.Error() != "nothing was deleted" {
		t.Errorf("another name typed: %v", err)
	}
	if got := srv.took(); len(got) != 0 {
		t.Errorf("deleted anyway: %v", got)
	}
	if out, _, err := run(t, "volume", "delete", "data"); err != nil || out != "volume/data deleted\n" {
		t.Errorf("a volume: %q %v", out, err)
	}
	srv.took()
	if _, errOut, err := run(t, "container", "delete", "api", "--yes"); err != nil || strings.Contains(errOut, "Type its name") {
		t.Errorf("--yes: %q %v", errOut, err)
	}
	if _, errOut, err := run(t, "container", "delete", "api", "--dry-run"); err != nil || errOut != "" {
		t.Errorf("--dry-run: %q %v", errOut, err)
	}
	if got := srv.took(); !slices.Equal(got, []string{"DELETE ws/infra/container/api", "DELETE ws/infra/container/api?dryRun=1"}) {
		t.Errorf("asked %v", got)
	}
	noTerminal(t)
	if _, _, err := run(t, "volume", "delete", "data"); err == nil || !strings.Contains(err.Error(), "add --yes to delete without a terminal") {
		t.Errorf("a script: %v", err)
	}
	srv.answers["DELETE ws/infra/container/api"] = []string{refusing(404, `container "api" not found in this workspace`)}
	for _, args := range [][]string{{"container", "delete", "api"}, {"container", "delete", "api", "--yes"}} {
		if _, _, err := run(t, args...); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("%v of one that is not there: %v", args, err)
		}
	}
}

func TestKindLogs(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/infra/container/api/logs": "one", "GET ws/infra/job/backup/logs": "two", "POST ws/infra/job/backup/actions/logs": `{"run":"r1","status":"failed","output":"two"}`})
	for _, c := range []struct{ args, asked, out string }{
		{"container logs api", "GET ws/infra/container/api/logs?tail=200", "one"},
		{"container logs api -f --tail 5 --copy api-1", "GET ws/infra/container/api/logs?copy=api-1&follow=1&tail=5", "one"},
		{"job logs backup --run r1", "GET ws/infra/job/backup/logs?run=r1&tail=200", "two"},
	} {
		if out, _, err := run(t, strings.Fields(c.args)...); err != nil || out != c.out {
			t.Errorf("capibox %s: %q %v", c.args, out, err)
		}
		if got := srv.took(); !slices.Equal(got, []string{c.asked}) {
			t.Errorf("capibox %s asked %v", c.args, got)
		}
	}
	if out, _, err := run(t, "job", "logs", "backup", "--run", "r1", "-o", "json"); err != nil || !strings.Contains(out, `"status": "failed"`) {
		t.Errorf("for programs: %q %v", out, err)
	}
	if got := srv.sent(t, "POST ws/infra/job/backup/actions/logs"); !reflect.DeepEqual(got, map[string]any{"args": map[string]any{"run": "r1", "tail": 200.0}}) {
		t.Errorf("sent %v", got)
	}
	srv.answers["GET ws/infra/container/api/logs"] = []string{refusing(404, "no copy runs")}
	if _, _, err := run(t, "container", "logs", "api"); err == nil || err.Error() != "no copy runs" {
		t.Errorf("nothing to show: %v", err)
	}
}

// exec and shell end with the exit code of what ran.
func TestExecEndsWithItsCode(t *testing.T) {
	var asked map[string]any
	joinedServer(t, map[string]inContainer{
		"infra/container/api/exec": func(start map[string]any, _ io.Reader, out, errOut io.Writer) (int, error) {
			asked = start
			_, _ = io.WriteString(errOut, "careful\n")
			_, err := io.WriteString(out, "done\n")
			return 4, err
		},
		"infra/container/api/shell": func(start map[string]any, _ io.Reader, _, _ io.Writer) (int, error) {
			asked = start
			return 5, nil
		},
		"containers/web-1/shell": func(start map[string]any, _ io.Reader, _, _ io.Writer) (int, error) {
			asked = start
			return 6, nil
		},
	})
	code := exitCode(t)
	typeIn(t, "")
	out, errOut, err := run(t, "container", "exec", "api", "--copy", "api-1", "-u", "app", "-w", "/app", "-e", "A=1", "--", "ls", "-la")
	if err != nil || *code != 4 || out != "done\n" || !strings.HasSuffix(errOut, "careful\n") {
		t.Errorf("exec: ended with %d, %v, %q %q", *code, err, out, errOut)
	}
	if want := (map[string]any{"cmd": []any{"ls", "-la"}, "user": "app", "workDir": "/app", "env": map[string]any{"A": "1"}}); !reflect.DeepEqual(asked, want) {
		t.Errorf("exec sent %v", asked)
	}
	for _, c := range []struct {
		args string
		code int
	}{{"container shell api -u app -- bash -l", 5}, {"container exec -it api -u app -- bash -l", 5}, {"running exec -it web-1 -u app -- bash -l", 6}} {
		*code = 0
		if _, _, err := run(t, strings.Fields(c.args)...); err != nil || *code != c.code || asked["user"] != "app" || !reflect.DeepEqual(asked["cmd"], []any{"bash", "-l"}) {
			t.Errorf("capibox %s: ended with %d, %v, sent %v", c.args, *code, err, asked)
		}
	}
}

// port-forward opens a port here that reaches one of the container.
func TestPortForward(t *testing.T) {
	asked := make(chan string, 4)
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/port-forward") {
			_, _ = io.WriteString(w, apiNow)
			return
		}
		asked <- r.URL.RequestURI()
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, data, err := conn.Read(r.Context())
		if err == nil {
			_ = conn.Write(r.Context(), websocket.MessageBinary, append([]byte("echo "), data...))
		}
		conn.Close(websocket.StatusNormalClosure, "")
	})
	// The command takes a port that is free, and says which.
	heard, says := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		said := bufio.NewReader(heard)
		line, err := said.ReadString('\n')
		if err != nil {
			return // it ended before
		}
		go io.Copy(io.Discard, said)
		defer func() { // what Ctrl+C does
			me, _ := os.FindProcess(os.Getpid())
			_ = me.Signal(os.Interrupt)
		}()
		here, _, _ := strings.Cut(strings.TrimPrefix(line, "Forwarding "), " ")
		conn, err := net.Dial("tcp", here)
		if err != nil {
			t.Errorf("it said %q: %v", line, err)
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "hello\n")
		if answer, err := bufio.NewReader(conn).ReadString('\n'); answer != "echo hello\n" {
			t.Errorf("through the port: %q %v", answer, err)
		}
	}()
	if _, _, err := runHeard(t, says, "container", "port-forward", "api", "0:8080"); err != nil {
		t.Errorf("ended with %v", err)
	}
	says.Close()
	<-done
	select {
	case got := <-asked:
		if !strings.HasSuffix(got, "/infra/container/api/port-forward?port=8080") {
			t.Errorf("asked %s", got)
		}
	default:
		t.Error("nothing went through")
	}
	for args, want := range map[string]string{"api web": `"web": write PORT or LOCAL:PORT`, "api 1:0": `"1:0": write PORT or LOCAL:PORT`, "api 999999:80": "invalid port"} {
		if _, _, err := run(t, append([]string{"container", "port-forward"}, strings.Fields(args)...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("port-forward %s: %v", args, err)
		}
	}
	play(t, map[string]string{"GET ws/infra/container/nope": refusing(404, "there is no container nope")})
	if _, _, err := run(t, "container", "port-forward", "nope", "8080"); err == nil || err.Error() != "there is no container nope" {
		t.Errorf("a name that is not there: %v", err)
	}
}
