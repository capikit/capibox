// Package autodeploy applies a folder of YAML files when they change: drop a
// file in, and what it describes is created or updated without running a
// command.
//
// Files directly in the folder go to the oldest workspace; files in a
// subfolder go to the workspace with that name (or id). None goes to capibox's
// own workspace, which has no owner to act as. A file may hold
// several documents separated by ---, which are applied together, each after
// what it uses. It is done the way capibox apply does it, through the
// server's own REST API, acting as the workspace's owner (the activity log
// says via "manifests"). Deleting a file deletes nothing: delete the resource
// itself.
package autodeploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

// Applier applies the resources of a file in a workspace and says what it did
// with each, also of those applied before an error.
type Applier func(ctx context.Context, ws domain.Workspace, objs []resource.Object) ([]string, error)

// Workspaces lists the workspaces files can go to.
type Workspaces func(ctx context.Context) ([]domain.Workspace, error)

// File is the state of one file in the folder.
type File struct {
	Path      string `json:"path"` // relative to the folder
	Workspace string `json:"workspace,omitempty"`
	wsID      string
	Status    string    `json:"status"` // applied | error | pending
	Messages  []string  `json:"messages,omitempty"`
	Error     string    `json:"error,omitempty"`
	AppliedAt time.Time `json:"appliedAt"`
	hash      string
}

// Watcher applies the folder's files when they change.
type Watcher struct {
	Dir        string
	Apply      Applier
	Workspaces Workspaces
	Log        *slog.Logger
	// Every is how often the folder is read (default 10s); a file that
	// failed is tried again at most once a minute, or when it changes.
	Every time.Duration

	mu    sync.Mutex
	files map[string]*File
	last  time.Time
}

// Files reports the files seen, by path.
func (w *Watcher) Files() []File {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]File, 0, len(w.files))
	for _, f := range w.files {
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// FilesFor counts the files applied to a workspace.
func (w *Watcher) FilesFor(workspaceID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, f := range w.files {
		if f.wsID == workspaceID {
			n++
		}
	}
	return n
}

// LastScan is when the folder was last read.
func (w *Watcher) LastScan() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// Run reads the folder until ctx ends. It creates the folder (0700) if it
// is missing, so its place is obvious.
func (w *Watcher) Run(ctx context.Context) {
	if err := os.MkdirAll(w.Dir, 0o700); err != nil {
		w.Log.Warn("manifests folder", "dir", w.Dir, "error", err)
		return
	}
	every := w.Every
	if every <= 0 {
		every = 10 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		w.Scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type pending struct {
	path, hash string
	ws         domain.Workspace
	objs       []resource.Object
	order      int // the turn of the first of them
}

// Scan applies new and changed files once.
func (w *Watcher) Scan(ctx context.Context) {
	wss, err := w.Workspaces(ctx)
	if err != nil {
		w.Log.Warn("manifests: list workspaces", "error", err)
		return
	}
	// capibox's own, which a new server has before the first person's.
	wss = slices.DeleteFunc(wss, func(ws domain.Workspace) bool { return ws.ID == domain.SystemWorkspaceID })
	var todo []pending
	seen := map[string]bool{}
	_ = filepath.WalkDir(w.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(w.Dir, p)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || strings.Count(rel, string(os.PathSeparator)) >= 1) {
				return filepath.SkipDir // one level of workspace folders
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if (ext != ".yaml" && ext != ".yml") || strings.HasPrefix(d.Name(), ".") || !d.Type().IsRegular() {
			return nil
		}
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		data, err := os.ReadFile(p)
		if err != nil {
			w.record(rel, domain.Workspace{}, "", nil, err)
			return nil
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])
		if !w.due(rel, hash) {
			return nil
		}
		ws, err := pick(wss, rel)
		if err != nil {
			w.record(rel, domain.Workspace{}, hash, nil, err)
			return nil
		}
		objs, err := resource.Decode(data)
		if err != nil {
			w.Log.Warn("manifests: not applied", "file", rel, "workspace", ws.Name, "error", err)
			w.record(rel, ws, hash, nil, err)
			return nil
		}
		order := resource.ApplyOrder(objs[0].Kind)
		for _, o := range objs {
			order = min(order, resource.ApplyOrder(o.Kind))
		}
		todo = append(todo, pending{path: rel, hash: hash, ws: ws, objs: objs, order: order})
		return nil
	})
	w.mu.Lock()
	w.last = time.Now().UTC()
	for p := range w.files {
		if !seen[p] {
			delete(w.files, p) // deleting a file deletes nothing
		}
	}
	w.mu.Unlock()
	// What others depend on first: volumes before the containers that mount
	// them, containers before the domains that lead to them.
	sort.SliceStable(todo, func(i, j int) bool {
		if todo[i].order != todo[j].order {
			return todo[i].order < todo[j].order
		}
		return todo[i].path < todo[j].path
	})
	for _, t := range todo {
		msgs, err := w.Apply(ctx, t.ws, t.objs)
		if err != nil {
			w.Log.Warn("manifests: not applied", "file", t.path, "workspace", t.ws.Name, "error", err)
		} else {
			w.Log.Info("manifests: applied", "file", t.path, "workspace", t.ws.Name, "result", strings.Join(msgs, "; "))
		}
		w.record(t.path, t.ws, t.hash, msgs, err)
	}
}

// due says whether a file must be applied: new, changed, or failed more
// than a minute ago (what it needed may exist now).
func (w *Watcher) due(rel, hash string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, ok := w.files[rel]
	if !ok || f.hash != hash {
		return true
	}
	return f.Status == "error" && time.Since(f.AppliedAt) > time.Minute
}

func (w *Watcher) record(rel string, ws domain.Workspace, hash string, msgs []string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.files == nil {
		w.files = map[string]*File{}
	}
	f := &File{Path: rel, Workspace: ws.Name, wsID: ws.ID, Status: "applied", Messages: msgs, AppliedAt: time.Now().UTC(), hash: hash}
	if err != nil {
		f.Status, f.Error = "error", err.Error()
	}
	w.files[rel] = f
}

// pick finds the workspace of a file: its folder's name (or id), or the
// oldest workspace for files at the top.
func pick(wss []domain.Workspace, rel string) (domain.Workspace, error) {
	dir, _, found := strings.Cut(rel, "/")
	if !found {
		if len(wss) == 0 {
			return domain.Workspace{}, errors.New("there is no workspace yet")
		}
		return wss[0], nil
	}
	for _, ws := range wss {
		if ws.ID == dir {
			return ws, nil
		}
	}
	var match []domain.Workspace
	for _, ws := range wss {
		if strings.EqualFold(ws.Name, dir) {
			match = append(match, ws)
		}
	}
	switch len(match) {
	case 1:
		return match[0], nil
	case 0:
		return domain.Workspace{}, fmt.Errorf("no workspace named %q (name the folder after a workspace, or use its id)", dir)
	}
	return domain.Workspace{}, fmt.Errorf("%d workspaces are named %q: name the folder with the workspace's id", len(match), dir)
}
