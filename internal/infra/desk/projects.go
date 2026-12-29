package desk

import (
	"context"
	"fmt"
	"strings"

	"github.com/capikit/capibox/internal/domain"
)

// ProjectRef finds a project of the workspace by id or name and returns its
// id; "" and "none" mean no project.
func (r Records) ProjectRef(ctx context.Context, ws, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.EqualFold(ref, domain.NoProject) {
		return "", nil
	}
	if p, err := r.store.Project(ctx, ws, ref); err == nil {
		return p.ID, nil
	}
	list, err := r.store.ListProjects(ctx, ws)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		if strings.EqualFold(p.Name, ref) {
			return p.ID, nil
		}
		names = append(names, p.Name)
	}
	return "", domain.Invalid("project", fmt.Sprintf("no project %q in this workspace (projects: %s)", ref, strings.Join(names, ", ")))
}

// ProjectName is the name of a project of the workspace ("" for none or
// one that is gone).
func (r Records) ProjectName(ctx context.Context, ws, id string) string {
	if id == "" {
		return ""
	}
	p, err := r.store.Project(ctx, ws, id)
	if err != nil {
		return ""
	}
	return p.Name
}

// CheckProject refuses a project id that is not one of the workspace's.
func (r Records) CheckProject(ctx context.Context, ws, id string) error {
	if id == "" {
		return nil
	}
	if _, err := r.store.Project(ctx, ws, id); err != nil {
		return domain.Invalid("projectId", "unknown project")
	}
	return nil
}
