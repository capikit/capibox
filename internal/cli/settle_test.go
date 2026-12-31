//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/capikit/release/autoupdate"

	"github.com/capikit/capibox/internal/config"
)

// unitFixture is a "service": systemctl is a script that notes each restart,
// the binary is a file holding its version, and the health address answers
// with the version of the binary, unless that version is "broken".
func unitFixture(t *testing.T, systemctl string) (self, health, restarts string) {
	t.Helper()
	dir := t.TempDir()
	self, restarts = filepath.Join(dir, "capibox"), filepath.Join(dir, "restarts")
	for name, body := range map[string]string{
		"systemctl":        "#!/bin/sh\necho \"$@\" >> " + restarts + "\n" + systemctl + "\n",
		"capibox.previous": "v1.0.0",
		"capibox":          "v1.1.0",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		v, _ := os.ReadFile(self)
		if string(v) == "broken" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": string(v)})
	}))
	t.Cleanup(srv.Close)
	old := healthWait
	healthWait = 3 * time.Second
	t.Cleanup(func() { healthWait = old })
	return self, srv.URL, restarts
}

func lines(t *testing.T, file string) int {
	t.Helper()
	b, _ := os.ReadFile(file)
	return strings.Count(string(b), "restart capibox.service")
}

func TestSettle(t *testing.T) {
	c, cfg, ctx := &cli{}, &config.Config{}, context.Background()

	t.Run("a version that comes up stays", func(t *testing.T) {
		self, health, restarts := unitFixture(t, "")
		res := autoupdate.Result{}
		if err := c.settle(ctx, cfg, self, "v1.1.0", "capibox.service", health, &res, newUpdateProgress()); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(self); string(b) != "v1.1.0" || res.RolledBack || lines(t, restarts) != 1 {
			t.Errorf("binary %s, %+v, %d restarts", b, res, lines(t, restarts))
		}
	})
	t.Run("one that does not gives its place back", func(t *testing.T) {
		self, health, restarts := unitFixture(t, "")
		if err := os.WriteFile(self, []byte("broken"), 0o755); err != nil {
			t.Fatal(err)
		}
		res := autoupdate.Result{}
		err := c.settle(ctx, cfg, self, "v1.1.0", "capibox.service", health, &res, newUpdateProgress())
		if err == nil || !strings.Contains(err.Error(), "did not come up") || !strings.Contains(err.Error(), "the previous version is running again") {
			t.Errorf("got %v", err)
		}
		if b, _ := os.ReadFile(self); string(b) != "v1.0.0" || !res.RolledBack || lines(t, restarts) != 2 {
			t.Errorf("binary %s, %+v, %d restarts", b, res, lines(t, restarts))
		}
	})
	t.Run("a service that does not restart is told", func(t *testing.T) {
		self, health, restarts := unitFixture(t, "echo no such unit >&2; exit 1")
		res := autoupdate.Result{}
		err := c.settle(ctx, cfg, self, "v1.1.0", "capibox.service", health, &res, newUpdateProgress())
		if err == nil || !strings.Contains(err.Error(), "no such unit") || !strings.Contains(err.Error(), "did not restart") {
			t.Errorf("got %v", err)
		}
		if b, _ := os.ReadFile(self); string(b) != "v1.0.0" || !res.RolledBack || lines(t, restarts) != 2 {
			t.Errorf("binary %s, %+v, %d restarts", b, res, lines(t, restarts))
		}
	})
	t.Run("nothing to put back", func(t *testing.T) {
		self, health, _ := unitFixture(t, "exit 1")
		if err := os.Remove(self + ".previous"); err != nil {
			t.Fatal(err)
		}
		res := autoupdate.Result{}
		err := c.settle(ctx, cfg, self, "v1.1.0", "capibox.service", health, &res, newUpdateProgress())
		if err == nil || !strings.Contains(err.Error(), "could not be put back") || res.RolledBack {
			t.Errorf("got %v %+v", err, res)
		}
	})
	t.Run("without a unit nothing is restarted", func(t *testing.T) {
		self, _, restarts := unitFixture(t, "")
		if err := c.settle(ctx, cfg, self, "v1.1.0", "", "", &autoupdate.Result{}, newUpdateProgress()); err != nil || lines(t, restarts) != 0 {
			t.Errorf("%v, %d restarts", err, lines(t, restarts))
		}
	})
}

// What the web app shows about an update is how it ended, and when: after the
// restart, which may take minutes, and not before it.
func TestFinish(t *testing.T) {
	const pause = 300 * time.Millisecond
	recorded := func(t *testing.T, request string) (res autoupdate.Result) {
		t.Helper()
		b, err := os.ReadFile(autoupdate.ResultFile(request))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	finish := func(self, health, request string, failed error) error {
		return (&cli{}).finish(context.Background(), &config.Config{}, self, "v1.1.0", request, "capibox.service", health, failed, newUpdateProgress())
	}

	t.Run("one that comes up", func(t *testing.T) {
		self, health, _ := unitFixture(t, "sleep 0.3")
		request, start := filepath.Join(t.TempDir(), "request"), time.Now()
		if err := finish(self, health, request, nil); err != nil {
			t.Fatal(err)
		}
		if res := recorded(t, request); !res.OK || res.Error != "" || res.Version != "v1.1.0" || res.At.Before(start.Add(pause)) {
			t.Errorf("started at %v: %+v", start, res)
		}
	})
	t.Run("one that is undone", func(t *testing.T) {
		self, health, _ := unitFixture(t, "sleep 0.3")
		if err := os.WriteFile(self, []byte("broken"), 0o755); err != nil {
			t.Fatal(err)
		}
		healthWait = time.Millisecond
		request, start := filepath.Join(t.TempDir(), "request"), time.Now()
		if err := finish(self, health, request, nil); err == nil {
			t.Fatal("no error for a version that does not come up")
		}
		if res := recorded(t, request); res.OK || !res.RolledBack || !strings.Contains(res.Error, "did not come up") || res.At.Before(start.Add(2*pause)) {
			t.Errorf("started at %v: %+v", start, res)
		}
	})
	t.Run("one that was not installed", func(t *testing.T) {
		self, health, restarts := unitFixture(t, "")
		request := filepath.Join(t.TempDir(), "request")
		if err := finish(self, health, request, errors.New("checksum mismatch")); err == nil || err.Error() != "checksum mismatch" {
			t.Errorf("got %v", err)
		}
		if res := recorded(t, request); res.OK || res.Error != "checksum mismatch" || res.At.IsZero() || lines(t, restarts) != 0 {
			t.Errorf("%+v, %d restarts", res, lines(t, restarts))
		}
	})
}
