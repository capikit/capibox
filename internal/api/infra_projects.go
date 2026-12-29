package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/capikit/capibox/internal/domain"
)

// Projects across the workspace: the lists of resources take
// ?project=ID|NAME (or ?project=none for what is in no project).

// projectFilter reads ?project= (or the older ?projectId=): all is true when
// the list is not filtered, otherwise id is the project kept ("" = none).
func (s *Server) projectFilter(r *http.Request) (id string, all bool, err error) {
	want := strings.TrimSpace(r.URL.Query().Get("project"))
	if want == "" {
		want = strings.TrimSpace(r.URL.Query().Get("projectId"))
	}
	if want == "" {
		return "", true, nil
	}
	if strings.EqualFold(want, domain.NoProject) {
		return "", false, nil
	}
	p, err := s.projectRef(r.Context(), wsID(r), want)
	return p.ID, false, err
}

// projectRef finds a project of the workspace by id or name.
func (s *Server) projectRef(ctx context.Context, ws, ref string) (domain.Project, error) {
	if p, err := s.Store.Project(ctx, ws, ref); err == nil {
		return p, nil
	}
	list, err := s.Store.ListProjects(ctx, ws)
	if err != nil {
		return domain.Project{}, err
	}
	for _, p := range list {
		if strings.EqualFold(p.Name, ref) {
			return p.Project, nil
		}
	}
	return domain.Project{}, domain.Invalid("project", fmt.Sprintf("no project %q in this workspace", ref))
}
