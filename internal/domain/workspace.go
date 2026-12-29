package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// WorkspaceContents is what a workspace holds, counted, and what is at work
// in it now.
type WorkspaceContents struct {
	Projects int `json:"projects"`
	Members  int `json:"members"`
	// Infra counts the resources by kind (container, domain...).
	Infra map[string]int `json:"infra"`
	// Manifests is how many files of the server's manifests folder are applied
	// to this workspace.
	Manifests int `json:"manifests"`
}

// InUse says what has to be done before the workspace can be deleted; empty
// when nothing has to.
func (c WorkspaceContents) InUse() string {
	var todo []string
	if len(c.Infra) > 0 {
		todo = append(todo, "delete what is in it ("+CountKinds(c.Infra)+")")
	}
	if c.Manifests > 0 {
		todo = append(todo, "take "+count(c.Manifests, "file")+" of it out of the server's manifests folder")
	}
	return strings.Join(todo, "; ")
}

// CountKinds says how many resources of each kind there are ("2 containers,
// 1 domain").
func CountKinds(kinds map[string]int) string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(kinds)) {
		out = append(out, count(kinds[k], k))
	}
	return strings.Join(out, ", ")
}

func count(n int, what string) string {
	if n != 1 && !strings.HasSuffix(what, "s") {
		if stem, ok := strings.CutSuffix(what, "ry"); ok { // registries
			what = stem + "rie"
		}
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// WorkspaceInUse is why a workspace was not deleted: something in it is at
// work, or has a way of its own to be deleted.
type WorkspaceInUse struct{ Contents WorkspaceContents }

func (e *WorkspaceInUse) Error() string {
	return "the workspace cannot be deleted yet. First: " + e.Contents.InUse()
}

// Unwrap lets errors.Is(err, ErrConflict) match.
func (e *WorkspaceInUse) Unwrap() error { return ErrConflict }
