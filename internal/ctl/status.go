package ctl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/resource"
)

// contextStatus is a server as capibox status and capibox use tell it.
type contextStatus struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	Local   bool   `json:"local,omitempty"`
	// Environment: CAPIBOX_SERVER, _TOKEN or _WORKSPACE say to use it.
	Environment bool   `json:"environment,omitempty"`
	Server      string `json:"server"`
	// Workspace is the id of the one in use on this server; Workspaces are
	// all the login may use.
	Workspace  string            `json:"workspace,omitempty"`
	Workspaces []workspaceStatus `json:"workspaces,omitempty"`
	Account    string            `json:"account,omitempty"`
	Admin      bool              `json:"admin,omitempty"`
	Reachable  bool              `json:"reachable"`
	Version    string            `json:"version,omitempty"`
	Paused     bool              `json:"paused,omitempty"` // nothing starts by itself on it
	Error      string            `json:"error,omitempty"`
	// Latest is set when the server reports a newer release (only
	// administrators are told).
	Latest          string `json:"latest,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`

	err error // why it did not answer as it should
}

// workspaceStatus is a workspace of a server in capibox use.
type workspaceStatus struct {
	workspace
	Current bool `json:"current"` // the one in use on its server
}

// probe asks a context's server who the login is, which workspaces it may use
// and which version the server runs, and, for an administrator, whether a
// newer release exists.
func probe(ctx context.Context, e contextEntry) contextStatus {
	st := contextStatus{Name: e.Context, Current: e.Current, Local: e.Local, Environment: e.Environment, Server: e.Server, Workspace: e.Workspace}
	c, err := NewClient(e.Settings)
	if err != nil {
		st.Error, st.err = err.Error(), err
		return st
	}
	c.Context = "" // reading only: no target line
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var me struct {
		User struct {
			Name    string `json:"name"`
			Email   string `json:"email"`
			IsAdmin bool   `json:"isAdmin"`
		} `json:"user"`
		Workspaces []workspace `json:"workspaces"`
		Paused     bool        `json:"paused"`
	}
	if err := c.Do(ctx, "GET", "/auth/me", nil, &me); err != nil {
		st.Error, st.err = "unreachable", err
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			st.Reachable, st.Error = true, apiErr.Error()
			if apiErr.Status == http.StatusUnauthorized {
				st.Error = "the key was refused: capibox login again"
			}
		}
		return st
	}
	st.Reachable, st.Admin, st.Version, st.Paused = true, me.User.IsAdmin, c.LastVersion, me.Paused
	st.Account = cmp.Or(me.User.Email, me.User.Name)
	switch w, ok := pick(me.Workspaces, e.asked); {
	case ok:
		st.Workspace = w.ID // asked for by name
	case e.Workspace == "" && e.asked == "" && len(me.Workspaces) == 1:
		st.Workspace = me.Workspaces[0].ID // the only one there is
	}
	for _, w := range me.Workspaces {
		st.Workspaces = append(st.Workspaces, workspaceStatus{w, w.ID == st.Workspace})
	}
	if me.User.IsAdmin {
		var up updateStatus
		if c.Do(ctx, "GET", "/update", nil, &up) == nil {
			if st.Version == "" {
				st.Version = up.Current
			}
			if up.Available && up.Latest != nil {
				st.UpdateAvailable, st.Latest = true, up.Latest.Version
			}
		}
	}
	return st
}

// inUse is the workspace in use on the server, when it is one of the login's.
func (s contextStatus) inUse() *workspace {
	for _, w := range s.Workspaces {
		if w.Current {
			return &w.workspace
		}
	}
	return nil
}

