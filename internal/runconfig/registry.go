package runconfig

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/oci"
)

// Registry is the login of a private image registry a workspace keeps.
type Registry struct {
	Name     string
	Server   string
	Username string
	Password string
}

// Registries reads the registry logins of a workspace.
type Registries interface {
	Registries(ctx context.Context, ws string) ([]Registry, error)
}

// Login is what an image is pulled with: the workspace's login for the
// image's registry, or none (anonymous).
type Login struct {
	Auth container.Auth
	Name string // the registry login's name; "" pulls anonymously
	Host string // the image's registry (registry-1.docker.io for Docker Hub)
}

// RegistryLogin picks the login to pull image with in a workspace. One given
// by name (a container's or job's registry field) must be for the image's
// registry. Without a name, the workspace's logins for the image's registry
// are used, the first by name when there are several; none pulls
// anonymously. A login is only ever sent to the registry it is for. r may be
// nil (a server without them): images are then pulled anonymously.
func (r *Resolver) RegistryLogin(ctx context.Context, ws, image, name string) (Login, error) {
	// The scope tells the image store who asks: an image that is already
	// on the server is only used by workspaces that may have it.
	l := Login{Host: oci.RegistryHost(image), Auth: container.Auth{Scope: ws}}
	if l.Host == "" {
		return l, nil // the pull reports the bad name
	}
	if r == nil || r.registries == nil {
		if name != "" {
			return l, domain.Invalid("registry", "registry logins are unavailable on this server")
		}
		return l, nil
	}
	list, err := r.registries.Registries(ctx, ws)
	if err != nil {
		return l, fmt.Errorf("read the registry logins: %w", err)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	for _, reg := range list {
		if name != "" && reg.Name != name {
			continue
		}
		if !oci.SameRegistry(reg.Server, image) {
			if name != "" {
				return l, domain.Invalid("registry", fmt.Sprintf("the registry login %q is for %s, but the image comes from %s",
					name, oci.NormalizeRegistry(reg.Server), l.Host))
			}
			continue
		}
		l.Auth, l.Name = container.Auth{Username: reg.Username, Password: reg.Password, Scope: ws}, reg.Name
		return l, nil
	}
	if name != "" {
		return l, domain.Invalid("registry", fmt.Sprintf("there is no registry login named %q in this workspace", name))
	}
	return l, nil
}

// CheckRegistry verifies a login given by name: it exists and is for the
// image's registry. Empty needs no check: the pull picks the login for the
// image's registry by itself. Saving calls it, like Check.
func (r *Resolver) CheckRegistry(ctx context.Context, ws, image, name string) error {
	if name == "" {
		return nil
	}
	_, err := r.RegistryLogin(ctx, ws, image, name)
	return err
}

// BuildLogins gives an image build of a workspace the logins of its base
// images (container.BuildRequest.Auth) and explains a pull they refused.
type BuildLogins struct {
	ctx  context.Context
	r    *Resolver
	ws   string
	mu   sync.Mutex
	last Login
}

// BuildLogins starts the logins of one build in workspace ws.
func (r *Resolver) BuildLogins(ctx context.Context, ws string) *BuildLogins {
	return &BuildLogins{ctx: ctx, r: r, ws: ws}
}

// Auth is the login for a base image: the workspace's for its registry, or
// none. Logins that cannot be read pull anonymously; the registry then says
// whether that is enough.
func (b *BuildLogins) Auth(image string) container.Auth {
	l, err := b.r.RegistryLogin(b.ctx, b.ws, image, "")
	if err != nil {
		l = Login{Host: oci.RegistryHost(image), Auth: container.Auth{Scope: b.ws}}
	}
	b.mu.Lock()
	b.last = l
	b.mu.Unlock()
	return l.Auth
}

// Explain adds what to do to a build that failed because a registry
// refused a base image (the last one pulled).
func (b *BuildLogins) Explain(err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ExplainPull(err, b.last)
}

// ExplainPull adds what to do to a pull the registry refused: make a login
// for it, or fix the one that was used.
func ExplainPull(err error, l Login) error {
	if errors.Is(err, oci.ErrNotYours) {
		return fmt.Errorf("%w; images a workspace builds are only its own to use", err)
	}
	if err == nil || !errors.Is(err, oci.ErrUnauthorized) {
		return err
	}
	if l.Name != "" {
		return fmt.Errorf("%w; check the registry login %q (and that it may read this image)", err, l.Name)
	}
	host := l.Host
	if host == "registry-1.docker.io" {
		host = "docker.io"
	}
	return fmt.Errorf("%w; if the image is private, make a login for %s (capibox registry create)", err, host)
}
