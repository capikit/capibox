package infra

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/container/containertest"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/jobs"
)

func waited(t *testing.T, m *Manager, kind, name string, args map[string]any) Waited {
	t.Helper()
	out, err := m.Act(t.Context(), "ws", kind, name, "wait", args, Opts{})
	w, ok := out.(Waited)
	if err != nil || !ok {
		t.Fatalf("wait for %s/%s: %v %v", kind, name, out, err)
	}
	return w
}

// Who starts a run of a job waits for its end and hears how it went.
func TestWaitForRun(t *testing.T) {
	eng := containertest.Engine(t)
	m, st := objSetup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	m.Jobs = jobs.New(st, eng, quietLog())
	job := func(name string, more map[string]any) {
		t.Helper()
		spec := map[string]any{"image": containertest.Image, "stopTimeoutSec": 1}
		for k, v := range more {
			spec[k] = v
		}
		if _, err := m.Create(ctx, "ws", objOf("job", name, spec), Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, args map[string]any) string {
		t.Helper()
		out, err := m.Act(ctx, "ws", "job", name, "run", args, Opts{})
		r, ok := out.(domain.JobRun)
		if err != nil || !ok {
			t.Fatalf("run %s: %v %v", name, out, err)
		}
		return r.ID
	}
	job("says", map[string]any{"command": []any{"/bin/app", "facts"}, "env": map[string]any{"GREETING": "hi"}})
	if _, err := m.Act(ctx, "ws", "job", "says", "wait", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "never ran") {
		t.Errorf("one that never ran: %v", err)
	}
	// Its own variables, and those of one run only.
	run("says", nil)
	if w := waited(t, m, "job", "says", nil); !w.Works || w.State != resource.StateReady || w.Problem != "" || !strings.Contains(w.Run.Output, "env=hi") {
		t.Errorf("as it is: %+v %+v", w, w.Run)
	}
	id := run("says", map[string]any{"env": map[string]any{"GREETING": "hello"}})
	if w := waited(t, m, "job", "says", map[string]any{"run": id, "timeoutSec": 60}); !w.Works || w.Run.ID != id || !strings.Contains(w.Run.Output, "env=hello") {
		t.Errorf("with variables of its own: %+v %+v", w, w.Run)
	}
	for _, bad := range []any{"A=1", map[string]any{"A B": "x"}, map[string]any{"A": map[string]any{"secret": "s", "key": "k"}}} {
		if _, err := m.Act(ctx, "ws", "job", "says", "run", map[string]any{"env": bad}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("variables %v: %v", bad, err)
		}
	}
	if _, err := m.Act(ctx, "ws", "job", "says", "wait", map[string]any{"run": "none"}, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a run there is not: %v", err)
	}
	if _, err := m.Act(ctx, "ws", "job", "none", "wait", nil, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a job there is not: %v", err)
	}

	job("fails", map[string]any{"command": []any{"/bin/app", "exit"}})
	run("fails", nil)
	if w := waited(t, m, "job", "fails", nil); w.Works || w.State != resource.StateFailed || w.Problem == "" || w.Run.ExitCode != 7 {
		t.Errorf("one that fails: %+v %+v", w, w.Run)
	}
	job("long", map[string]any{"command": []any{"/bin/app", "serve", "9000"}})
	run("long", nil)
	if w := waited(t, m, "job", "long", map[string]any{"timeoutSec": 1}); w.Works || w.State != resource.StateProgressing || w.Problem != tooLate || w.Run.Status != "running" {
		t.Errorf("one that takes longer: %+v", w)
	}
	gone, leave := context.WithCancel(ctx)
	leave()
	if _, err := m.Act(gone, "ws", "job", "long", "wait", nil, Opts{}); err == nil {
		t.Error("nobody waits any more, and it answers")
	}
	if _, err := m.Act(ctx, "ws", "job", "long", "stop", nil, Opts{}); err != nil {
		t.Fatal(err)
	}
	waited(t, m, "job", "long", nil)
}

// A run that is tried again ends with its last attempt.
func TestWaitForLastAttempt(t *testing.T) {
	m, st := objSetup(t)
	ctx := t.Context()
	if _, err := m.Create(ctx, "ws", objOf("job", "again", jobSpec(map[string]any{"retries": 1})), Opts{}); err != nil {
		t.Fatal(err)
	}
	j, err := st.Job(ctx, "ws", "again")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	save := func(r domain.JobRun) domain.JobRun {
		t.Helper()
		r.JobID, r.WorkspaceID, r.Attempts = j.ID, "ws", 2
		r, err := st.SaveJobRun(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := save(domain.JobRun{Status: "error", Error: "no", Attempt: 1, FinishedAt: &now, RetryAt: &now})
	go func() {
		time.Sleep(500 * time.Millisecond)
		save(domain.JobRun{Status: "success", Attempt: 2, RetryOf: first.ID, FinishedAt: &now})
	}()
	if w := waited(t, m, "job", "again", map[string]any{"run": first.ID, "timeoutSec": 20}); !w.Works || w.Run.Attempt != 2 {
		t.Errorf("the last attempt: %+v %+v", w, w.Run)
	}
}

// Who builds an image waits until it is there, or hears why it is not.
func TestWaitForBuild(t *testing.T) {
	m, _ := objSetup(t)
	b := &slowBuilder{release: make(chan struct{})}
	m.Builder = b
	if _, err := m.Create(t.Context(), "ws", objOf("build", "tools", map[string]any{"dockerfile": "FROM alpine:3\n"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if w := waited(t, m, "build", "tools", map[string]any{"timeoutSec": 1}); w.Works || w.State != resource.StateProgressing || w.Problem != tooLate || w.Build.Status != "building" {
		t.Errorf("still building: %+v", w)
	}
	close(b.release)
	if w := waited(t, m, "build", "tools", nil); !w.Works || w.Build.Image != "local/tools:latest" || w.Build.Steps != 2 || !strings.Contains(w.Build.Output, "step 1") {
		t.Errorf("built: %+v %+v", w, w.Build)
	}
	b.err = errors.New("no such package")
	if _, err := m.Act(t.Context(), "ws", "build", "tools", "run", nil, Opts{}); err != nil {
		t.Fatal(err)
	}
	if w := waited(t, m, "build", "tools", nil); w.Works || w.State != resource.StateFailed || !strings.Contains(w.Problem, "no such package") {
		t.Errorf("one that fails: %+v", w)
	}
	if _, err := m.Act(t.Context(), "ws", "build", "none", "wait", nil, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a build there is not: %v", err)
	}
}
