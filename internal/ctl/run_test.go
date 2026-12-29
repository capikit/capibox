package ctl

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/infra/resource"
)

// runner is a server that runs a container by sending these lines, one by one.
// It keeps the last request.
type runner struct {
	path, body string
	request    map[string]any
}

func newRunner(t *testing.T, lines ...string) *runner {
	t.Helper()
	got := &runner{}
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_, _ = io.WriteString(w, `[{"id":"`+testWorkspace+`","name":"Shop"}]`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got.path, got.body, got.request = r.Method+" "+r.URL.RequestURI(), string(b), nil
		if err := json.Unmarshal(b, &got.request); err != nil {
			t.Errorf("sent %q: %v", b, err)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		for _, l := range lines {
			_, _ = io.WriteString(w, l+"\n")
			_ = http.NewResponseController(w).Flush()
		}
	})
	return got
}

// What the program writes comes out where it wrote it, what the server says
// goes to stderr, and capibox ends with the program's exit code.
func TestRunOnce(t *testing.T) {
	code := exitCode(t)
	srv := newRunner(t, `{"message":"Pulling image alpine:3"}`, `{"stream":"stdout","text":"hi\n"}`, `{"stream":"stderr","text":"careful\n"}`,
		`{"stream":"stdout","text":"no end of line"}`, `{"exitCode":7,"durationMs":812}`)
	out, errOut, err := run(t, "run", "alpine:3", "--env", "GREETING=hi", "--env", "PASSWORD=secret:db/password", "--volumes", "data:/data:ro", "--memory-mb", "256",
		"--cpus", "0.5", "--timeout-sec", "60", "--workdir", "/data", "--user", "1000", "--registry", "ghcr", "--network", "backend", "--name", "hello", "--", "sh", "-c", `echo "$GREETING"`)
	if err != nil || *code != 7 {
		t.Errorf("ended with %d, %v", *code, err)
	}
	if out != "hi\nno end of line" {
		t.Errorf("stdout: %q", out)
	}
	if !strings.HasPrefix(errOut, "→ ") || !strings.HasSuffix(errOut, ", workspace Shop\nPulling image alpine:3\ncareful\n") {
		t.Errorf("stderr: %q", errOut)
	}
	want := map[string]any{"image": "alpine:3", "name": "hello", "command": []any{"sh", "-c", `echo "$GREETING"`}, "env": map[string]any{"GREETING": "hi", "PASSWORD": map[string]any{"secret": "db", "key": "password"}},
		"volumes": []any{"data:/data:ro"}, "memoryMb": 256.0, "cpus": 0.5, "timeoutSec": 60.0, "workDir": "/data", "user": "1000", "registry": "ghcr", "network": "backend"}
	if srv.path != "POST /api/v1/workspaces/"+testWorkspace+"/run" || !reflect.DeepEqual(srv.request, want) {
		t.Errorf("asked %s\n%v\nwant\n%v", srv.path, srv.request, want)
	}
	// The server reads the same fields.
	delete(srv.request, "name")
	if _, err := resource.RunSpec(srv.request); err != nil {
		t.Errorf("the server would refuse it: %v", err)
	}

	*code = 0
	srv = newRunner(t, `{"stream":"stdout","text":"ok\n"}`, `{"exitCode":0,"durationMs":5}`)
	if out, _, err := run(t, "run", "alpine:3"); err != nil || *code != 0 || out != "ok\n" || !reflect.DeepEqual(srv.request, map[string]any{"image": "alpine:3"}) {
		t.Errorf("the image's own command: %q %v, ended with %d, asked %v", out, err, *code, srv.request)
	}
}

