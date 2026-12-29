package app

import (
	"context"
	"io"
	"path/filepath"

	"github.com/capikit/capibox/internal/backup"
	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/oci"
	"github.com/capikit/capibox/internal/store"
)

// backups is what makes copies of this server.
func (a *App) backups() *backup.Manager {
	m := &backup.Manager{DataDir: a.Cfg.DataDir, Dir: a.Cfg.BackupDir, Keep: a.Cfg.BackupKeep, Volumes: a.Cfg.BackupVolumes,
		Driver: a.Store.Driver(), Version: Version, Database: copyDatabase(a.Store), Log: a.Log, Paused: a.Cfg.Paused}
	if n := builtIn(a.Containers); n != nil {
		m.VolumesDir = filepath.Join(a.Cfg.DataDir, "containers", "volumes")
		m.PackVolume = n.PackVolume
		if a.Cfg.BackupImages {
			m.Images = madeImages{engine: n, inUse: a.Infra.Workloads().ImagesInUse}
		}
	}
	return m
}

// copyDatabase writes a consistent copy of the live SQLite file, without
// stopping the server.
func copyDatabase(st *store.Store) func(context.Context, string) error {
	return func(ctx context.Context, dst string) error {
		_, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", dst)
		return err
	}
}

// madeImages gives backups the images made on this server that containers and
// jobs use.
type madeImages struct {
	engine *container.Native
	inUse  func(ctx context.Context, ws string) (images, workspaces []string, err error)
}

func (m madeImages) Made(ctx context.Context) ([]oci.Copy, error) {
	names, _, err := m.inUse(ctx, "")
	if err != nil {
		return nil, err
	}
	return m.engine.ImageStore().MadeHere(names)
}

func (m madeImages) Layer(id string) (oci.Layer, error) { return m.engine.ImageStore().Layer(id) }

func (m madeImages) PackLayer(ctx context.Context, id string, w io.Writer) error {
	return m.engine.PackLayer(ctx, id, w)
}
