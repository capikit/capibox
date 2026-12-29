package workload

import (
	"context"
	"fmt"
	"github.com/capikit/capibox/internal/infra/desk"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/runconfig"
)

// SaveService creates a container or replaces its desired state (by
// name); changed is false when nothing differs.
func (m *Desk) SaveService(ctx context.Context, svc domain.Service) (domain.Service, bool, error) {
	if m.orch == nil {
		return svc, false, desk.ErrUnavailable
	}
	var before []string
	cur, getErr := m.orch.Get(ctx, svc.WorkspaceID, svc.Name)
	if getErr == nil {
		svc.CreatedBy = cur.CreatedBy
		if !domain.IsRollback(ctx) { // a rollback brings back the revision's restart as it was
			keepRestart(&svc, cur)
		}
		before = readBy(cur)
	}
	if err := svc.Normalize(); err != nil {
		return svc, false, err
	}
	if err := m.checkSecrets(ctx, svc.WorkspaceID, before, readBy(svc), runconfig.Of(svc)); err != nil {
		return svc, false, err
	}
	if err := m.checkRegistry(ctx, svc.WorkspaceID, svc.Image, svc.Registry); err != nil {
		return svc, false, err
	}
	if err := m.records.CheckProject(ctx, svc.WorkspaceID, svc.ProjectID); err != nil {
		return svc, false, err
	}
	svc.ID = ""
	return m.orch.Apply(ctx, svc)
}

// keepRestart carries the last restart over to a definition that does not
// say (a file or form never does): it is part of the spec hash, so losing
// it would replace every copy again and make an unchanged file "updated".
func keepRestart(svc *domain.Service, cur domain.Service) {
	if svc.RestartedAt == nil {
		svc.RestartedAt = cur.RestartedAt
	}
}

// SaveJob creates or replaces a job (by name) and updates the schedules.
func (m *Desk) SaveJob(ctx context.Context, j domain.Job) (domain.Job, error) {
	var before []string
	cur, getErr := m.store.Job(ctx, j.WorkspaceID, j.Name)
	if getErr == nil {
		j.CreatedBy = cur.CreatedBy
		before = cur.Secrets()
	}
	if err := j.Normalize(); err != nil {
		return j, err
	}
	if err := m.checkJobQuota(ctx, j); err != nil {
		return j, err
	}
	if err := m.checkSecrets(ctx, j.WorkspaceID, before, j.Secrets(), runconfig.OfJob(j)); err != nil {
		return j, err
	}
	if err := m.checkRegistry(ctx, j.WorkspaceID, j.Image, j.Registry); err != nil {
		return j, err
	}
	if err := m.records.CheckProject(ctx, j.WorkspaceID, j.ProjectID); err != nil {
		return j, err
	}
	j.ID = ""
	out, err := m.store.SaveJob(ctx, j)
	if err == nil {
		m.SyncJobs(ctx)
	}
	return out, err
}

// Job returns a job by id or name.
func (m *Desk) Job(ctx context.Context, ws, ref string) (domain.Job, error) {
	return m.store.Job(ctx, ws, ref)
}

// DeleteJob removes a job and its schedule.
func (m *Desk) DeleteJob(ctx context.Context, ws, id string) error {
	if err := m.store.DeleteJob(ctx, ws, id); err != nil {
		return err
	}
	m.SyncJobs(ctx)
	return nil
}

// SyncJobs makes schedule changes take effect.
func (m *Desk) SyncJobs(ctx context.Context) {
	if m.jobs != nil {
		m.jobs.Sync(ctx)
	}
}

// RunJob starts a run of a job, found by name.
func (m *Desk) RunJob(ctx context.Context, ws, name string, env map[string]string) (domain.JobRun, error) {
	if m.jobs == nil {
		return domain.JobRun{}, desk.ErrUnavailable
	}
	j, err := m.store.Job(ctx, ws, name)
	if err != nil {
		return domain.JobRun{}, fmt.Errorf("%w: job %q", domain.ErrNotFound, name)
	}
	return m.jobs.Launch(ctx, j, "manual", env)
}

// Runs returns a job's latest runs, found by name.
func (m *Desk) Runs(ctx context.Context, ws, name string, limit int) ([]domain.JobRun, error) {
	j, err := m.store.Job(ctx, ws, name)
	if err != nil {
		return nil, fmt.Errorf("%w: job %q", domain.ErrNotFound, name)
	}
	return m.store.JobRuns(ctx, j.ID, limit)
}
