package ctl

import (
	"strings"
	"testing"
)

// Waiting for a container ends well when it works, and as an error that says
// why when it does not; the answer may begin with empty lines.
func TestWait(t *testing.T) {
	code := exitCode(t)
	srv := newRunner(t, "", "", `{"works":true,"state":"ready","summary":"2/2 ready"}`)
	out, _, err := run(t, "container", "wait", "api", "--timeout-sec", "60")
	if err != nil || out != "container/api works: 2/2 ready\n" {
		t.Errorf("one that works: %q %v", out, err)
	}
	if !strings.HasSuffix(srv.path, "/infra/container/api/actions/wait") || !strings.Contains(srv.body, `"timeoutSec":60`) {
		t.Errorf("asked %s %s", srv.path, srv.body)
	}
	newRunner(t, `{"works":false,"state":"failed","problem":"container \"api\": version 2 was refused: it ended with code 1"}`)
	if _, _, err := run(t, "container", "wait", "api"); err == nil || !strings.Contains(err.Error(), "version 2 was refused") {
		t.Errorf("one that does not: %v", err)
	}
	if out, _, err := run(t, "container", "wait", "api", "-o", "json"); err != nil || *code != 1 || !strings.Contains(out, `"works": false`) {
		t.Errorf("as JSON: %q %v, exit code %d", out, err, *code)
	}
	newRunner(t, `{"works":true,"state":"ready","summary":"ended well","run":{"id":"01h2x","status":"success"}}`)
	if out, _, err := run(t, "job", "wait", "backup"); err != nil || out != "job/backup ended well (run 01h2x)\n" {
		t.Errorf("a run: %q %v", out, err)
	}
	newRunner(t, `{"works":false,"state":"failed","problem":"it ended with code 2","run":{"id":"01h2x","status":"error","output":"no space left\n"}}`)
	if _, _, err := run(t, "job", "wait", "backup"); err == nil || err.Error() != "job/backup: it ended with code 2\nno space left" {
		t.Errorf("a run that failed: %v", err)
	}
	newRunner(t, `{"works":true,"state":"ready","summary":"built","build":{"image":"local/shop:latest","status":"ready"}}`)
	if out, _, err := run(t, "build", "wait", "shop"); err != nil || out != "build/shop built: local/shop:latest\n" {
		t.Errorf("a build: %q %v", out, err)
	}
	newRunner(t, `{"works":false,"state":"failed","problem":"no such package","build":{"status":"failed"}}`)
	if _, _, err := run(t, "build", "wait", "shop"); err == nil || err.Error() != "build/shop: no such package" {
		t.Errorf("a build that failed: %v", err)
	}
	newRunner(t, "")
	if _, _, err := run(t, "container", "wait", "api"); err == nil || !strings.Contains(err.Error(), "stopped answering") {
		t.Errorf("no answer: %v", err)
	}
}
