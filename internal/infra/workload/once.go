package workload

import (
	"cmp"
	"context"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/jobs"
	"github.com/capikit/capibox/internal/runconfig"
)

// CheckOnce reads the fields of a container that runs once (a job's, without
// those about its runs over time) and refuses what a job with them would be
// refused for, before anything is run.
func (m *Desk) CheckOnce(ctx context.Context, ws, name string, spec map[string]any, userID string) (domain.Job, error) {
	if m.jobs == nil {
		return domain.Job{}, desk.ErrUnavailable
	}
	js, err := resource.RunSpec(spec)
	if err != nil {
		return domain.Job{}, err
	}
	j, err := m.jobIn(ctx, ws, cmp.Or(name, jobs.RoleOnce), js)
	if err != nil {
		return j, err
	}
	j.CreatedBy, j.Once = userID, true
	if err := j.Normalize(); err != nil {
		return j, err
	}
	if err := m.checkJobQuota(ctx, j); err != nil {
		return j, err
	}
	if err := m.checkSecrets(ctx, ws, nil, j.Secrets(), runconfig.OfJob(j)); err != nil {
		return j, err
	}
	return j, m.checkRegistry(ctx, ws, j.Image, j.Registry)
}

// RunOnce runs what CheckOnce read, for whoever waits for it.
func (m *Desk) RunOnce(ctx context.Context, j domain.Job, o jobs.Once) (jobs.Ended, error) {
	return m.jobs.Once(ctx, j, o)
}
