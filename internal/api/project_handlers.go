package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/store"
)

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.DefaultProject(r.Context(), wsID(r)); err != nil { // ensures one exists
		s.fail(w, r, err)
		return
	}
	list, err := s.Store.ListProjects(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.ProjectSummary{}
	}
	writeJSON(w, http.StatusOK, list)
}

type projectInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var in projectInput
	if !decode(w, r, &in) {
		return
	}
	name, err := s.projectName(r, "", deref(in.Name))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &domain.Project{WorkspaceID: wsID(r), Name: name, Description: strings.TrimSpace(deref(in.Description))}
	if err := s.Store.CreateProject(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "project.create", Target: p.ID, TargetName: p.Name, ProjectID: p.ID})
	writeJSON(w, http.StatusCreated, p)
}

// projectName checks the name of a new project, or the new name of the
// project id. Files and commands find a project by its name, so no two of a
// workspace share one.
func (s *Server) projectName(r *http.Request, id, name string) (string, error) {
	name, err := domain.ValidName("name", name)
	if err != nil {
		return "", err
	}
	list, err := s.Store.ListProjects(r.Context(), wsID(r))
	if err != nil {
		return "", err
	}
	for _, p := range list {
		if p.ID != id && strings.EqualFold(p.Name, name) {
			return "", domain.Invalid("name", "the workspace has a project with this name already")
		}
	}
	return name, nil
}

func (s *Server) loadProject(w http.ResponseWriter, r *http.Request) (domain.Project, bool) {
	p, err := s.Store.Project(r.Context(), wsID(r), chi.URLParam(r, "pid"))
	if err != nil {
		s.fail(w, r, err)
		return p, false
	}
	return p, true
}

// getProject returns the project and how many resources of each kind it
// holds.
func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	out, err := s.Store.ProjectSummary(r.Context(), p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	var in projectInput
	if !decode(w, r, &in) {
		return
	}
	if in.Name != nil {
		name, err := s.projectName(r, p.ID, *in.Name)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p.Name = name
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if err := s.Store.UpdateProject(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "project.update", Target: p.ID, TargetName: p.Name, ProjectID: p.ID})
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteProject(r.Context(), p.WorkspaceID, p.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "project.delete", Target: p.ID, TargetName: p.Name, ProjectID: p.ID})
	w.WriteHeader(http.StatusNoContent)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
