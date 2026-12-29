package workload

import (
	"cmp"
	"context"
	"time"

	"github.com/capikit/capibox/internal/domain"
)

// runLook is how often a run somebody waits for is looked at.
const runLook = 300 * time.Millisecond

// WaitRun waits until a run of a job ends (the last attempt, of one that is
// tried again) and answers with it. id is the run, or empty for the latest.
// When ctx ends first the answer is the run as it is, with the error of ctx.
func (m *Desk) WaitRun(ctx context.Context, ws, job, id string) (domain.JobRun, error) {
	j, err := m.store.Job(ctx, ws, job)
	if err != nil {
		return domain.JobRun{}, err
	}
	if id == "" {
		last, err := m.store.JobRuns(ctx, j.ID, 1)
		if err != nil {
			return domain.JobRun{}, err
		}
		if len(last) == 0 {
			return domain.JobRun{}, domain.Invalid("run", "the job "+j.Name+" never ran")
		}
		id = last[0].ID
	}
	var seen domain.JobRun
	for {
		run, err := m.store.JobRun(ctx, j.ID, id)
		switch {
		case ctx.Err() != nil:
			return seen, ctx.Err()
		case err != nil:
			return domain.JobRun{}, err
		}
		seen = run
		if run.Status != "running" {
			if run.RetryAt == nil {
				return run, nil
			}
			if next, err := m.nextAttempt(ctx, run); err == nil && next != "" {
				id = next
			}
		}
		select {
		case <-ctx.Done():
			return seen, ctx.Err()
		case <-time.After(runLook):
		}
	}
}

// nextAttempt is the run that tries a failed one again, empty until it
// starts.
func (m *Desk) nextAttempt(ctx context.Context, failed domain.JobRun) (string, error) {
	runs, err := m.store.JobRuns(ctx, failed.JobID, domain.DefaultJobHistory)
	if err != nil {
		return "", err
	}
	first := cmp.Or(failed.RetryOf, failed.ID)
	for _, r := range runs {
		if r.RetryOf == first && r.Attempt == failed.Attempt+1 {
			return r.ID, nil
		}
	}
	return "", nil
}
