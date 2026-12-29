package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/container/containertest"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/drain"
	"github.com/capikit/capibox/internal/runconfig"
)

func onceJob(cmd ...string) domain.Job {
	return domain.Job{WorkspaceID: "ws", Name: RoleOnce, Image: containertest.Image, TimeoutSec: 30, Network: domain.NetworkDefault, Command: cmd}
}

// heard keeps what a run says and writes.
type heard struct {
	said     []string
	out, err strings.Builder
}

func (h *heard) once(stdin string) Once {
	return Once{Stdin: []byte(stdin), Say: func(s string) { h.said = append(h.said, s) }, Out: func(l container.LogLine) {
		if l.Stream == "stderr" {
			h.err.WriteString(l.Whole())
		} else {
			h.out.WriteString(l.Whole())
		}
	}}
}

// A container that runs once reads what it is given, answers what it writes
// and how it ended, and nothing of it stays.
func TestOnce(t *testing.T) {
	r, st := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rc := runconfig.New()
	rc.Use(sources{"secret/greet": {Data: map[string]string{"greeting": "hello-from-vault"}, Version: 1}}, nil)
	r.UseConfig(rc)
	nothingLeft := func() {
		t.Helper()
		left, _ := r.eng.List(ctx, nil, true)
		if len(left) != 0 {
			t.Errorf("left behind: %+v", left)
		}
	}

	long := strings.Repeat("ação", 40000) + "\nend"
	var h heard
	end, err := r.Once(ctx, onceJob("/bin/app", "copy"), h.once(long))
	if err != nil || end.Code != 0 || end.Took <= 0 || h.out.String() != long {
		t.Fatalf("%+v %v: %d bytes of %d, %q", end, err, h.out.Len(), len(long), h.err.String())
	}
	nothingLeft()

	// Its own exit code is an answer, not an error; secrets reach it.
	h = heard{}
	if end, err = r.Once(ctx, onceJob("/bin/app", "exit"), h.once("")); err != nil || end.Code != 7 {
		t.Fatalf("exit code: %+v %v", end, err)
	}
	j := onceJob("/bin/app", "facts")
	j.SecretEnv = map[string]domain.SecretRef{"GREETING": {Secret: "greet", Key: "greeting"}}
	if end, err = r.Once(ctx, j, h.once("")); err != nil || end.Code != 0 || !strings.Contains(h.out.String(), "env=hello-from-vault") {
		t.Fatalf("secret: %+v %v %q", end, err, h.out.String())
	}
	j.SecretEnv["GREETING"] = domain.SecretRef{Secret: "greet", Key: "missing"}
	if end, err = r.Once(ctx, j, h.once("")); err == nil || end.Code != -1 || !strings.Contains(err.Error(), `no key "missing"`) {
		t.Fatalf("bad reference: %+v %v", end, err)
	}

	// A program that is not in the image says so.
	h = heard{}
	end, err = r.Once(ctx, onceJob("/bin/nope"), h.once(""))
	if said := h.err.String() + h.out.String(); end.Code == 0 || (err == nil && !strings.Contains(said, "/bin/nope")) {
		t.Fatalf("no such program: %+v %v %q", end, err, said)
	}
	nothingLeft()

	// What its time limit or whoever waits ends is stopped and removed.
	j = onceJob("/bin/app", "trap", "15", "0")
	j.TimeoutSec = 1
	h = heard{}
	if end, err = r.Once(ctx, j, h.once("")); !errors.Is(err, ErrTookTooLong) || end.Code != -1 || !strings.Contains(err.Error(), "time limit of 1s") {
		t.Fatalf("time limit: %+v %v", end, err)
	}
	if h.out.Len() == 0 {
		t.Error("what it wrote until then is lost")
	}
	nothingLeft()
	leave, gone := context.WithCancel(ctx)
	o := h.once("")
	o.Out = func(container.LogLine) { gone() }
	if _, err = r.Once(leave, onceJob("/bin/app", "trap", "15", "0"), o); !errors.Is(err, context.Canceled) {
		t.Fatalf("left: %v", err)
	}
	nothingLeft()

	// Nothing of it is kept as a run of a job.
	if list, _ := st.Jobs(ctx, ""); len(list) != 0 {
		t.Errorf("jobs: %+v", list)
	}
}

// It counts in the quota of its workspace and in what the server waits for.
func TestOnceCounts(t *testing.T) {
	g := fakeSetup(t, false, 0, 0)
	ctx := t.Context()
	w := &drain.Work{}
	g.r.UseWork(w)
	if _, err := g.st.SaveQuota(ctx, "ws", domain.Quota{MemoryMB: 512}); err != nil {
		t.Fatal(err)
	}
	big := onceJob("x")
	big.MemoryMB = 1024
	if _, err := g.r.Once(ctx, big, Once{}); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("over the quota: %v", err)
	}
	fits := onceJob("x")
	fits.MemoryMB = 512
	busy := -1
	g.eng.pull = func(_ string, progress container.Progress) error {
		progress("layer %d", 1)
		progress("layer %d", 2)
		busy = w.Busy()
		return nil
	}
	h := heard{}
	end, err := g.r.Once(ctx, fits, h.once(""))
	if err != nil || end.Code != 0 {
		t.Fatalf("%+v %v", end, err)
	}
	if busy != 1 || w.Busy() != 0 {
		t.Errorf("under way: %d while it ran, %d after", busy, w.Busy())
	}
	// Whoever waits hears of the image, and why it did not come.
	if len(h.said) != 2 || h.said[0] != "Pulling image "+fits.Image || !strings.HasPrefix(h.said[1], "Pulled image "+fits.Image) {
		t.Errorf("said: %q", h.said)
	}
	g.eng.pull = func(string, container.Progress) error { return errors.New("not found in the registry") }
	if end, err = g.r.Once(ctx, fits, h.once("")); err == nil || end.Code != -1 || err.Error() != "image "+fits.Image+": not found in the registry" {
		t.Errorf("no such image: %+v %v", end, err)
	}
	w.Drain()
	if _, err := g.r.Once(ctx, fits, Once{}); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("while the server stops: %v", err)
	}
	if _, err := g.r.Launch(ctx, g.job(t, domain.Job{Name: "batch"}), "manual", nil); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("a run while the server stops: %v", err)
	}
}

// One that ran out of memory says so, with its limit, and so does a run of a
// job: its exit code alone (137) tells nobody why.
func TestOutOfMemory(t *testing.T) {
	g := fakeSetup(t, false, 137, 137, 137)
	g.eng.starved = true
	ctx := t.Context()
	j := onceJob("x")
	j.MemoryMB = 32
	if end, err := g.r.Once(ctx, j, Once{}); end.Code != 137 || err == nil || err.Error() != "ran out of memory: its limit is 32 MB" {
		t.Errorf("with a limit: %+v %v", end, err)
	}
	j.MemoryMB = 0
	if end, err := g.r.Once(ctx, j, Once{}); end.Code != 137 || err == nil || err.Error() != "ran out of memory" {
		t.Errorf("without one: %+v %v", end, err)
	}
	batch := g.job(t, domain.Job{Name: "batch", MemoryMB: 64})
	if _, err := g.r.Run(ctx, batch, "manual", nil); err != nil {
		t.Fatal(err)
	}
	if runs := g.runs(t, batch); len(runs) != 1 || runs[0].ExitCode != 137 || runs[0].Error != "ran out of memory: its limit is 64 MB" {
		t.Errorf("a run of a job: %+v", runs)
	}
}
