package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"github.com/capikit/capibox/internal/domain"
)

// Projects organise what a workspace holds: containers, domains, jobs,
// volumes and the other resources. Names stay unique per workspace whatever
// the project, so moving a resource changes nothing that refers to it by name.

type projectRow struct {
	bun.BaseModel `bun:"table:projects"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Description   string    `bun:",notnull,type:text"`
	CreatedAt     time.Time `bun:",notnull"`
	UpdatedAt     time.Time `bun:",notnull"`
}

func (r *projectRow) toDomain() domain.Project {
	return domain.Project{ID: r.ID, WorkspaceID: r.WorkspaceID, Name: r.Name, Description: r.Description, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// ProjectSummary is a project and how many resources it holds, by kind.
type ProjectSummary struct {
	domain.Project
	Kinds map[string]int `json:"kinds"`
	// Infra is every resource of the project.
	Infra int `json:"infra"`
}

// CountInProject counts the resources of a workspace placed in a project, by
// kind.
func (s *Store) CountInProject(ctx context.Context, workspaceID, projectID string) (map[string]int, error) {
	return countInProject(ctx, s.rd, workspaceID, projectID)
}

func countInProject(ctx context.Context, db bun.IDB, workspaceID, projectID string) (map[string]int, error) {
	out := map[string]int{}
	var rows []struct {
		Kind string
		N    int
	}
	if err := db.NewSelect().Model((*infraResourceRow)(nil)).Column("kind").ColumnExpr("COUNT(*) AS n").
		Where("workspace_id = ? AND project_id = ?", workspaceID, projectID).Group("kind").Scan(ctx, &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Kind] = r.N
	}
	// The kinds with a table of their own say their project there.
	for kind, model := range ownTables {
		n, err := db.NewSelect().Model(model).Where("workspace_id = ? AND project_id = ?", workspaceID, projectID).Count(ctx)
		if err != nil {
			return nil, err
		}
		delete(out, kind)
		if n > 0 {
			out[kind] = int(n)
		}
	}
	return out, nil
}

// ownTables are the kinds of resource kept in a table of their own; the
// others are rows of infra_resources.
var ownTables = map[string]any{"container": (*serviceRow)(nil), "job": (*jobRow)(nil), "build": (*imageBuildRow)(nil)}

func sum(m map[string]int) (n int) {
	for _, v := range m {
		n += v
	}
	return n
}

// ListProjects lists the projects of a workspace, oldest first.
func (s *Store) ListProjects(ctx context.Context, workspaceID string) ([]ProjectSummary, error) {
	var rows []projectRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]ProjectSummary, len(rows))
	for i := range rows {
		var err error
		if out[i], err = s.ProjectSummary(ctx, rows[i].toDomain()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ProjectSummary counts what a project holds.
func (s *Store) ProjectSummary(ctx context.Context, p domain.Project) (ProjectSummary, error) {
	c, err := s.CountInProject(ctx, p.WorkspaceID, p.ID)
	return ProjectSummary{Project: p, Kinds: c, Infra: sum(c)}, err
}

// Project loads a project of a workspace.
func (s *Store) Project(ctx context.Context, workspaceID, id string) (domain.Project, error) {
	var r projectRow
	err := s.rd.NewSelect().Model(&r).Where("id = ? AND workspace_id = ?", id, workspaceID).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// DefaultProject returns the oldest project of a workspace, creating the
// default one when the workspace has none.
func (s *Store) DefaultProject(ctx context.Context, workspaceID string) (domain.Project, error) {
	var r projectRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		locale, err := ownerLocale(ctx, s.rd, workspaceID)
		if err != nil {
			return domain.Project{}, err
		}
		p := domain.Project{WorkspaceID: workspaceID, Name: domain.FirstProjectName(locale)}
		return p, s.CreateProject(ctx, &p)
	}
	return r.toDomain(), err
}

// CreateProject inserts a project.
func (s *Store) CreateProject(ctx context.Context, p *domain.Project) error {
	return createProject(ctx, s.db, p)
}

func createProject(ctx context.Context, db bun.IDB, p *domain.Project) error {
	p.ID = domain.NewID()
	p.CreatedAt, p.UpdatedAt = now(), now()
	_, err := db.NewInsert().Model(&projectRow{ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Description: p.Description,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}).Exec(ctx)
	return err
}

// UpdateProject renames or re-describes a project.
func (s *Store) UpdateProject(ctx context.Context, p domain.Project) error {
	_, err := s.db.NewUpdate().Model((*projectRow)(nil)).Set("name = ?", p.Name).Set("description = ?", p.Description).
		Set("updated_at = ?", now()).Where("id = ? AND workspace_id = ?", p.ID, p.WorkspaceID).Exec(ctx)
	return err
}

// DeleteProject removes a project that holds nothing.
func (s *Store) DeleteProject(ctx context.Context, workspaceID, id string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		c, err := countInProject(ctx, tx, workspaceID, id)
		if err != nil {
			return err
		}
		if sum(c) > 0 {
			return domain.Invalid("project", "move or delete what is in it first ("+domain.CountKinds(c)+")")
		}
		_, err = tx.NewDelete().Model((*projectRow)(nil)).Where("id = ? AND workspace_id = ?", id, workspaceID).Exec(ctx)
		return err
	})
}
