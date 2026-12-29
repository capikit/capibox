package infra

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/container/containertest"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

// A request that nothing answers says what the container is doing and what to
// do about it, never that something went wrong.
func TestRequestSaysWhyNothingAnswers(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	quiet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	}))
	defer quiet.Close()
	_, port, _ := net.SplitHostPort(quiet.Listener.Addr().String())
	quietPort, _ := strconv.Atoi(port)

	waits := []any{"/bin/app", "trap", "15", "0"} // runs and listens nowhere
	for name, spec := range map[string]map[string]any{
		"off":   {"command": waits, "port": []any{8080}, "stopped": true},
		"none":  {"command": waits, "port": []any{8080}, "copies": 0},
		"ended": {"command": []any{"/bin/app", "echo", "hi"}, "port": []any{8080}, "restart": "never"},
		"deaf":  {"command": waits, "port": []any{8080}, "network": "host"},
		"quiet": {"command": waits, "port": []any{quietPort}, "network": "host"},
		"plain": {"command": waits, "network": "host"},
		"wrong": {"command": []any{"/bin/no-such-program"}, "port": []any{8080}},
	} {
		spec["image"] = containertest.Image
		if _, err := m.Create(ctx, ws, objOf("container", name, spec), Opts{}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := m.Create(ctx, ws, objOf("service", "all", map[string]any{"match": map[string]any{"part": "none"}, "ports": []any{80}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, ws, "container", "ended", resource.StateStopped)
	waitFor(t, "a copy of deaf whose port was asked", 30*time.Second, func() bool {
		return m.Orch.Status(mustService(t, m, ws, "deaf")).LastError != ""
	})
	waitState(t, m, ws, "container", "quiet", resource.StateReady)
	waitState(t, m, ws, "container", "plain", resource.StateReady)
	waitState(t, m, ws, "container", "wrong", resource.StateFailed)

	for _, c := range []struct {
		kind, name string
		port       int
		want       string
	}{
		{"container", "off", 0, `container "off" is turned off: start it first`},
		{"container", "none", 0, `container "none" has 0 copies: edit copies to run it`},
		{"container", "ended", 0, `container "ended" ended by itself: restart it to run it again`},
		{"container", "deaf", 0, `container "deaf" is not ready: copies run but do not pass the readiness check: port 8080 does not accept connections`},
		{"container", "deaf", 9, `nothing answers at port 9 of it: its own port is 8080`},
		{"container", "plain", 9, `nothing answers at port 9 of it: it has no port of its own`},
		{"container", "quiet", 0, `"quiet" closed the connection without an answer`},
		{"container", "wrong", 0, `stopped (exit code 127)`},
		{"service", "all", 0, `no container that service "all" reaches is ready`},
	} {
		args := map[string]any{}
		if c.port > 0 {
			args["port"] = c.port
		}
		_, err := m.Act(ctx, ws, c.kind, c.name, "request", args, Opts{})
		if !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s:%d: %v, want %q", c.kind, c.name, c.port, err, c.want)
		}
	}

	// A command and a terminal need a running copy too.
	if _, err := m.Workloads().CopyContainer(ctx, ws, "off", ""); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "is turned off: start it first") {
		t.Errorf("a copy of one that is off: %v", err)
	}
	// What the image does not have is the mistake of who asks.
	if _, err := m.Act(ctx, ws, "container", "plain", "exec", map[string]any{"command": []any{"/bin/no-such-program"}}, Opts{}); err != nil && !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("a command that is not there: %v", err)
	}
}

// One that was only just made says that it is starting.
func TestRequestWhileItStarts(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	const ws = "ws"
	if _, err := m.Create(ctx, ws, objOf("container", "new", map[string]any{"image": containertest.Image, "port": []any{8080}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"container", "service"} {
		_, err := m.Act(ctx, ws, kind, "new", "request", nil, Opts{})
		if !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), `container "new" is still starting: try again in a moment`) {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
