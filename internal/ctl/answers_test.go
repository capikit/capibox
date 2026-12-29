package ctl

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/infra/desk"
)

func TestPrintAction(t *testing.T) {
	for _, c := range []struct {
		action string
		out    any
		output string
		want   string
	}{
		{"exec", map[string]any{"output": "hi", "run": "r1"}, "", "hi\n"},
		{"exec", map[string]any{"output": "hi\n"}, "", "hi\n"},
		{"exec", map[string]any{"output": ""}, "", ""},
		{"restart", map[string]any{"message": "restarting"}, "", "restarting\n"},
		{"check", map[string]any{"url": "http://a/", "status": 200, "body": "ok", "note": "a note"}, "", "GET http://a/\na note\nHTTP 200\nok\n"},
		{"request", map[string]any{"status": 404, "body": "nope", "headers": map[string]any{}, "x": 1}, "", "HTTP 404\nnope\n"},
		{"read", map[string]any{"content": "file", "size": 4, "a": 1, "b": 2}, "", "file"},
		{"visits", []any{map[string]any{"id": "r1"}}, "", "- id: r1\n"},
		{"login", map[string]any{"content": "x", "a": 1, "b": 2, "c": 3}, "", "content: x"},
		{"runs", []any{}, "", "it has not run yet\n"},
		{"files", []any{}, "", "nothing in it\n"},
		{"runs", map[string]any{"message": "m"}, "json", `"message": "m"`},
		{"logs", []any{map[string]any{"at": "2026-12-19T04:21:41Z", "ip": "203.0.113.4", "method": "GET", "host": "a.localhost", "path": "/x",
			"status": 404.0, "bytes": 2048.0, "durationMs": 3.0, "service": "web"}}, "", "203.0.113.4 GET a.localhost/x 404 2KB 3ms → web\n"},
		{"logs", []any{}, "", "nobody yet\n"},
		{"usage", []any{}, "", "no requests in that time\n"},
		{"usage", []any{map[string]any{"route": "a.example.com", "requests": 5.0, "errors": 1.0, "clientErrors": 2.0, "bytes": 3.0 * (1 << 20), "avgMs": 4.0, "maxMs": 9.0, "last": "bad"}},
			"", "a.example.com  5         1    2    3 MB  4ms  9ms  bad"},
		{"logs", []any{map[string]any{"line": "x"}}, "", "- line: x\n"},
		{"logs", []any{"x"}, "", "- x\n"},
	} {
		got := printed(t, func() {
			if err := printAction(c.action, c.out, c.output); err != nil {
				t.Error(err)
			}
		})
		if !strings.Contains(got, c.want) || (c.want == "" && got != "") {
			t.Errorf("printAction(%s, %v) = %q, want %q", c.action, c.out, got, c.want)
		}
	}
}

