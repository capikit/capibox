package jobs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/drain"
)

// back is the same server after a restart: the same store, a new process.
func (g *fakeRig) back(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r := New(g.st, g.eng, g.r.log)
	endRuns(t, r)
	r.UseEvents(g.rec)
	r.after = g.r.after
	g.r = r
	r.Start(ctx)
}

// A scheduled run that comes due while the server finishes its work starts
// once the server is back, and only once.
func TestScheduledRunsWaitForTheServer(t *testing.T) {
	g := fakeSetup(t, false, 0, 0, 0)
	ctx := t.Context()
	w := &drain.Work{}
	g.r.UseWork(w)
	nightly := g.job(t, domain.Job{Name: "nightly", Schedule: "0 3 * * *"})
	other := g.job(t, domain.Job{Name: "other", Schedule: "0 3 * * *"})
	paused := g.job(t, domain.Job{Name: "paused", Schedule: "0 3 * * *"})
	g.r.Leaving(ctx)
	w.Drain()
	g.r.scheduledRun("ws", nightly.ID)
	g.r.scheduledRun("ws", nightly.ID) // due twice: one run waits
	g.r.scheduledRun("ws", paused.ID)
	if n := g.eng.started(); n != 0 {
		t.Fatalf("%d started while the server stops", n)
	}
	if e := g.reasons(t, nightly)[domain.ReasonQueued]; e.Message == "" {
		t.Error("no event says that it waits")
	}
	paused.Paused = true
	if _, err := g.st.SaveJob(ctx, paused); err != nil {
		t.Fatal(err)
	}
	g.r.Leaving(ctx) // about to end

	g.back(t)
	eventually(t, "the run that waited", func() bool {
		runs := g.runs(t, nightly)
		return len(runs) == 1 && runs[0].Status == "success"
	})
	if len(g.runs(t, other)) != 0 || len(g.runs(t, paused)) != 0 {
		t.Error("a job that was not due, or was paused meanwhile, ran")
	}
	g.back(t) // and no more after another restart
	time.Sleep(50 * time.Millisecond)
	if n := len(g.runs(t, nightly)); n != 1 {
		t.Errorf("%d runs", n)
	}
}

// What came due while the server was away starts when it is back, unless it
// was away for long: then it was off, not restarting.
func TestScheduledRunsWhileAway(t *testing.T) {
	g := fakeSetup(t, false, 0, 0, 0)
	ctx := t.Context()
	often := g.job(t, domain.Job{Name: "often", Schedule: "* * * * *"})
	yearly := g.job(t, domain.Job{Name: "yearly", Schedule: "0 0 1 1 *"})
	leftAt := func(ago time.Duration) {
		b, _ := json.Marshal(owed{Since: time.Now().Add(-ago).UTC()})
		if err := g.st.SetSetting(ctx, settingOwed, string(b)); err != nil {
			t.Fatal(err)
		}
	}
	leftAt(2 * time.Hour)
	g.back(t)
	time.Sleep(50 * time.Millisecond)
	if n := len(g.runs(t, often)); n != 0 {
		t.Fatalf("%d runs after two hours off", n)
	}
	leftAt(3 * time.Minute)
	g.back(t)
	eventually(t, "the run that came due while away", func() bool { return len(g.runs(t, often)) == 1 })
	if n := len(g.runs(t, yearly)); n != 0 && time.Now().YearDay() != 1 {
		t.Errorf("%d runs of a job that was not due", n)
	}
	// What cannot be read is left alone.
	if err := g.st.SetSetting(ctx, settingOwed, "{"); err != nil {
		t.Fatal(err)
	}
	g.back(t)
}

// A scheduled run queued behind another waits for the server too.
func TestQueuedRunWaitsForTheServer(t *testing.T) {
	g := fakeSetup(t, false, -1, 0)
	ctx := t.Context()
	j := g.job(t, domain.Job{Name: "long", Schedule: "0 3 * * *", Concurrency: domain.ConcurrencyQueue})
	run, err := g.r.Launch(ctx, j, "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first run", func() bool { return g.eng.started() == 1 })
	g.r.scheduledRun("ws", j.ID)
	g.r.Leaving(ctx)
	if err := g.r.Stop(ctx, j.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "its end", func() bool { return g.runs(t, j)[0].Status != "running" })
	time.Sleep(50 * time.Millisecond)
	if n := g.eng.started(); n != 1 {
		t.Fatalf("%d started", n)
	}
	g.back(t)
	eventually(t, "the queued run", func() bool { return len(g.runs(t, j)) == 2 })
}
