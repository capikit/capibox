package api

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/container/containertest"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/resource"
)

// oneRun is what a container that runs once answers with ?wait=1.
type oneRun struct {
	ExitCode                       int
	DurationMs                     int64
	Error                          string
	Stdout                         string
	Stderr                         string
	StdoutEncoding, StderrEncoding string
	Truncated                      bool
}

// A container that runs once: what goes in, what comes out, how it ends, who
// may, and that nothing of it stays.
func TestRunOnce(t *testing.T) {
	f := cliInfraServer(t, true)
	admin := os.Getenv("CAPIBOX_TOKEN")
	_, editor := memberOf(t, f, "ed@example.com", domain.RoleEditor)
	_, viewer := memberOf(t, f, "vi@example.com", domain.RoleViewer)
	at := f.server + "/api/v1/workspaces/" + f.ws + "/run"
	ask := func(key, query string, body map[string]any) (int, string) {
		t.Helper()
		b, _ := json.Marshal(body)
		code, out, _ := doReq(t, "POST", at+query, key, strings.NewReader(string(b)))
		return code, out
	}
	run := func(key string, body map[string]any) oneRun {
		t.Helper()
		body["image"] = containertest.Image
		code, out := ask(key, "?wait=1", body)
		var r oneRun
		if err := json.Unmarshal([]byte(out), &r); err != nil || code != http.StatusOK {
			t.Fatalf("%v: %d %s %v", body, code, out, err)
		}
		return r
	}
	app := func(args ...string) []string { return append([]string{"/bin/app"}, args...) }

	if r := run(editor, map[string]any{"command": app("echo", "a", "b")}); r.ExitCode != 0 || r.Stdout != "out: a b\n" || r.Stderr != "err line\n" || r.Error != "" || r.Truncated {
		t.Errorf("both outputs: %+v", r)
	}
	if r := run(editor, map[string]any{"command": app("exit")}); r.ExitCode != 7 || r.Error != "" {
		t.Errorf("an exit code: %+v", r)
	}
	if r := run(editor, map[string]any{"command": app("copy"), "stdin": "one\ntwo"}); r.Stdout != "one\ntwo" || !strings.HasPrefix(r.Stderr, "7 ") {
		t.Errorf("what it reads: %+v", r)
	}
	if r := run(editor, map[string]any{"command": app("cat", "/etc/note"), "files": []map[string]any{{"path": "/etc/note", "content": "hi"}}}); r.Stdout != "/etc/note: hi\n" {
		t.Errorf("a file of its own: %+v", r)
	}
	// What is not text goes and comes in base64.
	picture := "\x89PNG\r\n\x1a\n\x00\xff"
	if r := run(editor, map[string]any{"command": app("copy"), "stdin": base64.StdEncoding.EncodeToString([]byte(picture)), "stdinEncoding": "base64"}); r.StdoutEncoding != "base64" || r.StderrEncoding != "" || r.Stdout != base64.StdEncoding.EncodeToString([]byte(picture)) {
		t.Errorf("a picture: %+v", r)
	}
	// One line longer than any buffer on the way comes whole.
	long := strings.Repeat("x", 300<<10)
	if r := run(editor, map[string]any{"command": app("copy"), "stdin": long}); r.Stdout != long {
		t.Errorf("a long line: %d bytes of %d", len(r.Stdout), len(long))
	}
	if r := run(editor, map[string]any{"command": app("trap", "15", "-1"), "timeoutSec": 1, "stopTimeoutSec": 1}); r.ExitCode != -1 || !strings.Contains(r.Error, "time limit of 1s") {
		t.Errorf("one that does not end: %+v", r)
	}

	// A secret is read by who may read it, and is not in what is recorded.
	if _, err := f.api.Infra.Create(context.Background(), f.ws, resource.Object{Kind: "secret", Name: "key", Spec: map[string]any{"data": map[string]any{"token": "made-up"}}}, infra.Opts{UserID: f.admin.ID}); err != nil {
		t.Fatal(err)
	}
	reads := map[string]any{"command": app("facts"), "env": map[string]any{"GREETING": map[string]any{"secret": "key", "key": "token"}}}
	if r := run(admin, reads); !strings.Contains(r.Stdout, "env=made-up") {
		t.Errorf("a secret: %+v", r)
	}
	if code, out := ask(editor, "?wait=1", reads); code != http.StatusForbidden && code != http.StatusBadRequest || strings.Contains(out, "made-up") {
		t.Errorf("a secret for who may not read it: %d %s", code, out)
	}
	log, err := f.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: f.ws, ActionPrefix: "infra.run"})
	if err != nil || len(log) != 8 || log[0].TargetName != containertest.Image {
		t.Fatalf("recorded: %+v %v", log, err)
	}
	if b, _ := json.Marshal(log); strings.Contains(string(b), "facts") || strings.Contains(string(b), "GREETING") {
		t.Errorf("its command or variables are kept: %s", b)
	}

	// What is wrong with it is said before anything starts.
	for what, c := range map[string]struct {
		key  string
		body map[string]any
		code int
		says string
	}{
		"only looks":       {viewer, map[string]any{"image": containertest.Image}, http.StatusForbidden, "only looks"},
		"no image":         {editor, map[string]any{"command": app("exit")}, http.StatusBadRequest, "image"},
		"on a schedule":    {editor, map[string]any{"image": containertest.Image, "schedule": "0 3 * * *"}, http.StatusBadRequest, "schedule"},
		"not a field":      {editor, map[string]any{"image": containertest.Image, "colour": "red"}, http.StatusBadRequest, "colour"},
		"stdin not text":   {editor, map[string]any{"image": containertest.Image, "stdin": 3}, http.StatusBadRequest, "expected text"},
		"not base64":       {editor, map[string]any{"image": containertest.Image, "stdin": "%", "stdinEncoding": "base64"}, http.StatusBadRequest, "not base64"},
		"another encoding": {editor, map[string]any{"image": containertest.Image, "stdin": "x", "stdinEncoding": "hex"}, http.StatusBadRequest, "stdinEncoding"},
		"too much to read": {editor, map[string]any{"image": containertest.Image, "stdin": strings.Repeat("x", 8<<20+1)}, http.StatusBadRequest, "at most 8 MB"},
	} {
		if code, out := ask(c.key, "", c.body); code != c.code || !strings.Contains(out, c.says) {
			t.Errorf("%s: %d %.200s", what, code, out)
		}
	}

	// Without ?wait=1 it comes as it happens, a line for each thing.
	code, out := ask(editor, "", map[string]any{"image": containertest.Image, "command": app("echo", "now")})
	var kinds []string
	for sc := bufio.NewScanner(strings.NewReader(out)); sc.Scan(); {
		var l struct {
			Stream, Text string
			ExitCode     *int
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("%q: %v", sc.Text(), err)
		}
		if l.ExitCode != nil {
			kinds = append(kinds, fmt.Sprint("end ", *l.ExitCode))
		} else {
			kinds = append(kinds, l.Stream+" "+l.Text)
		}
	}
	if got := strings.Join(kinds, "|"); code != http.StatusOK || (got != "stdout out: now\n|stderr err line\n|end 0" && got != "stderr err line\n|stdout out: now\n|end 0") {
		t.Errorf("as it happens: %d %q", code, got)
	}

	// Whoever asked leaves: it ends with them.
	left := func() []container.Info {
		t.Helper()
		list, err := f.api.Containers.List(context.Background(), map[string]string{container.LabelWorkspace: f.ws}, true)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	ctx, leave := context.WithCancel(context.Background())
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		req, _ := http.NewRequestWithContext(ctx, "POST", at, strings.NewReader(`{"image":"`+containertest.Image+`","command":["/bin/app","trap","15","0"]}`))
		req.Header.Set("Authorization", "Bearer "+editor)
		if res, err := http.DefaultClient.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
	}()
	cliWait(t, "the container", 10*time.Second, func() bool { return len(left()) == 1 })
	leave()
	<-gone
	cliWait(t, "nothing left", 15*time.Second, func() bool { return len(left()) == 0 })
}