// What a job ran, what a container was and what is in a volume are lists: a
// line for each, that says what somebody looks for.
func TestListsAreTables(t *testing.T) {
	now := time.Now().UTC()
	at := func(back time.Duration) string { return now.Add(-back).Format(time.RFC3339Nano) }
	inOneLine := func(answer string) string { return strings.ReplaceAll(answer, "\n", "") }
	srv := play(t, map[string]string{
		"POST ws/infra/job/backup/actions/runs": inOneLine(`[
			{"id":"r4","status":"running","trigger":"manual","startedAt":"` + at(0) + `","attempt":1,"attempts":1},
			{"id":"r3","status":"success","trigger":"schedule","startedAt":"` + at(2*time.Hour) + `","finishedAt":"` + at(2*time.Hour-90*time.Second) + `","attempt":2,"attempts":3},
			{"id":"r2","status":"error","exitCode":3,"error":"exited with code 3","trigger":"schedule","startedAt":"` + at(3*time.Hour) + `","finishedAt":"` + at(3*time.Hour-time.Second) + `","attempt":1,"attempts":3},
			{"id":"r1","status":"error","exitCode":-1,"error":"there is no image nope:1","trigger":"manual","startedAt":"` + at(4*time.Hour) + `","finishedAt":"` + at(4*time.Hour) + `","attempt":1,"attempts":1}]`),
		"POST ws/infra/container/api/actions/revisions": inOneLine(`[
			{"number":4,"current":true,"state":"complete","createdAt":"` + at(time.Hour) + `","by":"system","changes":["image"],"restoredFrom":2,"reason":"version 3 was not ready within 10m0s"},
			{"number":3,"state":"failed","createdAt":"` + at(2*time.Hour) + `","by":"Ana Lima","changes":["image","env.MODE"],"reason":"no copy was ready within 10m0s"},
			{"number":2,"state":"complete","createdAt":"` + at(3*time.Hour) + `","by":"Ana Lima","changes":["restart"],"reason":"restart"},
			{"number":1,"state":"complete","createdAt":"` + at(4*time.Hour) + `","by":"","changes":[]}]`),
		"POST ws/infra/volume/data/actions/files": `[{"name":"lists","dir":true,"size":0,"modTime":"` + at(time.Hour) + `"},{"name":"prices.txt","dir":false,"size":2048,"modTime":"` + at(2*time.Hour) + `"}]`,
	})
	for args, want := range map[string]string{
		"job runs backup": `RUN  STATE    EXIT  STARTED   TOOK   BY        NOTE
r4   running  -     just now  -      manual    -
r3   success  0     2h ago    1m30s  schedule  try 2 of 3
r2   error    3     3h ago    1s     schedule  try 1 of 3: exited with code 3
r1   error    -     4h ago    0ms    manual    there is no image nope:1
`,
		"container revisions api": `   VERSION  STATE     MADE    BY        WHAT CHANGED
*  4        complete  1h ago  system    back to version 2: version 3 was not ready within 10m0s
   3        failed    2h ago  Ana Lima  image, env.MODE: no copy was ready within 10m0s
   2        complete  3h ago  Ana Lima  restart
   1        complete  4h ago  -         -
`,
		"volume file list data": `NAME        SIZE  CHANGED
lists/      -     1h ago
prices.txt  2 KB  2h ago
`,
	} {
		out, _, err := run(t, strings.Fields(args)...)
		if err != nil || out != want {
			t.Errorf("capibox %s: %v\n%s\nwant:\n%s", args, err, out, want)
		}
		// For programs, all of it.
		if out, _, err := run(t, append(strings.Fields(args), "-o", "json")...); err != nil || !json.Valid([]byte(out)) || !strings.HasPrefix(out, "[") {
			t.Errorf("capibox %s -o json: %v\n%s", args, err, out)
		}
	}
	srv.answers["POST ws/infra/job/backup/actions/runs"] = []string{`{"id":"r1"}`}
	if _, _, err := run(t, "job", "runs", "backup"); err == nil || !strings.Contains(err.Error(), "unexpected answer from the server") {
		t.Errorf("an answer that is not a list: %v", err)
	}
}

// What was started says so, and where to look at it.
func TestStartedSaysWhereToLook(t *testing.T) {
	play(t, map[string]string{"POST ws/infra/job/backup/actions/run": `{"id":"r1","status":"running"}`, "POST ws/infra/build/shop/actions/run": `{"kind":"build","name":"shop"}`})
	for args, want := range map[string]string{
		"job run backup": "job/backup started; what it writes: capibox job logs backup -f\n",
		"build run shop": "build/shop started; what it writes: capibox build logs shop\n",
	} {
		if out, _, err := run(t, strings.Fields(args)...); err != nil || out != want {
			t.Errorf("capibox %s: %q %v", args, out, err)
		}
	}
	if out, _, err := run(t, "job", "run", "backup", "-o", "yaml"); err != nil || out != "id: r1\nstatus: running\n" {
		t.Errorf("for programs: %q %v", out, err)
	}
}