// ServerVersion asks the server of the context in use for its version,
// quickly: capibox version prints it when there is a context.
func ServerVersion(ctx context.Context) (name, server, version string, err error) {
	s, err := Load()
	if err != nil {
		return "", "", "", err
	}
	c, err := NewClient(s)
	if err != nil {
		return "", "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	warnedVersion = true
	if err := c.Do(ctx, "GET", "/auth/me", nil, nil); err != nil {
		return s.Context, c.Server, "", err
	}
	return s.Context, c.Server, c.LastVersion, nil
}

// overview is GET /infra/summary: what the panel shows first.
type overview struct {
	Kinds      map[string]tally `json:"kinds"`
	Containers tally            `json:"containers"`
	Failed     []problem        `json:"failed"`
	// Unavailable are the kinds the server cannot list.
	Unavailable []string `json:"unavailable,omitempty"`
}

type tally struct {
	Total int `json:"total"`
	OK    int `json:"ok"`
	Busy  int `json:"busy"`
	Bad   int `json:"bad"`
	Off   int `json:"off"`
}

// problem is one that does not work.
type problem struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// more is the command that says more about it.
func (p problem) more() string {
	verb := "show"
	if p.Kind == "job" || p.Kind == "build" {
		verb = "logs" // what it wrote before it failed
	}
	return resource.Command(p.Kind) + " " + verb + " " + quoted(p.Name)
}

// wholeStatus is what capibox status -o json prints.
type wholeStatus struct {
	Server    contextStatus `json:"server"`
	Workspace *workspace    `json:"workspace,omitempty"`
	CLI       cliVersion    `json:"cli"`
	*overview               // only when the server gave it
}

type cliVersion struct {
	Version string `json:"version"`
}

func statusCmd() *cobra.Command {
	var output, project string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Where you are and how things are: the server, the workspace, each kind counted, what does not work",
		Long: `Shows the server and the workspace the next commands act on, then what the
workspace has. Each kind is counted by how it is doing: OK (ready), BUSY
(starting or changing), FAILED and IDLE (stopped, or not in use now). What
does not work follows, each with its reason and the command that shows more.

capibox use lists the other servers and workspaces, and switches to one.`,
		Example: `  capibox status
  capibox status --project Shop
  capibox status -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := Load()
			if err != nil {
				return err
			}
			warnedVersion = true // it is part of the answer
			out := wholeStatus{CLI: cliVersion{Version}}
			out.Server = probe(cmd.Context(), contextEntry{Settings: s, Current: true, Local: s.Context == LocalContext, Environment: environmentDecides()})
			out.Workspace = out.Server.inUse()
			failure := out.Server.err
			switch {
			case failure != nil:
			case out.Workspace != nil:
				if out.overview, err = overviewOf(cmd.Context(), s, *out.Workspace, project); err != nil {
					failure = err
				}
			case s.asked != "":
				failure = fmt.Errorf("no workspace named %q in %s (yours: %s)", s.asked, s.Context, out.Server.names())
			}
			if output == "json" || output == "yaml" {
				out.Server.Workspace, out.Server.Workspaces = "", nil // said once, beside it
				return errors.Join(render(output, out, nil), failure)
			}
			return errors.Join(render(output, out, func(*table) { out.print(project) }), failure)
		},
	}
	projectFlag(cmd, &project, "resources")
	outputFlag(cmd, &output)
	return cmd
}

// overviewOf asks how a workspace's resources are.
func overviewOf(ctx context.Context, s Settings, w workspace, project string) (*overview, error) {
	s.Workspace, s.WorkspaceName, s.asked = w.ID, w.Name, ""
	c, err := NewClient(s)
	if err != nil {
		return nil, err
	}
	var o overview
	if err := c.Do(ctx, "GET", c.ws("/infra/summary")+projectQuery(project), nil, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// names are the workspaces of the login, for a message.
func (s contextStatus) names() string {
	var list []workspace
	for _, w := range s.Workspaces {
		list = append(list, w.workspace)
	}
	return wsNames(list)
}

func (s wholeStatus) print(project string) {
	line := func(label, text string) { fmt.Printf("%-11s%s\n", label+":", text) }
	at := fmt.Sprintf("%s (%s)", s.Server.Name, s.Server.Server)
	if s.Server.Environment {
		at += ", chosen by the environment of this terminal"
	}
	line("Server", at)
	if s.Server.err != nil {
		return // the error says the rest
	}
	line("Version", s.versions())
	if s.Server.Paused {
		line("Paused", "it starts nothing by itself (paused, in its settings)")
	}
	switch {
	case s.Workspace != nil:
		line("Workspace", fmt.Sprintf("%s (your role: %s)", s.Workspace.Name, s.Workspace.Role))
	case len(s.Server.Workspaces) == 0:
		line("Workspace", "none yet: capibox workspace create NAME")
	default:
		line("Workspace", fmt.Sprintf("none chosen: capibox use NAME (yours: %s)", s.Server.names()))
	}
	if s.overview != nil {
		fmt.Println()
		s.overview.print(project)
	}
}

// versions is the server's version, this command's when it is another, and
// the release to update to.
func (s wholeStatus) versions() string {
	out := cmp.Or(s.Server.Version, "unknown")
	if s.Server.Version != "" && s.Server.Version != s.CLI.Version {
		out += "; this command is " + s.CLI.Version
		if olderThan(s.CLI.Version, s.Server.Version) {
			out += " (update it with: capibox local update)"
		}
	}
	if s.Server.UpdateAvailable {
		out += "; " + s.Server.Latest + " is out (capibox admin update)"
	}
	return out
}

func (o overview) print(project string) {
	count := func(n int) string {
		if n == 0 {
			return "-"
		}
		return strconv.Itoa(n)
	}
	t, some, busy := newTable(), 0, 0
	t.head("KIND", "TOTAL", "OK", "BUSY", "FAILED", "IDLE")
	for _, k := range resource.KindNames() {
		if n := o.Kinds[k]; n.Total > 0 {
			t.row(k, count(n.Total), count(n.OK), count(n.Busy), count(n.Bad), count(n.Off))
			some, busy = some+1, busy+n.Busy
		}
	}
	between := "" // the empty line between two paragraphs
	say := func(format string, args ...any) {
		fmt.Printf(between+format+"\n", args...)
		between = "\n"
	}
	runs := o.Kinds["container"].Total + o.Kinds["job"].Total
	switch {
	case some > 0:
		t.flush()
		between = "\n"
	case project == "none":
		say("Nothing outside the projects.")
	case project != "":
		say("Nothing in the project %s yet.", project)
	}
	if o.Containers.OK > 0 {
		where := ""
		if project != "" {
			where = " in the whole workspace"
		}
		say("Running now%s: %s (to see them: capibox running)", where, plural(o.Containers.OK, "container", "containers"))
	}
	if len(o.Unavailable) > 0 {
		say("This server cannot run containers now, so it says nothing about: %s", strings.Join(o.Unavailable, ", "))
	}
	switch {
	case len(o.Failed) > 0:
		say("Not working (%d):", len(o.Failed))
		for _, p := range o.Failed {
			fmt.Printf("  %s/%s: %s\n      %s\n", p.Kind, p.Name, cmp.Or(p.Message, p.Reason, "it does not say why"), p.more())
		}
	case busy > 0:
		say("Nothing failed; %s still starting or changing.", plural(busy, "is", "are"))
	case runs > 0:
		say("Everything works.")
	case project == "" && len(o.Unavailable) == 0:
		say("Nothing runs here yet. A first container: capibox container create site --image nginx:1.27-alpine --port 80")
	}
}