// capibox run: the outputs of the program where they belong, its exit code,
// and what is piped in.
func TestRunCommand(t *testing.T) {
	cliInfraServer(t, true)
	has(t, cliOK(t, "run", containertest.Image, "--", "/bin/app", "echo", "hello"), "out: hello", "err line")
	has(t, cliIn(t, "from here", "run", containertest.Image, "--stdin", "--", "/bin/app", "copy"), "from here")
	has(t, cliOK(t, "run", containertest.Image, "-o", "json", "--", "/bin/app", "echo", "x"), `"exitCode": 0`, `"stdout": "out: x\n"`)
	cliFails(t, "schedule", "run", containertest.Image, "--schedule", "0 3 * * *")
}

// Whoever manages secrets learns how to open a database; nobody else, and no
// agent, does.
func TestHowToOpenADatabase(t *testing.T) {
	s := &restSetup{fixture: cliInfraServer(t, false)}
	_, s.editor = memberOf(t, s.fixture, "ed@example.com", domain.RoleEditor)
	owner := os.Getenv("CAPIBOX_TOKEN")
	code, out := s.restDo(t, "POST", "/infra/secret", owner, `{"name":"db","data":{"password":"made-up-word"}}`)
	restWant(t, code, out, 200)
	code, out = s.restDo(t, "POST", "/infra/container", owner,
		`{"name":"db","image":"example.com/db:1","port":5432,"stopped":true,"login":{"type":"postgres","user":"app","database":"shop","secret":"db","key":"password"}}`)
	restWant(t, code, out, 200)

	code, out = s.restDo(t, "POST", "/infra/container/db/actions/login", owner, "")
	restWant(t, code, out, 200, `"type":"postgres"`, `"host":"db"`, `"port":5432`, `"user":"app"`, `"database":"shop"`, `"password":"made-up-word"`)
	code, out = s.restDo(t, "POST", "/infra/container/db/actions/login", s.editor, "")
	restWant(t, code, out, 403, "only an admin or the owner")
	if strings.Contains(out, "made-up-word") {
		t.Error("an editor read it")
	}
	out, err := s.restMCP(t, s.fixture.admin.ID)("resource_action", map[string]any{"kind": "container", "name": "db", "action": "login"})
	restFails(t, out, err, "a password is for a person")

	log := s.restAudit(t, "infra.container.login")
	if len(log) != 1 || log[0].TargetName != "db" {
		t.Fatalf("each time is recorded: %+v", log)
	}
	if b, _ := json.Marshal(log); strings.Contains(string(b), "made-up-word") {
		t.Error("the password is in what is recorded")
	}
}

// A run whose client goes away while it is refused costs nothing: the answer
// is an ordinary error.
func TestRunOnceUnavailable(t *testing.T) {
	s := restServer(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/workspaces/"+s.ws+"/run", strings.NewReader(`{"image":"a"}`))
	r.Header.Set("Authorization", "Bearer "+s.editor)
	s.api.router.ServeHTTP(w, r)
	if w.Code < 400 || !strings.Contains(w.Body.String(), "cannot run containers now") {
		t.Errorf("without an engine: %d %s", w.Code, w.Body)
	}
}
