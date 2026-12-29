package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra"
)

// infraStatus tells the UI what this server can run.
func (s *Server) infraStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"engine": "", "limitsNote": s.ContainerNote}
	if s.Containers != nil {
		out["engine"] = s.Containers.Name()
	}
	writeJSON(w, http.StatusOK, out)
}

// infraUsage measures the workspace's running containers and sums them per
// container.
func (s *Server) infraUsage(w http.ResponseWriter, r *http.Request) {
	rep, err := s.Infra.Workloads().Usage(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// infraSummary is the overview of the workspace's infrastructure: every
// kind counted by state, its containers and what failed.
func (s *Server) infraSummary(w http.ResponseWriter, r *http.Request) {
	if s.Infra == nil {
		writeJSON(w, http.StatusOK, infra.Summary{Kinds: map[string]infra.Tally{}, Failed: []infra.Problem{}})
		return
	}
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !all && project == "" {
		project = infra.NoProject
	}
	sum, err := s.Infra.SummaryOf(r.Context(), wsID(r), project)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

// ctrs is the service the container routes use: the infrastructure's, or
// one over the server's engine alone.
func (s *Server) ctrs() *infra.Manager {
	if s.Infra != nil && s.Infra.Engine != nil {
		return s.Infra
	}
	if s.Containers == nil {
		return nil
	}
	return &infra.Manager{Engine: s.Containers}
}

// listContainers shows this workspace's containers: copies, runs of jobs
// and containers that run once.
func (s *Server) listContainers(w http.ResponseWriter, r *http.Request) {
	m := s.ctrs()
	if m == nil {
		writeJSON(w, http.StatusOK, []container.Info{})
		return
	}
	list, err := m.Containers(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) loadContainer(w http.ResponseWriter, r *http.Request) (container.Info, bool) {
	m := s.ctrs()
	if m == nil {
		s.failContainer(w, r, domain.ErrNotFound)
		return container.Info{}, false
	}
	info, err := m.Container(r.Context(), wsID(r), chi.URLParam(r, "cid"))
	if err != nil {
		s.failContainer(w, r, err)
		return container.Info{}, false
	}
	return info, true
}

// failContainer is fail for a route of one container: it names the one that is
// not there. A copy that is replaced has another name.
func (s *Server) failContainer(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, domain.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("there is no container %q in this workspace: another may have taken its place", chi.URLParam(r, "cid")))
}

func (s *Server) containerLogs(w http.ResponseWriter, r *http.Request) {
	m := s.ctrs()
	if m == nil {
		s.failContainer(w, r, domain.ErrNotFound)
		return
	}
	lines, err := m.ContainerLogs(r.Context(), wsID(r), chi.URLParam(r, "cid"), tailParam(r))
	if err != nil {
		s.failContainer(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lines)
}

func (s *Server) containerAction(w http.ResponseWriter, r *http.Request) {
	s.actOnContainer(w, r, chi.URLParam(r, "action"))
}

func (s *Server) deleteContainer(w http.ResponseWriter, r *http.Request) {
	s.actOnContainer(w, r, "remove")
}

func (s *Server) actOnContainer(w http.ResponseWriter, r *http.Request, action string) {
	m := s.ctrs()
	if m == nil {
		s.failContainer(w, r, domain.ErrNotFound)
		return
	}
	info, err := m.ContainerAct(r.Context(), wsID(r), chi.URLParam(r, "cid"), action)
	if err != nil {
		s.failContainer(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.container." + map[string]string{"stop": "stopped", "start": "started", "remove": "removed"}[action],
		Target: info.Name, TargetName: info.Name})
	if action == "remove" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func tailParam(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if n <= 0 || n > 5000 {
		n = 300
	}
	return n
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// secretsCtx lets the request hand secrets to containers and jobs when the
// caller's role manages them (see infra.AllowSecrets).
func secretsCtx(r *http.Request) context.Context {
	if !roleOf(r).Can(domain.ActManageSecrets) {
		return r.Context()
	}
	return infra.AllowSecrets(r.Context())
}