// The output is passed on while the program runs, not at its end.
func TestRunPassesOnAsItComes(t *testing.T) {
	exitCode(t)
	read := make(chan struct{})
	covServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"stream":"stdout","text":"first\n"}`+"\n")
		_ = http.NewResponseController(w).Flush()
		select {
		case <-read:
			_, _ = io.WriteString(w, `{"exitCode":0}`+"\n")
		case <-time.After(20 * time.Second):
			t.Error("the first line was not passed on")
		}
	})
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = wr
	defer func() { os.Stdout = old }()
	ended := make(chan error, 1)
	go func() {
		c, err := connect()
		if err == nil {
			_, err = c.runOnce(t.Context(), map[string]any{"image": "alpine:3"})
		}
		wr.Close()
		ended <- err
	}()
	buf := make([]byte, 64)
	n, _ := rd.Read(buf)
	close(read)
	if err := <-ended; err != nil || string(buf[:n]) != "first\n" {
		t.Errorf("%q %v", buf[:n], err)
	}
}

// A container that did not get to its end is an error; one that failed for a
// reason the server knows ends with its code, and the reason is told.
func TestRunThatFails(t *testing.T) {
	for name, c := range map[string]struct {
		lines       []string
		code        int
		err, errOut string
	}{
		"out of time":     {[]string{`{"stream":"stdout","text":"working\n"}`, `{"exitCode":-1,"durationMs":1000,"error":"stopped at its time limit of 1s"}`}, 0, "stopped at its time limit of 1s", ""},
		"no such image":   {[]string{`{"message":"Pulling image nope:1"}`, `{"error":"there is no image nope:1"}`}, 0, "there is no image nope:1", ""},
		"its disk filled": {[]string{`{"exitCode":137,"error":"stopped: the volume data is full"}`}, 137, "", "stopped: the volume data is full\n"},
		"cut in half":     {[]string{`{"stream":"stdout","text":"working\n"}`}, 0, "the server stopped answering before the container ended", ""},
		"not an answer":   {[]string{`<html>`}, 0, "the server stopped answering before the container ended", ""},
	} {
		code := exitCode(t)
		covServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, strings.Join(c.lines, "\n")) })
		_, errOut, err := run(t, "run", "alpine:3")
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want %q", name, err, c.err)
		}
		if *code != c.code || !strings.HasSuffix(errOut, c.errOut) {
			t.Errorf("%s: ended with %d and said %q", name, *code, errOut)
		}
	}
	// Refused before it starts.
	play(t, map[string]string{"POST ws/run": refusing(403, "your role only reads")})
	if _, _, err := run(t, "run", "alpine:3"); err == nil || err.Error() != "not allowed: your role only reads" {
		t.Errorf("refused: %v", err)
	}
}

// Ctrl+C closes the request, which is what ends the container.
func TestRunInterrupted(t *testing.T) {
	for _, args := range [][]string{{"run", "alpine:3", "--", "sleep", "100"}, {"run", "alpine:3", "-o", "json", "--", "sleep", "100"}} {
		code, closed := exitCode(t), make(chan bool, 1)
		covServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				_, _ = io.WriteString(w, "[]")
				return
			}
			_ = http.NewResponseController(w).Flush()
			me, err := os.FindProcess(os.Getpid())
			if err == nil {
				err = me.Signal(os.Interrupt)
			}
			if err != nil {
				t.Error(err)
			}
			select {
			case <-r.Context().Done():
				closed <- true
			case <-time.After(20 * time.Second):
				closed <- false
			}
		})
		_, errOut, err := run(t, args...)
		if err != nil || *code != interrupted || !strings.HasSuffix(errOut, "Interrupted: the server ends the container and removes it.\n") {
			t.Errorf("%v: ended with %d, %v, said %q", args, *code, err, errOut)
		}
		if !<-closed {
			t.Errorf("%v: the request stayed open", args)
		}
	}
}

// --stdin sends what is piped in, as it is; without it nothing is sent.
func TestRunReadsStdin(t *testing.T) {
	exitCode(t)
	srv := newRunner(t, `{"exitCode":0}`)
	const text = "select '<b>' && 1;\nação\n"
	typeIn(t, text)
	if _, _, err := run(t, "run", "postgres:17", "-i", "--", "psql"); err != nil || srv.request["stdin"] != text {
		t.Errorf("sent %q, %v", srv.request["stdin"], err)
	}
	if !strings.Contains(srv.body, "<b>' && 1") {
		t.Errorf("it grew on the way: %s", srv.body)
	}
	typeIn(t, text)
	if _, _, err := run(t, "run", "postgres:17", "--", "psql"); err != nil || strings.Contains(srv.body, "stdin") {
		t.Errorf("not asked to send it: %s %v", srv.body, err)
	}
	typeIn(t, "")
	if _, _, err := run(t, "run", "postgres:17", "--stdin"); err != nil || srv.request["stdin"] != "" {
		t.Errorf("nothing in it: %v %v", srv.request, err)
	}
	// Somebody at a terminal is told what to do.
	typeIn(t, "typed\n")
	atTerminal(t)
	if _, errOut, err := run(t, "run", "postgres:17", "-i"); err != nil || !strings.Contains(errOut, "then Ctrl+D on a line of its own") || srv.request["stdin"] != "typed\n" {
		t.Errorf("at a terminal: %q %v %v", errOut, srv.request, err)
	}

	// What is not text goes as it is too, and comes back so.
	const picture = "\x89PNG\r\n\x1a\n\x00"
	typeIn(t, picture)
	inBase64 := base64.StdEncoding.EncodeToString([]byte(picture))
	srv = newRunner(t, `{"stream":"stdout","text":"`+inBase64+`","encoding":"base64"}`, `{"exitCode":0}`)
	if out, _, err := run(t, "run", "postgres:17", "-i"); err != nil || srv.request["stdin"] != inBase64 || srv.request["stdinEncoding"] != "base64" || out != picture {
		t.Errorf("a picture: %q came back as %q, %v", srv.request["stdin"], out, err)
	}

	srv.path = ""
	typeIn(t, strings.Repeat("a", maxInput+1))
	if _, _, err := run(t, "run", "postgres:17", "-i"); err == nil || !strings.Contains(err.Error(), "standard input has more than 8 MB") || srv.path != "" {
		t.Errorf("too much: %v, sent to %q", err, srv.path)
	}
}

// With -o json or yaml there is one answer, at the end, and nothing else.
func TestRunWhole(t *testing.T) {
	code := exitCode(t)
	srv := newRunner(t, `{"exitCode":3,"stdout":"a\n","stderr":"b\n","durationMs":812,"truncated":true,"error":""}`)
	out, errOut, err := run(t, "run", "alpine:3", "-o", "json", "--", "false")
	var got map[string]any
	if json.Unmarshal([]byte(out), &got) != nil || err != nil || *code != 3 || errOut != "" {
		t.Errorf("ended with %d, %v, wrote %q and %q", *code, err, out, errOut)
	}
	if want := (map[string]any{"exitCode": 3.0, "stdout": "a\n", "stderr": "b\n", "durationMs": 812.0, "truncated": true}); !reflect.DeepEqual(got, want) {
		t.Errorf("wrote %v", got)
	}
	if !strings.HasSuffix(srv.path, "/run?wait=1") {
		t.Errorf("asked %s", srv.path)
	}
	*code = 0
	newRunner(t, `{"exitCode":-1,"stdout":"","stderr":"","durationMs":0,"truncated":false,"error":"there is no image nope:1"}`)
	if out, _, err := run(t, "run", "nope:1", "-o", "yaml"); err == nil || err.Error() != "there is no image nope:1" || !strings.Contains(out, "error: there is no image nope:1\n") || *code != 0 {
		t.Errorf("one that did not run: %q %v, ended with %d", out, err, *code)
	}
	newRunner(t, `<html>`)
	if _, _, err := run(t, "run", "alpine:3", "-o", "json"); err == nil || !strings.Contains(err.Error(), "unexpected answer") {
		t.Errorf("not an answer: %v", err)
	}
	play(t, map[string]string{"POST ws/run": refusing(400, "memoryMb: at least 4")})
	if _, _, err := run(t, "run", "alpine:3", "-o", "json"); err == nil || err.Error() != "memoryMb: at least 4" {
		t.Errorf("refused: %v", err)
	}
}

// What is typed wrong is said before anything is asked of a server.
func TestRunTypedWrong(t *testing.T) {
	scratch(t)
	for args, want := range map[string]string{
		"run":                           "name the image to run: capibox run alpine:3 -- date",
		"run alpine:3 ls -la":           "the command to run goes after --, as in capibox run alpine:3 -- ls ...",
		"run alpine:3 -o table":         `unknown output "table": use json or yaml`,
		"run alpine:3 --memory-mb much": "memoryMb",
		"run alpine:3 --nope":           "unknown flag: --nope",
		"run alpine:3 --schedule daily": "unknown flag: --schedule",
	} {
		if _, _, err := run(t, strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("capibox %s: %v, want %q", args, err, want)
		}
	}
	// Its flags are those of a job, but for what is about many runs.
	cmd, job := runCmd(), resource.KindOf("job")
	for _, f := range job.Fields {
		once := slices.ContainsFunc(resource.RunFields(), func(r resource.Field) bool { return r.Name == f.Name }) && f.Name != "image" && f.Name != "command"
		if has := cmd.Flags().Lookup(f.FlagName()) != nil; has != once {
			t.Errorf("--%s is a flag of capibox run: %v", f.FlagName(), has)
		}
	}
}
