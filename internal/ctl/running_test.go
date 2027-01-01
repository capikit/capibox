package ctl

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// before is a time so long ago, as the server writes it.
func before(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339Nano) }

// running shows what runs now, one by one, and what each is part of.
func TestRunning(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/containers": oneLine(`[
		{"name":"web-1a2b","image":"nginx:1.27","state":"running","startedAt":"` + before(5*time.Minute+time.Second) + `","labels":{"io.capibox.service":"s1","io.capibox.role":"service"}},
		{"name":"nightly-report-9f3c","image":"alpine:3","state":"paused","startedAt":"` + before(time.Hour+time.Minute) + `","labels":{"io.capibox.job":"j1","io.capibox.role":"job"}},
		{"name":"run-77aa","image":"alpine:3","state":"running","labels":{"io.capibox.role":"run"}},
		{"name":"old-1111","image":"alpine:3","state":"exited","exitCode":3,"labels":{"io.capibox.service":"s2"}}]`)})
	out, _, err := run(t, "running")
	want := []string{"NAME IMAGE STATE FOR STARTED", "web-1a2b nginx:1.27 running container/web 5m ago", "nightly-report-9f3c alpine:3 paused job/nightly-report 1h ago", "run-77aa alpine:3 running runs once -"}
	var got []string
	for _, l := range lines(out) {
		got = append(got, flat(l))
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%v\n%s", err, out)
	}
	for _, args := range [][]string{{"running", "--all"}, {"running", "list", "-a"}, {"ps", "ls", "-a"}} {
		if out, _, err := run(t, args...); err != nil || !strings.Contains(flat(out), "old-1111 alpine:3 exited (3) container/old -") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if out, _, err := run(t, "running", "-o", "json"); err != nil || strings.Contains(out, "old-1111") || !strings.Contains(out, `"name": "web-1a2b"`) {
		t.Errorf("json: %v\n%s", err, out)
	}
	srv.answers["GET ws/containers"] = []string{refusing(503, "no engine")}
	if _, _, err := run(t, "running"); err == nil || err.Error() != "no engine" {
		t.Errorf("without an engine: %v", err)
	}
}

// What is done to one of them, by its name in the list.
func TestRunningActions(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/containers/web-1a2b/logs": `[{"stream":"stdout","text":"hello"},{"stream":"stderr","text":"careful"}]`,
		"POST ws/containers/web-1a2b/stop": `{}`, "POST ws/containers/web-1a2b/start": `{}`, "DELETE ws/containers/web-1a2b": `{}`})
	for _, c := range []struct{ args, asked, out string }{
		{"running logs web-1a2b --tail 50", "GET ws/containers/web-1a2b/logs?tail=50", "hello\n"},
		{"running stop web-1a2b", "POST ws/containers/web-1a2b/stop", "web-1a2b stopped\n"},
		{"running start web-1a2b", "POST ws/containers/web-1a2b/start", "web-1a2b started\n"},
		{"running delete web-1a2b", "DELETE ws/containers/web-1a2b", "web-1a2b removed\n"},
		{"running rm web-1a2b", "DELETE ws/containers/web-1a2b", "web-1a2b removed\n"},
	} {
		out, errOut, err := run(t, strings.Fields(c.args)...)
		if got := srv.took(); err != nil || out != c.out || !slices.Equal(got, []string{c.asked}) {
			t.Errorf("capibox %s: %v, wrote %q, asked %v", c.args, err, out, got)
		}
		if strings.Contains(c.args, "logs") != (errOut == "careful\n") {
			t.Errorf("capibox %s said %q", c.args, errOut)
		}
	}
	for _, args := range []string{"running logs gone", "running stop gone", "running start gone", "running delete gone"} {
		srv := play(t, nil)
		for _, what := range []string{"GET ws/containers/gone/logs", "POST ws/containers/gone/stop", "POST ws/containers/gone/start", "DELETE ws/containers/gone"} {
			srv.answers[what] = []string{refusing(404, "there is no container gone")}
		}
		if _, _, err := run(t, strings.Fields(args)...); err == nil || err.Error() != "there is no container gone" {
			t.Errorf("capibox %s: %v", args, err)
		}
	}
	if _, _, err := run(t, "running", "exec", "web-1a2b", "-t", "--env", "A=1", "--", "sh"); err == nil || !strings.Contains(err.Error(), "-t does not take --workdir or --env") {
		t.Errorf("-t with a variable: %v", err)
	}
}

// someEvents are what the server keeps, the newest first.
func someEvents() string {
	return oneLine(`[{"kind":"job","objectName":"nightly","type":"warning","reason":"Failed","message":"exit code 1","count":7,"firstSeen":"` + before(3*time.Hour) + `","lastSeen":"` + before(90*time.Second) + `"},
		{"kind":"container","objectName":"web","type":"normal","reason":"Started","message":"copy web-1a2b started","count":1,"firstSeen":"` + before(72*time.Hour) + `","lastSeen":"` + before(72*time.Hour) + `"}]`)
}

func TestEvents(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/infra/events": someEvents()})
	out, _, err := run(t, "events")
	if err != nil || flat(out) != "LAST TYPE REASON OBJECT COUNT MESSAGE 3d Normal Started container/web 1 copy web-1a2b started 1m Warning Failed job/nightly 7 exit code 1" {
		t.Errorf("%v\n%s", err, out)
	}
	if out, _, err := run(t, "events", "-o", "json"); err != nil || !strings.Contains(out, `"kind": "container"`) || strings.Contains(out, "application") {
		t.Errorf("json: %v\n%s", err, out)
	}
	srv.took()
	if _, _, err := run(t, "events", "--kind", "Jobs", "--warnings", "--limit", "5"); err != nil {
		t.Error(err)
	}
	if got := srv.took(); !slices.Equal(got, []string{"GET ws/infra/events?kind=job&limit=5&type=warning"}) {
		t.Errorf("asked %v", got)
	}
	// Those of one container.
	srv = play(t, map[string]string{"POST ws/infra/container/web/actions/events": someEvents() + "\n[]\n{\"a\":1}"})
	if out, _, err := run(t, "container", "events", "web"); err != nil || flat(out) != "TYPE REASON AGE MESSAGE Normal Started 3d copy web-1a2b started Warning Failed 1m (x7 over 3h) exit code 1" {
		t.Errorf("container events: %v\n%s", err, out)
	}
	if out, _, err := run(t, "container", "events", "web"); err != nil || out != "nothing happened to it lately (events are kept 3 days)\n" {
		t.Errorf("none: %v %q", err, out)
	}
	if _, _, err := run(t, "container", "events", "web"); err == nil || !strings.Contains(err.Error(), "unexpected answer from the server") {
		t.Errorf("not a list: %v", err)
	}
	play(t, map[string]string{"GET ws/infra/events": refusing(500, "broken")})
	if _, _, err := run(t, "events"); err == nil || err.Error() != "broken" {
		t.Errorf("refused: %v", err)
	}
}

// --watch goes on with what happens until Ctrl+C, and asks only for what is
// new.
func TestEventsWatch(t *testing.T) {
	quickly(t)
	asked := 0
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		switch asked {
		case 1:
			_, _ = io.WriteString(w, someEvents())
		case 2:
			since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
			if age := time.Since(since); err != nil || age < time.Minute || age > 5*time.Minute {
				t.Errorf("since %v, %v", since, err)
			}
			_, _ = fmt.Fprintf(w, `[{"kind":"image","objectName":"nginx:1.27","type":"normal","reason":"Pulled","message":"pulled","count":1,"firstSeen":%q,"lastSeen":%q}]`, before(0), before(0))
		case 3: // once: after the command ended, it would end the tests
			me, _ := os.FindProcess(os.Getpid())
			_ = me.Signal(os.Interrupt)
			_, _ = io.WriteString(w, "[]")
		default:
			_, _ = io.WriteString(w, "[]")
		}
	})
	out, _, err := run(t, "events", "-w")
	if got := lines(out); err != nil || len(got) != 4 || flat(got[3]) != "0s Normal Pulled image/nginx:1.27 1 pulled" {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestTop(t *testing.T) {
	srv := play(t, map[string]string{"GET ws/infra/usage": oneLine(`{"available":true,"containers":[
		{"name":"web-1a2b","cpuPercent":12.34,"cpuLimit":0.5,"memoryBytes":134217728,"memoryLimitBytes":268435456},{"name":"db-9f3c","cpuPercent":150,"memoryBytes":2147483648},{"name":"tiny-1","memoryBytes":2048}]}`)})
	out, _, err := run(t, "top")
	if err != nil || flat(out) != "NAME CPU MEMORY web-1a2b 12.3% / 50% 128 MB / 256 MB (50%) db-9f3c 150.0% 2 GB tiny-1 0.0% 2 KB" {
		t.Errorf("%v\n%s", err, out)
	}
	// With nothing to measure, a line says so instead of a table without rows.
	srv.answers["GET ws/infra/usage"] = []string{`{"available":true,"containers":[]}`}
	if out, _, err := run(t, "top"); err != nil || out != "Nothing to measure is running in the workspace Shop (capibox running lists what runs).\n" {
		t.Errorf("nothing runs: %v %q", err, out)
	}
	if out, _, err := run(t, "top", "-o", "json"); err != nil || strings.TrimSpace(out) != "[]" {
		t.Errorf("nothing runs, for programs: %v %q", err, out)
	}
	srv.answers["GET ws/infra/usage"] = []string{`{"available":false,"note":"no cgroups here"}`}
	if _, _, err := run(t, "top"); err == nil || err.Error() != "no cgroups here" {
		t.Errorf("not measured: %v", err)
	}
	if out, _, err := run(t, "top", "-o", "json"); err != nil || strings.TrimSpace(out) != "null" && strings.TrimSpace(out) != "[]" {
		t.Errorf("not measured, for programs: %v %q", err, out)
	}
}

// image build sends the folder without what .dockerignore lists, prints the
// build as it goes and fails when it failed.
func TestImageBuild(t *testing.T) {
	dir := inFolder(t, map[string]string{"Dockerfile": "FROM alpine:3\n", ".dockerignore": "# not these\n\nnode_modules\n*.log\n**/tmp\n!keep.log\n", "app.py": "print(1)", "a.log": "x",
		"node_modules/x/index.js": "x", "src/tmp": "x", "src/main.py": "x", ".git/HEAD": "x", "recipe.yaml": "from: alpine:3\n", "other.docker": "FROM scratch\n"})
	if err := os.Symlink("app.py", filepath.Join(dir, "link.py")); err != nil {
		t.Fatal(err)
	}
	var form map[string][]string
	var sent []string
	answer := "step 1/2\nstep 2/2\nresult: ok\n"
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_, _ = io.WriteString(w, "[]")
			return
		}
		sent = nil
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		form = r.MultipartForm.Value
		if f, _, err := r.FormFile("context"); err == nil {
			gz, err := gzip.NewReader(f)
			if err != nil {
				t.Error(err)
				return
			}
			tr := tar.NewReader(gz)
			for h, err := tr.Next(); err == nil; h, err = tr.Next() {
				sent = append(sent, h.Name+h.Linkname)
			}
		}
		_, _ = io.WriteString(w, answer)
	})
	t.Setenv("VERSION", "1.2")
	out, _, err := run(t, "image", "build", "-t", "local/api:latest", "--build-arg", "VERSION", "--build-arg", "MODE=fast", "--no-cache", dir)
	if err != nil || out != "step 1/2\nstep 2/2\n" {
		t.Errorf("%q %v", out, err)
	}
	if want := []string{".dockerignore", "Dockerfile", "app.py", "link.pyapp.py", "other.docker", "recipe.yaml", "src/", "src/main.py"}; !slices.Equal(sent, want) {
		t.Errorf("sent %v, want %v", sent, want)
	}
	if fmt.Sprint(form) != `map[args:[{"MODE":"fast","VERSION":"1.2"}] dockerfile:[FROM alpine:3`+"\n"+`] name:[api] nocache:[1]]` {
		t.Errorf("the form: %v", form)
	}
	// A version goes beside the name.
	if _, _, err := run(t, "image", "build", "-t", "api:1.5", dir); err != nil || fmt.Sprint(form["name"], form["version"]) != "[api] [1.5]" {
		t.Errorf("-t api:1.5: %v %v", form, err)
	}
	// Another file; a recipe needs no folder.
	if _, _, err := run(t, "image", "build", "-t", "api", "-f", filepath.Join(dir, "other.docker"), dir); err != nil || form["dockerfile"][0] != "FROM scratch\n" {
		t.Errorf("-f: %v %v", form, err)
	}
	if _, _, err := run(t, "image", "build", "-t", "tools", "--recipe", filepath.Join(dir, "recipe.yaml")); err != nil || form["recipe"][0] != "from: alpine:3\n" || len(sent) != 0 {
		t.Errorf("--recipe: %v %v, sent %v", form, err, sent)
	}

	for text, want := range map[string]string{"step 1/2\nresult: error line 2: no such file\n": "line 2: no such file", "step 1/2\n": "the build ended without a result"} {
		answer = text
		if out, _, err := run(t, "image", "build", "-t", "api", dir); err == nil || !strings.HasPrefix(err.Error(), want) || out != "step 1/2\n" {
			t.Errorf("answered %q: %q %v", text, out, err)
		}
	}
	for want, args := range map[string][]string{
		"name the image with -t NAME": {"image", "build", dir},
		"no Dockerfile: ":             {"image", "build", "-t", "x", filepath.Join(dir, "src")},
		"no such file":                {"image", "build", "-t", "x", "--recipe", filepath.Join(dir, "nope")},
	} {
		if _, _, err := run(t, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	play(t, map[string]string{"POST ws/images/build": refusing(403, "your role only reads")})
	if _, _, err := run(t, "image", "build", "-t", "x", dir); err == nil || !strings.Contains(err.Error(), "your role only reads") {
		t.Errorf("refused: %v", err)
	}
}
