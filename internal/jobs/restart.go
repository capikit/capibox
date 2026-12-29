package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/events"
)

// What a restart must not lose: a scheduled run that comes due while the
// server finishes its work, or while it is away, starts when it is back.

// settingOwed is where they are written down.
const settingOwed = "jobs.owed"

// awayLimit: a server that was away for longer was off, not restarting. Its
// schedules go on from now, instead of all its jobs starting at once with it.
const awayLimit = time.Hour

// owed is what a server that stops leaves to do.
type owed struct {
	// Since is when it left: what comes due from then on, nobody starts.
	Since time.Time `json:"since"`
	// Jobs are those whose scheduled run came due before it left.
	Jobs []string `json:"jobs,omitempty"`
}

// settings is implemented by stores that keep the server's own settings.
type settings interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Leaving is called when the server begins to stop, and again when it is
// about to end: schedules start nothing more, and what they would have
// started waits for the server to be back.
func (r *Runner) Leaving(ctx context.Context) {
	r.mu.Lock()
	if r.owes == nil {
		r.owes = &owed{}
		for id := range r.queued {
			r.owes.Jobs = append(r.owes.Jobs, id)
		}
	}
	r.owes.Since = time.Now().UTC()
	r.mu.Unlock()
	r.saveOwed(ctx)
}

// startScheduled starts a scheduled run, or keeps it for when the server is
// back.
func (r *Runner) startScheduled(ctx context.Context, j domain.Job) {
	if r.owe(ctx, j) {
		return
	}
	_, err := r.Launch(ctx, j, "schedule", nil)
	if errors.Is(err, domain.ErrUnavailable) && r.owe(ctx, j) {
		return // it began to stop just now
	}
	if err != nil {
		r.log.Warn("jobs: scheduled run", "job", j.Name, "error", err)
	}
}

// owe keeps a job's scheduled run for when the server is back; false when it
// is not stopping.
func (r *Runner) owe(ctx context.Context, j domain.Job) bool {
	r.mu.Lock()
	leaving := r.owes != nil
	added := leaving && !slices.Contains(r.owes.Jobs, j.ID)
	if added {
		r.owes.Jobs = append(r.owes.Jobs, j.ID)
	}
	r.mu.Unlock()
	if added {
		r.events.Normal(events.ForJob(j), domain.ReasonQueued, "Queued a scheduled run until the server, which is restarting, is back")
		r.saveOwed(ctx)
	}
	return leaving
}

func (r *Runner) saveOwed(ctx context.Context) {
	st, ok := r.store.(settings)
	if !ok {
		return
	}
	r.mu.Lock()
	b, _ := json.Marshal(r.owes)
	r.mu.Unlock()
	if err := st.SetSetting(ctx, settingOwed, string(b)); err != nil {
		r.log.Warn("jobs: write down the scheduled runs that wait for the server", "error", err)
	}
}

// startOwed starts, once each, the scheduled runs the server owes since it
// stopped.
func (r *Runner) startOwed(ctx context.Context) {
	st, ok := r.store.(settings)
	if !ok {
		return
	}
	text, err := st.Setting(ctx, settingOwed)
	if err != nil || text == "" {
		return
	}
	if err := st.SetSetting(ctx, settingOwed, ""); err != nil {
		r.log.Warn("jobs: read the scheduled runs that waited for the server", "error", err)
		return // or they would start again on every restart
	}
	var o owed
	now := time.Now()
	if json.Unmarshal([]byte(text), &o) != nil || now.Sub(o.Since) > awayLimit {
		return
	}
	list, err := r.store.Jobs(ctx, "")
	if err != nil {
		r.log.Warn("jobs: list", "error", err)
		return
	}
	for _, j := range list {
		if j.Schedule == "" || j.Paused {
			continue
		}
		if !slices.Contains(o.Jobs, j.ID) {
			when, err := domain.ParseSchedule(j.Schedule)
			if err != nil || when.Next(o.Since.Local()).After(now) {
				continue
			}
			r.events.Normal(events.ForJob(j), domain.ReasonQueued, "A scheduled run came due while the server was away: starting it now")
		}
		r.startScheduled(ctx, j)
	}
}
