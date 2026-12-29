package infra

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/orchestrator"
	"github.com/capikit/capibox/internal/runconfig"
	"github.com/capikit/capibox/internal/store"
)

func setup(t *testing.T) (*Manager, *store.Store) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: st}, st
}

// storedManager keeps what it is told and runs nothing: it has no engine.
func storedManager(t *testing.T) *Manager {
	t.Helper()
	m, st := objSetup(t)
	m.Orch = orchestrator.New(st, nil, quietLog())
	readsConfig(m)
	return m
}

// readsConfig lets a manager read the secrets, configs and registry logins it
// keeps.
func readsConfig(m *Manager) {
	m.Config = runconfig.New()
	m.Config.Use(m.Workloads(), m.Supply())
}

// keepContainer keeps a container that nothing runs, with its ports.
func keepContainer(t *testing.T, m *Manager, ws, name string, ports ...int) {
	t.Helper()
	if m.Orch == nil {
		m.Orch = orchestrator.New(m.Store, nil, quietLog())
	}
	svc := domain.Service{WorkspaceID: ws, Name: name, Image: "nginx:1", Replicas: 1}
	for _, p := range ports {
		svc.Ports = append(svc.Ports, domain.ServicePort{Target: p})
	}
	if _, _, err := m.Store.SaveService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
}

// keepVolumes makes volumes with these names.
func keepVolumes(t *testing.T, m *Manager, ws string, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := m.Create(context.Background(), ws, resource.Object{Kind: "volume", Name: name}, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
}
