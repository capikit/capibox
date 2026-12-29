package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Containers kept running, and their versions.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*services)(nil), indexes: []index{
			{name: "idx_services_ws_name", unique: true, columns: []string{"workspace_id", "name"}},
		}},
		table{model: (*serviceRevisions)(nil), indexes: []index{
			{name: "idx_service_revisions_number", unique: true, columns: []string{"service_id", "number"}},
		}},
	))
}

type services struct {
	bun.BaseModel `bun:"table:services"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	Name          string         `bun:",notnull,type:varchar(64)"`
	Spec          map[string]any `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

type serviceRevisions struct {
	bun.BaseModel `bun:"table:service_revisions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	ServiceID     string         `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	Number        int            `bun:",notnull"`
	Spec          map[string]any `bun:",type:json"`
	Template      string         `bun:",notnull,type:varchar(64)"`
	Source        string         `bun:",notnull,type:varchar(32)"`
	Actor         string         `bun:",notnull,type:varchar(64)"`
	Changes       map[string]any `bun:",type:json"`
	RestoredFrom  int            `bun:",notnull"`
	State         string         `bun:",notnull,type:varchar(16)"`
	Reason        string         `bun:",notnull,type:text"`
	// ImageID is the image it ran: a name such as app:latest is given to
	// another image at every build, and going back is going back to what ran.
	ImageID   string    `bun:",notnull,type:varchar(80)"`
	CreatedAt time.Time `bun:",notnull"`
	UpdatedAt time.Time `bun:",notnull"`
}
