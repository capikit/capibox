package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The keys that encrypt each workspace's secrets, wrapped by the master key.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*dataKeys)(nil), indexes: []index{
			{name: "idx_data_keys_ws", columns: []string{"workspace_id", "active"}},
		}},
	))
}

type dataKeys struct {
	bun.BaseModel `bun:"table:data_keys"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Wrapped       []byte    `bun:",notnull"`
	Active        bool      `bun:",notnull"`
	CreatedAt     time.Time `bun:",notnull"`
}
