// Package supply is what containers are made of: images, their builds and the
// logins of the registries they come from, volumes and networks. It asks the
// engine for them and keeps their records; who uses each it asks (Users), and
// it knows nothing of copies or domains.
package supply

import (
	"context"
	"time"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/drain"
	"github.com/capikit/capibox/internal/events"
	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/runconfig"
	"github.com/capikit/capibox/internal/store"
)

// Store keeps the image definitions.
type Store interface {
	ImageBuild(ctx context.Context, ws, ref string) (domain.ImageBuild, error)
	ImageBuilds(ctx context.Context, ws string) ([]domain.ImageBuild, error)
	SaveImageBuild(ctx context.Context, b domain.ImageBuild) (domain.ImageBuild, error)
	// DeleteImageBuild returns the definition as it was when it went.
	DeleteImageBuild(ctx context.Context, ws, id string) (domain.ImageBuild, error)
	Audit(ctx context.Context, e domain.AuditEvent) error
}

// Users is what this part asks of whoever runs the containers.
type Users interface {
	// UsingNetwork lists who is on a network ("container/web").
	UsingNetwork(ctx context.Context, ws, name string) ([]string, error)
	// MountingVolumes maps the engine's names of volumes to who mounts them.
	MountingVolumes(ctx context.Context, ws string) (map[string][]string, error)
	// UsingRegistry lists who names a registry login.
	UsingRegistry(ctx context.Context, ws, name string) ([]string, error)
	// ImagesInUse is every image in use in a workspace (in any, when ws is
	// empty), and the workspaces that use some.
	ImagesInUse(ctx context.Context, ws string) (images, workspaces []string, err error)
	// ImagesToGoBackTo is the image of the version before of everything that
	// runs: kept for an update that fails.
	ImagesToGoBackTo(ctx context.Context) ([]string, error)
}

// Config is what this part works with.
type Config struct {
	Store Store
	Users Users
	// Engine runs the containers; nil when they are unavailable.
	Engine container.Engine
	// Builder builds images; nil when the server cannot build them.
	Builder ImageBuilder
	// Logins picks the registry login an image is pulled with.
	Logins *runconfig.Resolver
	// Vault seals the passwords of registry logins; nil refuses them.
	Vault Vault
	// Events keeps the history of what happened to images; nil keeps none.
	Events *events.Recorder
	// GC is the automatic image collection policy.
	GC ImageGC
	// VolumeUploadMax is the largest file one upload writes into a volume
	// (bytes; 0 means DefaultVolumeUploadMax).
	VolumeUploadMax int64
	// BuildContextMax caps an uploaded build context, sent and unpacked
	// (bytes; 0 means DefaultBuildContextMax).
	BuildContextMax int64
	// State is what goes on between calls: the builds in progress.
	State *State
	// Work counts them among what the server finishes before it stops (nil
	// counts nothing).
	Work *drain.Work
}

// State is the builds in progress and when the disk was last checked.
type State struct {
	builds builds
	gc     imageGCState
}

// Desk answers for the images, builds, registry logins, volumes and networks.
type Desk struct {
	records    desk.Records
	store      Store
	users      Users
	engine     container.Engine
	builder    ImageBuilder
	config     *runconfig.Resolver
	vault      Vault
	events     *events.Recorder
	gc         ImageGC
	uploadMax  int64
	contextMax int64
	state      *State
	work       *drain.Work
}

// New builds the desk; st holds the generic table, of which it opens only
// its own kinds.
func New(st *store.Store, c Config) *Desk {
	if c.State == nil {
		c.State = &State{}
	}
	return &Desk{records: desk.NewRecords(st, "volume", "network", "registry"), store: c.Store, users: c.Users, engine: c.Engine, builder: c.Builder,
		config: c.Logins, vault: c.Vault, events: c.Events, gc: c.GC, uploadMax: c.VolumeUploadMax, contextMax: c.BuildContextMax, state: c.State, work: c.Work}
}

// ImageOps answers for the kind image.
func (d *Desk) ImageOps() desk.Ops { return imageKind{d} }

// BuildOps answers for the kind build.
func (d *Desk) BuildOps() desk.Ops { return buildKind{d} }

// RegistryOps answers for the kind registry.
func (d *Desk) RegistryOps() desk.Ops { return registryKind{d} }

// VolumeOps answers for the kind volume.
func (d *Desk) VolumeOps() desk.Ops { return volumeKind{d} }

// NetworkOps answers for the kind network.
func (d *Desk) NetworkOps() desk.Ops { return networkKind{d} }

// DryRemove: what is in use says so in a dry run too.
func (volumeKind) DryRemove()   {}
func (networkKind) DryRemove()  {}
func (registryKind) DryRemove() {}

func (d *Desk) checkRegistry(ctx context.Context, ws, image, name string) error {
	return d.config.CheckRegistry(ctx, ws, image, name)
}

// DeclaredPort is the port an image says its program listens on, when it
// says one; 0 when it says none, says several or cannot be asked now.
func (d *Desk) DeclaredPort(ctx context.Context, ws, image, registry string) int {
	pr, ok := d.engine.(container.PortReader)
	if !ok || image == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	login, err := d.config.RegistryLogin(ctx, ws, image, registry)
	if err != nil {
		return 0
	}
	ports, err := pr.ImagePorts(ctx, image, login.Auth)
	if err != nil || len(ports) != 1 {
		return 0
	}
	return ports[0]
}
