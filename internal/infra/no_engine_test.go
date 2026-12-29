package infra

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

// A server that runs no containers, because it is paused or has no engine for
// them, still shows the ones it keeps: off, and why. What they use stays in
// use, and nothing about them is changed.
func TestAServerThatRunsNoContainersShowsThem(t *testing.T) {
	m, make := whyManager(t)
	ctx := AllowSecrets(context.Background())
	make(objOf("volume", "files", nil))
	make(objOf("secret", "keys", map[string]any{"data": map[string]any{"A": "1"}}))
	web := objOf("container", "web", map[string]any{"image": "nginx:1", "port": 80, "copies": 2, "volumes": []any{"files:/files"}, "env": map[string]any{"A": map[string]any{"secret": "keys", "key": "A"}}})
	web.Labels = map[string]string{"app": "shop"}
	make(web)
	make(objOf("container", "resting", map[string]any{"image": "nginx:1", "stopped": true}))
	make(objOf("service", "shop", map[string]any{"match": map[string]any{"app": "shop"}, "ports": []any{80}}))
	make(objOf("domain", "shop.example.com", map[string]any{"to": "web"}))

	m.Orch, m.Engine = nil, nil
	list, err := m.List(ctx, "ws", "container", "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range list {
		got = append(got, strings.TrimSpace(strings.Join([]string{o.Name, o.Status.State, o.Status.Summary, o.Status.Reason}, " ")))
	}
	if want := []string{"resting stopped stopped", "web stopped stopped Unavailable"}; !slices.Equal(got, want) {
		t.Errorf("containers: %q, want %q", got, want)
	}
	o, err := m.Get(ctx, "ws", "container", "web")
	if err != nil || o.Spec["image"] != "nginx:1" || !strings.Contains(o.Status.Message, "this server cannot run containers now") {
		t.Errorf("one of them: %+v %v", o, err)
	}
	if _, err := m.Get(ctx, "ws", "container", "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("one there is not: %v", err)
	}
	services, err := m.List(ctx, "ws", "service", "")
	if err != nil || len(services) != 2 || services[0].Name != "shop" || services[1].Name != "web" || services[0].Status.State != resource.StateStopped || services[1].Status.State != resource.StateStopped {
		t.Errorf("services: %+v %v", services, err)
	}

	// What is wrong is the server, not something to start or to correct.
	for _, c := range []struct{ kind, name, path string }{{"container", "web", "domain=ok firewall=ok copies=off"}, {"domain", "shop.example.com", "domain=ok firewall=ok copies=off"}} {
		w, err := m.Why(ctx, "ws", c.kind, c.name)
		if err != nil {
			t.Fatal(err)
		}
		if path := walk(w); path != c.path || w.Works || w.Solve != nil || w.Cause == nil || !strings.HasPrefix(w.Cause.Text, "this server runs no containers now: it is paused") {
			t.Errorf("why %s: %s, works %v, cause %+v, solve %+v", c.name, path, w.Works, w.Cause, w.Solve)
		}
	}
	if w, err := m.Why(ctx, "ws", "container", "resting"); err != nil || w.Cause == nil || w.Cause.Code != "cause.off" {
		t.Errorf("one that somebody turned off: %+v %v", w, err)
	}

	for kind, name := range map[string]string{"volume": "files", "secret": "keys"} {
		if _, err := m.Delete(ctx, "ws", kind, name, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "container/web") {
			t.Errorf("deleting the %s it uses: %v", kind, err)
		}
	}
	for what, change := range map[string]func() error{
		"create": func() error {
			_, err := m.Create(ctx, "ws", objOf("container", "new", map[string]any{"image": "nginx:1", "volumes": []any{"/data"}}), Opts{})
			return err
		},
		"edit": func() error {
			_, err := m.Edit(ctx, "ws", "container", "web", objOf("container", "web", map[string]any{"copies": 3}), Opts{})
			return err
		},
		"delete":  func() error { _, err := m.Delete(ctx, "ws", "container", "web", Opts{}); return err },
		"start":   func() error { _, err := m.Act(ctx, "ws", "container", "web", "start", nil, Opts{}); return err },
		"request": func() error { _, err := m.Act(ctx, "ws", "container", "web", "request", nil, Opts{}); return err },
		"logs":    func() error { _, err := m.Act(ctx, "ws", "container", "web", "logs", nil, Opts{}); return err },
	} {
		if err := change(); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if vols, err := m.List(ctx, "ws", "volume", ""); err != nil || len(vols) != 1 {
		t.Errorf("a refused container left a volume: %+v %v", vols, err)
	}
}
