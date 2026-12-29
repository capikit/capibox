package jobs

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
)

type leftEngine struct {
	*fakeEngine
	mu      sync.Mutex
	list    []container.Info
	removed []string
}

func (e *leftEngine) List(_ context.Context, labels map[string]string, _ bool) ([]container.Info, error) {
	var out []container.Info
	for _, c := range e.list {
		if c.Labels[container.LabelRole] == labels[container.LabelRole] {
			out = append(out, c)
		}
	}
	return out, nil
}

func (e *leftEngine) Remove(_ context.Context, id string, _ bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removed = append(e.removed, id)
	return nil
}

// A start removes the containers of runs that were cut, and only its own.
func TestStartRemovesCutRuns(t *testing.T) {
	g := fakeSetup(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j, err := g.st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "nightly", Image: "test/app:1"})
	if err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := g.st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	ws, err := g.st.CreateWorkspace(ctx, "shop", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := &leftEngine{fakeEngine: g.eng, list: []container.Info{
		{ID: "mine", Labels: map[string]string{container.LabelRole: "job", LabelJob: j.ID}},
		{ID: "other", Labels: map[string]string{container.LabelRole: "job", LabelJob: "of another server"}},
		{ID: "none", Labels: map[string]string{container.LabelRole: "job"}},
		{ID: "once", Labels: map[string]string{container.LabelRole: RoleOnce, container.LabelWorkspace: ws.ID}},
		{ID: "once elsewhere", Labels: map[string]string{container.LabelRole: RoleOnce, container.LabelWorkspace: "of another server"}},
		{ID: "kept", Labels: map[string]string{container.LabelRole: "service", container.LabelWorkspace: ws.ID}},
	}}
	g.r.eng = e
	g.r.Start(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	slices.Sort(e.removed)
	if !slices.Equal(e.removed, []string{"mine", "once"}) {
		t.Errorf("removed %v", e.removed)
	}
}
