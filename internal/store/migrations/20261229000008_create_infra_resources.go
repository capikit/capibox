package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The resources that have no table of their own (domains, volumes, secrets,
// configs, networks, firewalls, addresses, registry logins), and the labels
// and owner of every resource.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*infraResources)(nil), indexes: []index{
			{name: "idx_infra_resources_name", unique: true, columns: []string{"workspace_id", "kind", "name"}},
		}},
	))
}

type infraResources struct {
	bun.BaseModel `bun:"table:infra_resources"`
	ID            string `bun:",pk,type:varchar(64)"`
	WorkspaceID   string `bun:",notnull,type:varchar(64)"`
	ProjectID     string `bun:",notnull,type:varchar(64),default:''"`
	Kind          string `bun:",notnull,type:varchar(32)"`
	Name          string `bun:",notnull,type:varchar(128)"`
	// Spec is the resource's fields (JSON); Data its sealed values (a
	// secret's); Ref what it is called elsewhere (a volume's folder).
	Spec    string `bun:",notnull,type:text"`
	Data    []byte `bun:",nullzero"`
	Ref     string `bun:",notnull,type:varchar(255),default:''"`
	Labels  string `bun:",notnull,type:text"`
	Version int    `bun:",notnull,default:1"`
	// Owner is the resource it goes away with (kind/name).
	Owner     string    `bun:",notnull,type:varchar(200),default:''"`
	CreatedBy string    `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt time.Time `bun:",notnull"`
	UpdatedAt time.Time `bun:",notnull"`
}
