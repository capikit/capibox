package infra

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/store"
)

// The login of a private registry is kept sealed, never shown, and used for
// the images that come from there.
func TestRegistryLogins(t *testing.T) {
	m := storedManager(t)
	ctx, ws := context.Background(), "ws"
	login := func(spec map[string]any) resource.Object { return objOf("registry", "work", spec) }
	for what, c := range map[string]struct {
		spec map[string]any
		want string
	}{
		"no address":       {map[string]any{"username": "me", "password": "tok"}, "registry's address"},
		"not an address":   {map[string]any{"server": "work", "username": "me", "password": "tok"}, "not a registry's address"},
		"no user":          {map[string]any{"server": "ghcr.io", "password": "tok"}, "sign in as"},
		"no password":      {map[string]any{"server": "ghcr.io", "username": "me"}, "password or access token"},
		"a password as is": {map[string]any{"server": "ghcr.io", "username": "me", "password": strings.Repeat("x", 20<<10)}, "too long"},
	} {
		if _, err := m.Create(ctx, ws, login(c.spec), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := m.Create(ctx, ws, login(map[string]any{"server": "https://ghcr.io/", "username": "me", "password": "tok-1"}), Opts{UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	o, err := m.Get(ctx, ws, "registry", "work")
	if err != nil || o.Spec["server"] != "ghcr.io" || o.Spec["username"] != "me" || o.Status.Summary != "for ghcr.io" || o.Meta.CreatedBy != "u1" {
		t.Fatalf("kept: %+v %+v %v", o.Spec, o.Status, err)
	}
	if _, shown := o.Spec["password"]; shown || strings.Contains(fmt.Sprint(o), "tok-1") {
		t.Fatalf("the password is shown: %+v", o)
	}
	row, _ := m.Store.InfraResource(ctx, ws, "registry", "work")
	if strings.Contains(string(row.Spec)+string(row.Data), "tok-1") {
		t.Fatal("the password is written as it is")
	}

	// What comes from there is pulled with it; what does not, is not; and it
	// is nobody else's.
	pull := func(ws, image, name string) string {
		l, err := m.Config.RegistryLogin(ctx, ws, image, name)
		return fmt.Sprint(l.Name, " ", l.Auth.Username, " ", l.Auth.Password, " ", err)
	}
	if got := pull(ws, "ghcr.io/me/app:1", ""); got != "work me tok-1 <nil>" {
		t.Errorf("an image from there: %s", got)
	}
	if got := pull(ws, "example.com/app:1", ""); got != "   <nil>" {
		t.Errorf("an image from elsewhere: %s", got)
	}
	if got := pull("other", "ghcr.io/me/app:1", ""); got != "   <nil>" {
		t.Errorf("another workspace's: %s", got)
	}
	if got := pull(ws, "example.com/app:1", "work"); !strings.Contains(got, `"work" is for ghcr.io`) {
		t.Errorf("one for another registry: %s", got)
	}

	// A change that leaves the password out keeps it; one of the password is
	// told without its value.
	out, err := m.Edit(ctx, ws, "registry", "work", resource.Object{Spec: map[string]any{"username": "you"}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got := pull(ws, "ghcr.io/me/app:1", ""); got != "work you tok-1 <nil>" {
		t.Errorf("after the user changed: %s", got)
	}
	out, err = m.Edit(ctx, ws, "registry", "work", resource.Object{Spec: map[string]any{"password": "tok-2"}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if len(out.Changes) != 1 || out.Changes[0].Field != "password" || strings.Contains(fmt.Sprint(out), "tok-") {
		t.Fatalf("a new password: %+v", out)
	}
	if got := pull(ws, "ghcr.io/me/app:1", ""); got != "work you tok-2 <nil>" {
		t.Errorf("after the password changed: %s", got)
	}
	outs, err := m.Apply(ctx, ws, []resource.Object{login(map[string]any{"server": "ghcr.io", "username": "you", "password": "tok-2"})}, Opts{})
	if err != nil || outs[0].Action != ActUnchanged {
		t.Fatalf("the same again: %+v %v", outs, err)
	}

	// While a container names it, it stays, and for the same registry.
	if _, err := m.Create(ctx, ws, objOf("container", "site", map[string]any{"image": "ghcr.io/me/app:1", "registry": "work"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, objOf("container", "bad", map[string]any{"image": "example.com/app:1", "registry": "work"}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a login for another registry: %v", err)
	}
	if o, _ := m.Get(ctx, ws, "registry", "work"); fmt.Sprint(details(o)["usedBy"]) != "[container/site]" {
		t.Fatalf("used by: %+v", o.Status)
	}
	for _, dry := range []bool{true, false} {
		if _, err := m.Delete(ctx, ws, "registry", "work", Opts{DryRun: dry}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "container/site") {
			t.Fatalf("deleted while in use (dry %v): %v", dry, err)
		}
	}
	elsewhere := map[string]any{"server": "registry.example.com:5000"}
	if _, err := m.Edit(ctx, ws, "registry", "work", resource.Object{Spec: elsewhere}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "needs its password") {
		t.Fatalf("the password sent to another registry: %v", err)
	}
	elsewhere["password"] = "tok-3"
	if _, err := m.Edit(ctx, ws, "registry", "work", resource.Object{Spec: elsewhere}, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("moved to another registry while in use: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "container", "site", Opts{}); err != nil {
		t.Fatal(err)
	}
	out, err = m.Edit(ctx, ws, "registry", "work", resource.Object{Spec: elsewhere}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	out, err = m.Delete(ctx, ws, "registry", "work", Opts{})
	mustOutcome(t, out, err, ActDeleted)
}

// A file with a login and what uses it is checked whole, and Docker Hub is
// called as people call it.
func TestRegistryInAFile(t *testing.T) {
	m := storedManager(t)
	ctx, ws := context.Background(), "ws"
	file := []resource.Object{
		objOf("container", "site", map[string]any{"image": "me/private:1", "registry": "hub"}),
		objOf("registry", "hub", map[string]any{"server": "https://index.docker.io/v1/", "username": "me", "password": "tok"}),
	}
	for _, dry := range []bool{true, false} {
		out, err := m.Apply(ctx, ws, file, Opts{DryRun: dry})
		if err != nil || len(out) != 2 || out[0].Kind != "registry" {
			t.Fatalf("dry %v: %+v %v", dry, out, err)
		}
	}
	if o, _ := m.Get(ctx, ws, "registry", "hub"); o.Spec["server"] != "docker.io" {
		t.Fatalf("server: %+v", o.Spec)
	}
	// With the login there, a refused image is solved by correcting it.
	o, _ := m.Get(ctx, ws, "container", "site")
	var cs resource.ContainerSpec
	if err := resource.DecodeSpec(o, &cs); err != nil {
		t.Fatal(err)
	}
	if s := m.signIn(ctx, ws, cs); s.Command != "capibox registry edit hub --username USER" || s.Name != "hub" {
		t.Errorf("solved by %q", s.Command)
	}
	cs.Image, cs.Registry = "docker.io/other/app:1", ""
	if _, err := m.Delete(ctx, ws, "container", "site", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, ws, "registry", "hub", Opts{}); err != nil {
		t.Fatal(err)
	}
	if s := m.signIn(ctx, ws, cs); s.Command != "capibox registry create NAME --server docker.io --username USER" || s.Name != "" {
		t.Errorf("solved by %q", s.Command)
	}
}

// Without what seals them there are none, and one nobody can read is said.
func TestRegistryWithoutAVault(t *testing.T) {
	m := storedManager(t)
	ctx, ws := context.Background(), "ws"
	good := objOf("registry", "hub", map[string]any{"server": "docker.io", "username": "me", "password": "tok"})
	vault := m.Vault
	m.Vault = nil
	if _, err := m.Create(ctx, ws, good, Opts{}); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("kept with nothing to seal it: %v", err)
	}
	m.Vault = vault
	if _, _, err := m.Store.SaveInfraResource(ctx, store.InfraResource{WorkspaceID: ws, Kind: "registry", Name: "bad", Spec: []byte(`{"server":"docker.io"}`), Data: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	readsConfig(m)
	if _, err := m.Config.RegistryLogin(ctx, ws, "nginx:1", ""); err == nil || !strings.Contains(err.Error(), `"bad" cannot be read`) {
		t.Fatalf("one nobody can read: %v", err)
	}
	if _, err := m.Edit(ctx, ws, "registry", "bad", resource.Object{Spec: map[string]any{"username": "me"}}, Opts{}); err == nil {
		t.Fatal("changed without its password")
	}
}
