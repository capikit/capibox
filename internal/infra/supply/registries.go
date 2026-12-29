package supply

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/oci"
	"github.com/capikit/capibox/internal/runconfig"
	"github.com/capikit/capibox/internal/store"
)

// Registry logins: who a workspace is to the private registries its images
// come from. The password is sealed, and nobody reads it back: it goes to
// its registry, when an image is pulled.

// Vault seals the passwords and opens them.
type Vault interface {
	EncryptJSON(ctx context.Context, ws string, v any) ([]byte, error)
	DecryptJSON(ctx context.Context, ws string, data []byte, out any) error
}

var errNoVault = errors.New("registry logins are unavailable on this server")

type registryKind struct{ d *Desk }

// sealed is the part of a registry login that is encrypted.
type sealed struct {
	Password string `json:"password"`
}

func (d *Desk) password(ctx context.Context, r store.InfraResource) (string, error) {
	if d.vault == nil {
		return "", errNoVault
	}
	var s sealed
	if err := d.vault.DecryptJSON(ctx, r.WorkspaceID, r.Data, &s); err != nil {
		return "", fmt.Errorf("the registry login %q cannot be read: %w", r.Name, err)
	}
	return s.Password, nil
}

// Registries are the workspace's logins, for its images to be pulled
// (runconfig.Registries). What a dry run would have made is among them,
// with no password: nothing is pulled.
func (d *Desk) Registries(ctx context.Context, ws string) ([]runconfig.Registry, error) {
	rows, err := d.records.Rows(ctx, ws, "registry")
	if err != nil {
		return nil, err
	}
	var out []runconfig.Registry
	for _, r := range rows {
		var spec resource.RegistrySpec
		_ = json.Unmarshal(r.Spec, &spec)
		pass, err := d.password(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, runconfig.Registry{Name: r.Name, Server: spec.Server, Username: spec.Username, Password: pass})
	}
	for _, o := range desk.AllPlanned(ctx, "registry") {
		out = append(out, runconfig.Registry{Name: o.Name, Server: desk.ArgString(o.Spec, "server"), Username: desk.ArgString(o.Spec, "username")})
	}
	return out, nil
}

func (k registryKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.d.records.Object(ctx, r)
	o.Meta.Version = r.Version
	by, _ := k.d.users.UsingRegistry(ctx, r.WorkspaceID, r.Name)
	if by == nil {
		by = []string{}
	}
	server, _ := o.Spec["server"].(string)
	o.Status = &resource.Status{State: resource.StateReady, Summary: "for " + address(server), Details: map[string]any{"usedBy": by}}
	return o
}

// address is a registry's host as people write it.
func address(server string) string {
	host := oci.NormalizeRegistry(server)
	if host == oci.NormalizeRegistry("docker.io") {
		return "docker.io"
	}
	return host
}

func (k registryKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.d.records.Rows(ctx, ws, "registry")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k registryKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.d.records.Row(ctx, ws, "registry", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

// whole is the login after obj: a password left out stays as it was.
func (k registryKind) whole(ctx context.Context, ws string, obj resource.Object) (resource.RegistrySpec, error) {
	var spec resource.RegistrySpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return spec, err
	}
	spec.Server, spec.Username = strings.TrimSpace(spec.Server), strings.TrimSpace(spec.Username)
	if _, said := obj.Spec["password"]; said {
		return spec, nil
	}
	r, err := k.d.records.Row(ctx, ws, "registry", obj.Name)
	if errors.Is(err, domain.ErrNotFound) {
		return spec, nil
	}
	if err != nil {
		return spec, err
	}
	spec.Password, err = k.d.password(ctx, r)
	return spec, err
}

// Comparable has a fingerprint in the place of the password, so that a
// change of it is seen and reported without its value.
func (k registryKind) Comparable(ctx context.Context, ws string, obj resource.Object) (map[string]any, error) {
	spec, err := k.whole(ctx, ws, obj)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(spec.Password))
	return map[string]any{"server": address(spec.Server), "username": spec.Username, "password": hex.EncodeToString(sum[:6])}, nil
}

func (k registryKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	spec, err := k.whole(ctx, ws, obj)
	if err != nil {
		return err
	}
	switch host := oci.NormalizeRegistry(spec.Server); {
	case spec.Server == "":
		return domain.Invalid("server", "say the registry's address: ghcr.io, registry.example.com:5000 or docker.io")
	case strings.ContainsAny(host, " @?#") || !strings.ContainsAny(host, ".:") && host != "localhost":
		return domain.Invalid("server", fmt.Sprintf("%q is not a registry's address (ghcr.io, registry.example.com:5000)", spec.Server))
	case spec.Username == "":
		return domain.Invalid("username", "say the user to sign in as")
	case spec.Password == "" && cur == nil && !opt.DryRun:
		return domain.Invalid("password", "give the password or access token")
	case len(spec.Username) > 255 || len(spec.Password) > 16<<10:
		return domain.Invalid("password", "too long")
	}
	if cur != nil && address(spec.Server) != address(desk.ArgString(cur.Spec, "server")) {
		// What names it pulls from there; and a password is only for its registry.
		if _, said := obj.Spec["password"]; !said {
			return domain.Invalid("password", "a login for another registry needs its password: give it again")
		}
		by, err := k.d.users.UsingRegistry(ctx, ws, obj.Name)
		if err != nil {
			return err
		}
		if len(by) > 0 {
			return fmt.Errorf("%w: the registry login %q is used by %s for %s; make another for %s", domain.ErrConflict, obj.Name,
				strings.Join(by, ", "), address(desk.ArgString(cur.Spec, "server")), address(spec.Server))
		}
	}
	if opt.DryRun {
		_, err := k.d.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if k.d.vault == nil {
		return errNoVault
	}
	data, err := k.d.vault.EncryptJSON(ctx, ws, sealed{Password: spec.Password})
	if err != nil {
		return err
	}
	spec.Server, spec.Password = address(spec.Server), ""
	_, err = k.d.records.Save(ctx, ws, obj, spec, data, "", opt)
	return err
}

func (k registryKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	by, err := k.d.users.UsingRegistry(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return desk.InUse("registry", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.d.records.Delete(ctx, ws, "registry", obj.Name)
}
