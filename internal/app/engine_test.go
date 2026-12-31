package app

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/container"
)

// The built-in engine starts this program again to try what it needs.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// What the settings ask for is what runs the containers, and a Docker daemon
// takes the place of the built-in engine only where that one cannot run.
func TestContainerEngineAsked(t *testing.T) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Version":"27.0"}`))
	}))
	defer daemon.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	// Its folder cannot be made: a file is in the way.
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mode, host string
		want       string // the engine's name; "" is none
		fails      bool
	}{
		{mode: "docker", host: daemon.URL, want: "docker"},
		{mode: "docker", host: "ftp://example.com", fails: true},
		{mode: "auto", host: daemon.URL, want: "docker"},
		{mode: "auto", host: gone.URL},
		{mode: "auto", host: "ftp://example.com"},
		{mode: "builtin", host: daemon.URL, fails: true},
		{mode: "off", host: daemon.URL},
		{mode: "other", host: daemon.URL, fails: true},
	} {
		cfg := &config.Config{ContainerEngine: c.mode, DockerHost: c.host, DataDir: blocked}
		e, err := containerEngine(cfg, slog.New(slog.DiscardHandler))
		name := ""
		if e != nil {
			name = e.Name()
		}
		if name != c.want || (err != nil) != c.fails {
			t.Errorf("%s at %s: engine %q, %v", c.mode, c.host, name, err)
		}
	}
}
