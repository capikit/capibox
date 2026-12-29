package api

import (
	"cmp"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/supply"
)

// volumeView is a named volume of this workspace and what uses it.
type volumeView struct {
	container.VolumeInfo
	UsedBy    []string `json:"usedBy"`    // "service:web", "job:render"
	ProjectID string   `json:"projectId"` // "" for no project
}

// --- files in volumes -------------------------------------------------------

// volumeFiles reports the infrastructure manager, or answers that there is
// none on this server.
func (s *Server) volumeFiles(w http.ResponseWriter) (*infra.Manager, bool) {
	if s.Infra == nil {
		writeError(w, http.StatusConflict, "unavailable", "infrastructure is unavailable on this server")
		return nil, false
	}
	return s.Infra, true
}

// failVolumeFiles answers an error of a volume file operation.
func (s *Server) failVolumeFiles(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, supply.ErrVolumeFileTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("%s (%d MB)", err.Error(), s.Infra.Supply().VolumeUploadLimit()>>20))
	default:
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", supply.ErrVolumeFileTooLarge.Error())
			return
		}
		s.failResource(w, r, "volume", chi.URLParam(r, "vol"), err)
	}
}

// listVolumeFiles lists a folder of a volume (?path=, empty for the root).
func (s *Server) listVolumeFiles(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	list, err := m.Supply().ListVolumeFiles(r.Context(), wsID(r), chi.URLParam(r, "vol"), r.URL.Query().Get("path"))
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// downloadVolumeFile streams a file of a volume as an attachment. It is
// never shown inline: what a container wrote could be a page with scripts.
func (s *Server) downloadVolumeFile(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	f, fi, err := m.Supply().OpenVolumeFile(r.Context(), wsID(r), chi.URLParam(r, "vol"), r.URL.Query().Get("path"))
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	defer f.Close()
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": fi.Name()})
	if disp == "" {
		disp = mime.FormatMediaType("attachment", map[string]string{"filename": safeFileName(fi.Name())})
	}
	w.Header().Set("Content-Disposition", disp)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// uploadVolumeFile writes the request body to a path of a volume, making the
// volume and the folders on the way.
func (s *Server) uploadVolumeFile(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	vol, p := chi.URLParam(r, "vol"), r.URL.Query().Get("path")
	limit := m.Supply().VolumeUploadLimit()
	if r.ContentLength > limit {
		s.failVolumeFiles(w, r, supply.ErrVolumeFileTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+1)
	n, err := m.Supply().WriteVolumeFile(r.Context(), wsID(r), vol, p, r.Body)
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	rel, _ := supply.CleanVolumePath(p, false)
	s.auditAction(r, "volume", vol, "file.write", ":"+rel, map[string]any{"path": rel, "size": n})
	writeJSON(w, http.StatusOK, map[string]any{"volume": vol, "path": rel, "size": n})
}

// unpackVolume puts the files of a .tar.gz in a folder of a volume, in place
// of what the folder had.
func (s *Server) unpackVolume(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	vol, q := chi.URLParam(r, "vol"), r.URL.Query()
	strip, err := strconv.Atoi(cmp.Or(q.Get("strip"), "0"))
	if err != nil || strip < 0 || strip > 20 {
		s.fail(w, r, domain.Invalid("strip", "how many folders to leave out at the beginning of every path: 0 to 20"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, m.Supply().BuildContextLimit())
	got, err := m.Supply().UnpackVolume(r.Context(), wsID(r), vol, q.Get("path"), strip, r.Body)
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	rel, _ := supply.CleanVolumePath(q.Get("path"), true)
	s.auditAction(r, "volume", vol, "file.unpack", ":"+rel, map[string]any{"path": rel, "files": got.Files, "size": got.Bytes})
	writeJSON(w, http.StatusOK, map[string]any{"volume": vol, "path": rel, "files": got.Files, "bytes": got.Bytes})
}

// deleteVolumePath deletes a file of a volume, or a folder with
// ?recursive=true.
func (s *Server) deleteVolumePath(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	vol, p := chi.URLParam(r, "vol"), r.URL.Query().Get("path")
	recursive := r.URL.Query().Get("recursive") == "true"
	if err := m.Supply().RemoveVolumePath(r.Context(), wsID(r), vol, p, recursive); err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	rel, _ := supply.CleanVolumePath(p, false)
	s.auditAction(r, "volume", vol, "file.delete", ":"+rel, map[string]any{"path": rel, "recursive": recursive})
	w.WriteHeader(http.StatusNoContent)
}

// safeFileName keeps a download's name to plain characters.
func safeFileName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if len(out) > 120 {
		out = out[len(out)-120:]
	}
	return cmp.Or(out, "file")
}
