package runconfig

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/oci"
)

func addRegistry(l fakeLogins, name, server, user string) {
	l["ws"] = append(l["ws"], Registry{Name: name, Server: server, Username: user, Password: "tok-" + user})
}

func TestRegistryLoginPicksByHost(t *testing.T) {
	r, logins := setup()
	addRegistry(logins, "hub", "", "hubuser")
	addRegistry(logins, "ghcr-b", "ghcr.io", "bob")
	addRegistry(logins, "ghcr-a", "https://ghcr.io", "alice")
	addRegistry(logins, "local", "localhost:5000", "dev")
	ctx := context.Background()
	for _, c := range []struct{ image, name, login, user string }{
		{"nginx:1.27", "", "hub", "hubuser"},
		{"docker.io/me/app", "", "hub", "hubuser"},
		{"ghcr.io/me/app:1", "", "ghcr-a", "alice"}, // two match: the first by name
		{"ghcr.io/me/app:1", "ghcr-b", "ghcr-b", "bob"},
		{"localhost:5000/app", "", "local", "dev"},
		{"localhost:5001/app", "", "", ""},
		{"quay.io/me/app", "", "", ""}, // no login: anonymous
	} {
		l, err := r.RegistryLogin(ctx, "ws", c.image, c.name)
		if err != nil {
			t.Fatalf("%s: %v", c.image, err)
		}
		if l.Name != c.login || l.Auth.Username != c.user || (c.user != "" && l.Auth.Password != "tok-"+c.user) {
			t.Errorf("%s (%q): got %q/%q, want %q/%q", c.image, c.name, l.Name, l.Auth.Username, c.login, c.user)
		}
	}
	// Another workspace sees none of them.
	if l, err := r.RegistryLogin(ctx, "other", "ghcr.io/me/app", ""); err != nil || l.Name != "" {
		t.Fatalf("other workspace: %+v %v", l, err)
	}
	// No resolver: anonymous.
	var none *Resolver
	if l, err := none.RegistryLogin(ctx, "ws", "ghcr.io/me/app", ""); err != nil || l.Name != "" {
		t.Fatalf("nil resolver: %+v %v", l, err)
	}
}

func TestCheckRegistryRefusesWrongReferences(t *testing.T) {
	r, logins := setup()
	addRegistry(logins, "ghcr", "ghcr.io", "alice")
	ctx := context.Background()
	if err := r.CheckRegistry(ctx, "ws", "ghcr.io/me/app", "ghcr"); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckRegistry(ctx, "ws", "ghcr.io/me/app", ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ image, name, want string }{
		{"ghcr.io/me/app", "missing", "no registry login named"},
		// A login is never sent to another registry.
		{"evil.example.com/me/app", "ghcr", "is for ghcr.io"},
		{"nginx", "ghcr", "is for ghcr.io"},
	} {
		err := r.CheckRegistry(ctx, "ws", c.image, c.name)
		if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s with %q: %v, want %q", c.image, c.name, err, c.want)
		}
	}
	var none *Resolver
	if err := none.CheckRegistry(ctx, "ws", "ghcr.io/me/app", "ghcr"); err == nil {
		t.Fatal("a server without logins took one")
	}
}

func TestExplainPull(t *testing.T) {
	refused := fmt.Errorf("registry ghcr.io: 401: %w", oci.ErrUnauthorized)
	if err := ExplainPull(refused, Login{Host: "ghcr.io"}); !strings.Contains(err.Error(), "make a login for ghcr.io") || !errors.Is(err, oci.ErrUnauthorized) {
		t.Fatalf("no login: %v", err)
	}
	if err := ExplainPull(refused, Login{Host: "registry-1.docker.io"}); !strings.Contains(err.Error(), "make a login for docker.io") {
		t.Fatalf("docker hub: %v", err)
	}
	if err := ExplainPull(refused, Login{Host: "ghcr.io", Name: "ghcr"}); !strings.Contains(err.Error(), `check the registry login "ghcr"`) {
		t.Fatalf("with login: %v", err)
	}
	other := errors.New("network down")
	if ExplainPull(other, Login{Host: "ghcr.io"}) != other || ExplainPull(nil, Login{}) != nil {
		t.Fatal("other errors pass unchanged")
	}
}
