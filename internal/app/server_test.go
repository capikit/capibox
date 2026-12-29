package app

import (
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
	"go.yaml.in/yaml/v3"

	"github.com/capikit/capibox/internal/api"
	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/crypto"
	"github.com/capikit/capibox/internal/ctl"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/templates"
)

// settings are those of a server on a folder of its own, without containers,
// read from the environment as a server reads them.
func settings(t *testing.T, more map[string]string) *config.Config {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	env := map[string]string{
		"CAPIBOX_DATA_DIR":         filepath.Join(t.TempDir(), "data"),
		"CAPIBOX_PORT":             strconv.Itoa(l.Addr().(*net.TCPAddr).Port),
		"CAPIBOX_MASTER_KEY":       crypto.GenerateKey(),
		"CAPIBOX_CONTAINER_ENGINE": "off",
		"CAPIBOX_TEMPLATES_SOURCE": t.TempDir(), // nothing to download
		"CAPIBOX_UPDATE_CHECK":     "false",
		"CAPIBOX_LOG_LEVEL":        "error",
	}
	for k, v := range more {
		env[k] = v
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	return config.Load(config.New())
}

// publish signs a list of templates and leaves it in a folder, as the source
// of a server without internet. It answers the key that checks it.
func publish(t *testing.T, folder string, l templates.List) minisign.PublicKey {
	t.Helper()
	pub, key, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := l.Sign(key)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(folder, templates.ListFile), string(signed))
	return pub
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func template(name string) string {
	return "template: " + name + "\ntitle: " + name + "\nhelp: for a test\ncontainer: {image: \"" + name + ":1\"}\n"
}

// A server from its start to its stop: it answers, it is set up and signed in
// to, it applied the files of its manifests folder and took the list of
// templates; asked to stop, it ends without an error and lets its port go.
func TestServerFromStartToStop(t *testing.T) {
	list := t.TempDir()
	key := publish(t, list, templates.List{Serial: 3, Templates: map[string]string{"cache": template("cache")}})
	cfg := settings(t, map[string]string{"CAPIBOX_TEMPLATES_SOURCE": list, "CAPIBOX_TEMPLATES_PUBLIC_KEY": key.String()})
	a, err := New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	ana := domain.User{Name: "Ana", Email: "ana@example.com", PasswordHash: "none"}
	ws, err := a.Store.Bootstrap(t.Context(), &ana, "Shop")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(cfg.ManifestsDir, "site.yaml"), "kind: config\nname: site\ndata: {title: Shop}\n")
	put(t, filepath.Join(cfg.DataDir, "templates", "own.yaml"), template("own"))

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- a.Run(ctx) }()
	base := "http://" + net.JoinHostPort("127.0.0.1", cfg.Port)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	// ask answers the status and what came, "" when nothing answers.
	ask := func(method, path, token string) (int, string) {
		req, err := http.NewRequest(method, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, ""
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	// soon waits for what a server does by itself once it runs.
	soon := func(what string, done func() bool) {
		t.Helper()
		for range 200 {
			if done() {
				return
			}
			select {
			case err := <-ended:
				t.Fatalf("the server ended: %v", err)
			case <-time.After(50 * time.Millisecond):
			}
		}
		t.Fatalf("it did not happen: %s", what)
	}
	soon("an answer", func() bool { code, _ := ask("GET", "/api/v1/health", ""); return code == http.StatusOK })
	if code, body := ask("GET", "/api/v1/workspaces", ""); code != http.StatusUnauthorized {
		t.Errorf("a stranger's request: %d %s", code, body)
	}

	// The server's own login, which capibox on this machine uses.
	var login ctl.Settings
	soon("the file ctl.yaml", func() bool {
		b, err := os.ReadFile(filepath.Join(cfg.DataDir, CtlFileName))
		return err == nil && yaml.Unmarshal(b, &login) == nil
	})
	if login.Server != base || login.Workspace != ws.ID {
		t.Errorf("its own login is for %s, workspace %s", login.Server, login.Workspace)
	}
	if code, body := ask("GET", "/api/v1/auth/me", login.Token); code != http.StatusOK || !strings.Contains(body, "ana@example.com") {
		t.Errorf("its own login: %d %s", code, body)
	}
	of := "/api/v1/workspaces/" + ws.ID + "/infra/"
	soon("the manifests folder", func() bool {
		code, body := ask("GET", of+"config/site", login.Token)
		return code == http.StatusOK && strings.Contains(body, "Shop")
	})
	soon("the list of templates", func() bool { return len(a.Templates.Files()) == 2 })
	if code, body := ask("POST", of+"container/actions/templates", login.Token); code != http.StatusOK || !strings.Contains(body, `"cache"`) || !strings.Contains(body, `"own"`) {
		t.Errorf("the templates it offers: %d %s", code, body)
	}

	stop()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("asked to stop, it ended with %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("it did not stop")
	}
	if code, _ := ask("GET", "/api/v1/health", ""); code != 0 {
		t.Errorf("it still answers: %d", code)
	}
	if _, err := a.Store.ListUsers(context.Background()); err == nil {
		t.Error("its database is still open")
	}
}

// The files of the manifests folder are applied through the API as the
// workspace's owner, who sees it in the activity log; what is wrong with one
// is said beside it, and keeps nothing else from being applied.
func TestManifestsFolder(t *testing.T) {
	ctx := t.Context()
	a, err := New(ctx, settings(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store.Close()
	ana := domain.User{Name: "Ana", Email: "ana@example.com", PasswordHash: "none"}
	shop, err := a.Store.Bootstrap(ctx, &ana, "Shop")
	if err != nil {
		t.Fatal(err)
	}
	lab, err := a.Store.CreateWorkspace(ctx, "Lab", ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Deps{Store: a.Store, Log: a.Log, Infra: a.Infra, Work: a.Work, Version: Version})
	srv.Handler()
	w := a.manifests(func() *api.Server { return srv })
	put(t, filepath.Join(w.Dir, "site.yaml"), "kind: config\nname: site\ndata: {title: Shop}\n")
	put(t, filepath.Join(w.Dir, "lab", "two.yaml"), "kind: secret\nname: mail\ngenerate: [password]\n---\nkind: volume\nname: orders\n")
	put(t, filepath.Join(w.Dir, "half.yaml"), "kind: config\nname: first\ndata: {a: b}\n---\nkind: domain\nname: shop.example.com\nto: nothing\n")
	put(t, filepath.Join(w.Dir, "typo.yaml"), "kind: config\nname: typo\ndatta: {a: b}\n")
	w.Scan(ctx)

	type outcome struct{ status, workspace, said, err string }
	got := map[string]outcome{}
	for _, f := range w.Files() {
		got[f.Path] = outcome{f.Status, f.Workspace, strings.Join(f.Messages, "; "), f.Error}
	}
	for path, want := range map[string]outcome{
		"site.yaml":    {"applied", "Shop", `config "site" created`, ""},
		"lab/two.yaml": {"applied", "Lab", `secret "mail" created; volume "orders" created`, ""},
		"half.yaml":    {"error", "Shop", "", "domain/shop.example.com: "},
		"typo.yaml":    {"error", "Shop", "", "datta"},
	} {
		f := got[path]
		if f.status != want.status || f.workspace != want.workspace || !strings.Contains(f.said, want.said) ||
			!strings.Contains(f.err, want.err) || (f.err == "") != (want.err == "") {
			t.Errorf("%s: %+v, want %+v", path, f, want)
		}
	}
	for _, c := range []struct{ ws, kind, name string }{{shop.ID, "config", "site"}, {lab.ID, "secret", "mail"}, {lab.ID, "volume", "orders"}} {
		if _, err := a.Infra.Get(ctx, c.ws, c.kind, c.name); err != nil {
			t.Errorf("%s/%s: %v", c.kind, c.name, err)
		}
	}
	log, err := a.Store.ListAudit(ctx, domain.AuditQuery{WorkspaceID: shop.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(log, func(e domain.AuditEvent) bool {
		return e.TargetName == "site" && e.UserID == ana.ID && e.Via == "manifests"
	}) {
		t.Errorf("the activity log does not say who made it, or how: %+v", log)
	}

	// A workspace nobody owns has nobody to act as.
	if _, err := applyManifest(ctx, a.Store, srv, domain.Workspace{ID: domain.SystemWorkspaceID}, nil); err == nil || !strings.Contains(err.Error(), "no owner to act as") {
		t.Errorf("a workspace without an owner: %v", err)
	}

	a.Cfg.ManifestsDir = ""
	if a.manifests(nil) != nil {
		t.Error("a folder that was turned off is watched")
	}
}

// A server has its own templates from the start, and those of a list signed
// with the key it knows: one of capibox's owner, or of its administrator.
func TestTemplateShelf(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	list := t.TempDir()
	key := publish(t, list, templates.List{Serial: 1, Templates: map[string]string{"cache": template("cache")}})
	cfg := &config.Config{DataDir: t.TempDir(), TemplatesSource: list, TemplatesPublicKey: key.String()}
	put(t, filepath.Join(cfg.DataDir, "templates", "own.yaml"), template("own"))
	s, err := templateShelf(cfg, quiet)
	if err != nil {
		t.Fatal(err)
	}
	names := func() []string { return slices.Sorted(maps.Keys(s.Files())) }
	if got := names(); !slices.Equal(got, []string{"own"}) {
		t.Errorf("before the list came: %v", got)
	}
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"cache", "own"}) {
		t.Errorf("with the list: %v", got)
	}
	// It is kept: the next start has it before the source answers.
	cfg.TemplatesSource = t.TempDir()
	if s, err = templateShelf(cfg, quiet); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"cache", "own"}) {
		t.Errorf("after a restart: %v", got)
	}
	// Without a key of its own it asks for the one in the binary, which did
	// not sign this list.
	if s, err = templateShelf(&config.Config{DataDir: t.TempDir(), TemplatesSource: list}, quiet); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(t.Context()); err == nil || len(s.Files()) > 0 {
		t.Errorf("a list somebody else signed was taken: %v %v", names(), err)
	}
	for _, bad := range []*config.Config{{TemplatesSource: "http://example.com"}, {TemplatesSource: list, TemplatesPublicKey: "not a key"}} {
		bad.DataDir = t.TempDir()
		if _, err := templateShelf(bad, quiet); err == nil || !strings.Contains(err.Error(), "templates.") {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
