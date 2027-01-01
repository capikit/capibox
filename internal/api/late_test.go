package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/container/containertest"
	"github.com/capikit/capibox/internal/orchestrator"
)

// An answer that takes long gives signs of life, and is still JSON.
func TestAnswerLate(t *testing.T) {
	was := signOfLife
	signOfLife = 10 * time.Millisecond
	t.Cleanup(func() { signOfLife = was })
	ask := func(takes time.Duration, err error) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		answerLate(w, func() (any, error) {
			time.Sleep(takes)
			return map[string]int{"n": 1}, err
		}, func(err error) { writeError(w, http.StatusNotFound, "not_found", err.Error()) },
			func(err error) any { return map[string]string{"problem": err.Error()} })
		return w
	}
	bad := errors.New("it went away")
	for what, c := range map[string]struct {
		w    *httptest.ResponseRecorder
		code int
		says string
		late bool
	}{
		"soon":        {ask(0, nil), 200, `{"n":1}`, false},
		"late":        {ask(80*time.Millisecond, nil), 200, `{"n":1}`, true},
		"an error":    {ask(0, bad), 404, "it went away", false},
		"late, error": {ask(80*time.Millisecond, bad), 200, `{"problem":"it went away"}`, true},
	} {
		body := c.w.Body.String()
		var v any
		if c.w.Code != c.code || !strings.Contains(body, c.says) || json.Unmarshal([]byte(body), &v) != nil || strings.HasPrefix(body, "\n") != c.late {
			t.Errorf("%s: %d %q", what, c.w.Code, body)
		}
	}
}

// Whoever changed a container waits until it works, or hears why it does not.
func TestWaitForContainer(t *testing.T) {
	f := cliInfraServer(t, true)
	admin := os.Getenv("CAPIBOX_TOKEN")
	at := f.server + "/api/v1/workspaces/" + f.ws + "/infra/container"
	send := func(path, body string) (int, string) {
		t.Helper()
		code, out, _ := doReq(t, "POST", at+path, admin, strings.NewReader(body))
		return code, out
	}
	wait := func(name, args string) (w struct {
		Works                   bool
		State, Problem, Summary string
	}) {
		t.Helper()
		code, out := send("/"+name+"/actions/wait", args)
		if err := json.Unmarshal([]byte(out), &w); err != nil || code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, code, out)
		}
		return w
	}
	image := containertest.Image
	if code, out := send("", `{"name":"good","image":"`+image+`","command":["/bin/app","serve","8080"],"port":8080}`); code >= 300 {
		t.Fatalf("create: %d %s", code, out)
	}
	if w := wait("good", `{}`); !w.Works || w.State != "ready" || w.Problem != "" {
		t.Errorf("one that works: %+v", w)
	}
	// A version that was refused and undone before anybody waited for it.
	crashes := orchestrator.CrashLoopRestarts
	orchestrator.CrashLoopRestarts = 1
	t.Cleanup(func() { orchestrator.CrashLoopRestarts = crashes })
	if code, out, _ := doReq(t, "PATCH", at+"/good", admin, strings.NewReader(`{"command":["/bin/app","serve","nowhere"]}`)); code >= 300 {
		t.Fatalf("change: %d %s", code, out)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, out, _ := doReq(t, "GET", at+"/good", admin, nil); strings.Contains(out, `"state":"rolled-back"`) {
			break
		} else if time.Now().After(end) {
			t.Fatalf("it was not undone: %s", out)
		}
	}
	if w := wait("good", `{}`); w.Works || !strings.Contains(w.Problem, "version 2 was refused") || !strings.Contains(w.Problem, "version 1 is back") {
		t.Errorf("one that was undone: %+v", w)
	}
	if code, out := send("/good/actions/stop", `{}`); code >= 300 {
		t.Fatalf("stop: %d %s", code, out)
	}
	if w := wait("good", `{}`); w.Works || !strings.Contains(w.Problem, "turned off") {
		t.Errorf("one that is off: %+v", w)
	}
	if code, out := send("", `{"name":"slow","image":"`+image+`","command":["/bin/app","serve","8080"],"port":8080,"health":{"readiness":{"path":"/none","port":8080}}}`); code >= 300 {
		t.Fatalf("create: %d %s", code, out)
	}
	if w := wait("slow", `{"args":{"timeoutSec":1}}`); w.Works || !strings.Contains(w.Problem, "did not get ready in the time there was") {
		t.Errorf("one that is not ready in time: %+v", w)
	}
	if code, out := send("/nobody/actions/wait", `{}`); code != http.StatusNotFound {
		t.Errorf("one there is not: %d %s", code, out)
	}
}
