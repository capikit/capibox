package container

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/capikit/containers"
)

// Ports and folders go to the daemon as asked. A port without an address is
// open only to this machine.
func TestDockerPortsAndMounts(t *testing.T) {
	got := Docker{}.spec(Spec{
		Ports:  []Port{{Host: 30080, Container: 80}, {HostIP: "0.0.0.0", Host: 30443, Container: 443}},
		Mounts: []Mount{{Source: "/srv/files", Target: "/files"}, {Source: "/srv/settings", Target: "/settings", ReadOnly: true}},
	})
	ports := []containers.Port{{HostIP: "127.0.0.1", HostPort: 30080, ContainerPort: 80}, {HostIP: "0.0.0.0", HostPort: 30443, ContainerPort: 443}}
	if !reflect.DeepEqual(got.Ports, ports) {
		t.Errorf("ports: %+v", got.Ports)
	}
	mounts := []containers.Mount{{Source: "/srv/files", Target: "/files"}, {Source: "/srv/settings", Target: "/settings", ReadOnly: true}}
	if !reflect.DeepEqual(got.Mounts, mounts) {
		t.Errorf("mounts: %+v", got.Mounts)
	}
}

// A volume that is not there is told apart from one that the daemon keeps.
func TestDockerRemoveVolume(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("asked with %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path[len(r.URL.Path)-4:] {
		case "free":
			w.WriteHeader(http.StatusNoContent)
		case "used":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"volume is in use"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"no such volume"}`))
		}
	}))
	defer srv.Close()
	c, err := containers.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	d, ctx := Docker{C: c}, context.Background()
	if err := d.RemoveVolume(ctx, "free"); err != nil {
		t.Errorf("a free one: %v", err)
	}
	if err := d.RemoveVolume(ctx, "none"); !errors.Is(err, ErrNotFound) {
		t.Errorf("one that is not there: %v", err)
	}
	if err := d.RemoveVolume(ctx, "used"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("one in use: %v", err)
	}
}
