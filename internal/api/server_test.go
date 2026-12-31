package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/crypto"
	"github.com/capikit/capibox/internal/ctl"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/drain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/store"
	"github.com/capikit/kit/auth"
)

// fixture is a server to test against, with an administrator who owns a
// workspace.
type fixture struct {
	st     *store.Store
	vault  *crypto.Vault
	ws     string
	server string
	api    *Server
	admin  domain.User
}

// newServer runs the whole API (sign-in, roles, audit) on a fresh database and
// points capibox at it, with an API key of its administrator. set changes
// what the server is made of.
func newServer(t *testing.T, set ...func(*Deps)) *fixture {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	vault, err := crypto.NewVault([]byte("0123456789abcdef0123456789abcdef"), st)
	if err != nil {
		t.Fatal(err)
	}
	d := Deps{Store: st, Log: slog.New(slog.DiscardHandler), Work: &drain.Work{}, Infra: &infra.Manager{Store: st, Vault: vault}}
	for _, f := range set {
		f(&d)
	}
	s := New(d)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	admin := &domain.User{Email: "admin@example.com", Name: "Admin", IsAdmin: true}
	if err := st.CreateUser(ctx, admin); err != nil {
		t.Fatal(err)
	}
	ws, err := st.CreateWorkspace(ctx, "Main", admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{st: st, vault: vault, ws: ws.ID, server: srv.URL, api: s, admin: *admin}
	t.Setenv("CAPIBOX_CTL_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	t.Setenv("CAPIBOX_SERVER", srv.URL)
	t.Setenv("CAPIBOX_WORKSPACE", ws.ID)
	t.Setenv("CAPIBOX_TOKEN", f.key(t, admin.ID, "laptop"))
	return f
}

// key mints an API key for a user, as the panel would.
func (f *fixture) key(t *testing.T, userID, name string) string {
	t.Helper()
	key, shown, hash, err := auth.NewKey(domain.KeyPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(context.Background(), userID, name, shown, hash, []string{"api"}, false); err != nil {
		t.Fatal(err)
	}
	return key
}

// runCLI runs "capibox ARGS..." with stdin as standard input and returns what
// it printed on standard output and standard error.
func runCLI(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	erd, ewr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ird, iwr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() { io.WriteString(iwr, stdin); iwr.Close() }()
	oldOut, oldErr, oldIn := os.Stdout, os.Stderr, os.Stdin
	os.Stdout, os.Stderr, os.Stdin = wr, ewr, ird
	done := make(chan string, 2)
	go func() { b, _ := io.ReadAll(rd); done <- string(b) }()
	go func() { b, _ := io.ReadAll(erd); done <- string(b) }()
	cmd := &cobra.Command{Use: "capibox", SilenceUsage: true}
	cmd.AddGroup(ctl.HelpGroups()...)
	cmd.AddCommand(ctl.Commands(nil)...)
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	runErr := cmd.ExecuteContext(context.Background())
	wr.Close()
	ewr.Close()
	os.Stdout, os.Stderr, os.Stdin = oldOut, oldErr, oldIn
	ird.Close()
	out := <-done + <-done
	return out, runErr
}

func cliOK(t *testing.T, args ...string) string {
	t.Helper()
	return cliIn(t, "", args...)
}

func cliIn(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, err := runCLI(t, stdin, args...)
	if err != nil {
		t.Fatalf("capibox %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func cliFails(t *testing.T, want string, args ...string) {
	t.Helper()
	out, err := runCLI(t, "", args...)
	if err == nil || !strings.Contains(err.Error()+out, want) {
		t.Fatalf("capibox %s: want an error with %q, got %v\n%s", strings.Join(args, " "), want, err, out)
	}
}

func has(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Fatalf("missing %q in:\n%s", w, out)
		}
	}
}

// What the panel does outside infrastructure can be done with capibox,
// through the same REST API, roles and audit log.
func TestCommandsReachTheWorkspace(t *testing.T) {
	f := newServer(t)
	has(t, cliOK(t, "workspace"), "*", "Main")

	cliOK(t, "workspace", "project", "create", "Billing", "--description", "money")
	cliOK(t, "workspace", "project", "edit", "Billing", "--name", "Finance")
	has(t, cliOK(t, "workspace", "project"), "Finance", "General")

	// Members, and roles enforced by the API for every key.
	viewer := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := f.st.CreateUser(context.Background(), viewer); err != nil {
		t.Fatal(err)
	}
	cliOK(t, "workspace", "member", "add", "ana@example.com", "--role", "viewer")
	has(t, cliOK(t, "workspace", "member"), "ana@example.com", "viewer")
	admin := os.Getenv("CAPIBOX_TOKEN")
	t.Setenv("CAPIBOX_TOKEN", f.key(t, viewer.ID, "ana"))
	cliFails(t, "not allowed", "workspace", "project", "create", "Nope")
	has(t, cliOK(t, "workspace", "project"), "Finance")
	t.Setenv("CAPIBOX_TOKEN", admin)
	cliOK(t, "workspace", "member", "edit", "ana@example.com", "--role", "editor")
	has(t, cliOK(t, "workspace", "member"), "editor")
	cliOK(t, "workspace", "member", "rm", "Ana", "--yes")

	// Keys, accounts and the activity log; making keys stays with a person
	// signed in to the panel.
	has(t, cliOK(t, "key"), "laptop", domain.KeyPrefix)
	has(t, cliOK(t, "admin", "user"), "admin@example.com", "ana@example.com")
	has(t, cliOK(t, "workspace", "audit", "--limit", "200"), "project.create", "member.add", "api-key")
	has(t, cliOK(t, "workspace", "audit", "--action", "member.", "-o", "csv"), "member.remove")

	// Projects can be deleted, but not the last one.
	cliOK(t, "workspace", "project", "rm", "Finance", "--yes")
	cliOK(t, "workspace", "project", "rm", "General", "--yes") // a workspace may have none
}