// Templates are a table that says what each asks for, and what one wrote is
// told one thing per line.
func TestTemplatesAreShownPlainly(t *testing.T) {
	list := []any{map[string]any{"template": "blog", "help": "a site", "with": map[string]any{"database": map[string]any{"help": "its database"}}}}
	out := printed(t, func() {
		_ = printAction("templates", list, "")
		_ = printAction("templates", []any{}, "")
		_ = printOutcomes([]outcome{{Kind: "container", Name: "db", Action: "created", DryRun: true, Filled: []desk.Filled{{What: "image", Value: "postgres:17"}, {What: "port", Value: "5432"}}}}, "")
	})
	for _, want := range []string{"TEMPLATE", "--with database=NAME: its database", "this server has no templates",
		"container/db would be created\n  written by the template:\n  image postgres:17\n  port 5432\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// show follows the path: a mark a stop, then what is wrong and what to do.
func TestWhyIsShownPlainly(t *testing.T) {
	answer := func(raw string) string {
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		return printed(t, func() { _ = printAction("why", v, "") })
	}
	got := answer(`{"name":"site","works":false,"summary":"stopped","path":[{"what":"domain","state":"ok","text":"shop.example.com"},{"what":"https","state":"note","text":"off"},{"what":"copies","state":"off","text":"site is turned off"}],
		"solve":{"text":"make it listen"},"lines":["bye"]}`)
	want := "site    OFF    stopped\n\n  Domain     shop.example.com    ok\n  HTTPS      off\n  Copies     site is turned off  OFF\n\nTo solve:  make it listen\n\nThe last lines it wrote:\n  bye\n"
	if got != want {
		t.Errorf("said:\n%s\nwant:\n%s", got, want)
	}
	if got := answer(`{"name":"site","works":false,"summary":"0/1 ready","path":[{"what":"copies","state":"starting","text":"site: 0 of 1"}]}`); !strings.HasPrefix(got, "site    starting    0/1 ready\n") {
		t.Errorf("starting: %q", got)
	}
	if got := answer(`{"name":"site","works":true,"summary":"1/1","path":[]}`); got != "site    works    1/1\n\n" {
		t.Errorf("works: %q", got)
	}
	// An update that was undone is told apart from what works.
	got = answer(`{"name":"site","works":true,"summary":"1/1 ready","path":[{"what":"copies","state":"ok","text":"site: 1 of 1"}],
		"refused":{"version":5,"reason":{"text":"the program ended (exit code 1): no such table"},"lines":["starting","no such table"],"back":4,"now":6}}`)
	want = "site    works    1/1 ready\n\n  Copies     site: 1 of 1  ok\n\nVersion 5 was refused: the program ended (exit code 1): no such table\nVersion 4 is back in its place, as version 6, and works.\n\nThe last lines version 5 wrote:\n  starting\n  no such table\n"
	if got != want {
		t.Errorf("said:\n%s\nwant:\n%s", got, want)
	}
	got = answer(`{"name":"site","works":false,"summary":"0/1 ready","path":[],"lines":["bye"],"refused":{"version":5,"reason":{"text":"no copy was ready within 10m0s"},"back":4,"now":6}}`)
	want = "site    NOT WORKING    0/1 ready\n\n\n\nThe last lines it wrote:\n  bye\n\nVersion 5 was refused: no copy was ready within 10m0s\nVersion 4 is back in its place, as version 6.\n"
	if got != want {
		t.Errorf("said:\n%s\nwant:\n%s", got, want)
	}
	out := printed(t, func() {
		_ = printAction("stop", map[string]any{"kind": "container", "name": "db", "action": "updated"}, "")
		_ = printAction("start", map[string]any{"kind": "container", "name": "db", "action": "unchanged"}, "")
		_ = printOutcomes([]outcome{{Kind: "container", Name: "db", Action: "deleted", Domains: []string{"x.example.com"}}}, "")
	})
	if out != "container/db turned off\ncontainer/db already turned on\ncontainer/db deleted\n  x.example.com leads to it, and will answer nothing until told where to lead\n" {
		t.Errorf("said:\n%s", out)
	}
}
