package store

import (
	"context"

	"github.com/uptrace/bun"

	"github.com/capikit/capibox/internal/domain"
)

// WorkspaceContents counts what a workspace has in the database. The
// manifests folder is the caller's to add.
func (s *Store) WorkspaceContents(ctx context.Context, id string) (domain.WorkspaceContents, error) {
	return workspaceContents(ctx, s.rd, id)
}

func workspaceContents(ctx context.Context, db bun.IDB, id string) (domain.WorkspaceContents, error) {
	c := domain.WorkspaceContents{Infra: map[string]int{}}
	for to, model := range map[*int]any{&c.Projects: (*projectRow)(nil), &c.Members: (*memberRow)(nil)} {
		n, err := db.NewSelect().Model(model).Where("workspace_id = ?", id).Count(ctx)
		if err != nil {
			return c, err
		}
		*to = int(n)
	}
	var kinds []struct {
		Kind string
		N    int
	}
	if err := db.NewSelect().Model((*infraResourceRow)(nil)).Column("kind").ColumnExpr("COUNT(*) AS n").
		Where("workspace_id = ?", id).Group("kind").Scan(ctx, &kinds); err != nil {
		return c, err
	}
	for _, k := range kinds {
		c.Infra[k.Kind] = k.N
	}
	// A kind with a table of its own may have a row among the resources too
	// (its labels): its table is the one that counts.
	for kind, model := range ownTables {
		n, err := db.NewSelect().Model(model).Where("workspace_id = ?", id).Count(ctx)
		if err != nil {
			return c, err
		}
		delete(c.Infra, kind)
		if n > 0 {
			c.Infra[kind] = int(n)
		}
	}
	return c, nil
}

// ofWorkspace are the tables whose rows say which workspace they are of:
// everything a workspace has in the database. TestDeleteWorkspace fails when
// a new table is missing here.
var ofWorkspace = []any{
	(*apiKeyRow)(nil), (*auditRow)(nil), (*dataKeyRow)(nil), (*imageBuildRow)(nil), (*infraEventRow)(nil), (*infraResourceRow)(nil),
	(*jobRow)(nil), (*jobRunRow)(nil), (*memberRow)(nil), (*oauthGrantRow)(nil), (*projectRow)(nil), (*quotaRow)(nil),
	(*routeAccessRow)(nil), (*serviceRevisionRow)(nil), (*serviceRow)(nil),
}

// DeleteWorkspace deletes a workspace and everything it has in the database.
// It refuses (domain.WorkspaceInUse) while something of it is at work.
func (s *Store) DeleteWorkspace(ctx context.Context, id string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		c, err := workspaceContents(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.InUse() != "" {
			return &domain.WorkspaceInUse{Contents: c}
		}
		if err := deleteWorkspaceRows(ctx, tx, id); err != nil {
			return err
		}
		return deleteOne(ctx, tx.NewDelete().Model((*workspaceRow)(nil)).Where("id = ?", id))
	})
}

// ForgetWorkspace deletes what reached the database for a workspace that no
// longer exists: a schedule that fired while it was being deleted.
func (s *Store) ForgetWorkspace(ctx context.Context, id string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error { return deleteWorkspaceRows(ctx, tx, id) })
}

func deleteWorkspaceRows(ctx context.Context, tx bun.Tx, id string) error {
	for _, m := range ofWorkspace {
		if _, err := tx.NewDelete().Model(m).Where("workspace_id = ?", id).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
