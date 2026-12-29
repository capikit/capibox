package ctl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/domain"
)

// "capibox workspace": the workspaces an account is in, what is done to a
// whole one, and its members, projects, quota and activity log.

func workspaceCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "workspace",
		Aliases: []string{"workspaces", "ws"},
		Short:   "Your workspaces, and the members, projects, quota and activity log of the one in use",
		Long: `Lists your workspaces, * on the one in use. Each holds its own containers,
domains, secrets and all the rest, and its members see only what is in it. The
commands member, project, quota and audit are about the one in use; add
--workspace NAME for another.`,
		Example: `  capibox workspace
  capibox workspace create Marketing
  capibox workspace use Marketing   # switch to it (also: capibox use Marketing)
  capibox workspace show            # what the one in use holds
  capibox workspace edit Marketing --name "Marketing and sales"
  capibox workspace member add ana@example.com --role editor
  capibox workspace leave Marketing
  capibox workspace delete Marketing`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			wss, err := c.workspaces(cmd.Context())
			if err != nil {
				return err
			}
			return render(output, wss, func(t *table) {
				t.head("", "NAME", "ROLE", "ID")
				for _, w := range wss {
					cur := ""
					if w.ID == c.Workspace {
						cur = "*"
					}
					t.row(cur, w.Name, w.Role, w.ID)
				}
			})
		},
	}
	outputFlag(cmd, &output)
	cmd.AddCommand(workspaceShowCmd(), workspaceCreateCmd(), workspaceEditCmd(), useWorkspaceCmd(), workspaceLeaveCmd(), workspaceDeleteCmd(),
		memberCmd(), projectCmd(), quotaCmd(), auditCmd(false))
	return cmd
}

// at turns the client to one of the login's workspaces, by name or id (""
// keeps the one in use), so what it announces names that one. inUse tells
// whether it was in use already.
func (c *Client) at(ctx context.Context, name string) (w workspace, inUse bool, err error) {
	list, err := c.workspaces(ctx)
	if err != nil {
		return w, false, err
	}
	if name == "" && c.Workspace == "" {
		if err := c.onlyWorkspace(ctx); err != nil {
			return w, false, err
		}
	}
	name = cmp.Or(name, c.Workspace)
	w, ok := pick(list, name)
	if !ok {
		return w, false, fmt.Errorf("no workspace named %q in %s (yours: %s)", name, c.Context, wsNames(list))
	}
	inUse = w.ID == c.Workspace
	c.Workspace, c.WorkspaceName = w.ID, w.Name
	return w, inUse, nil
}

// wholeWorkspace is a workspace with what it holds.
type wholeWorkspace struct {
	domain.WorkspaceWithRole
	Contents domain.WorkspaceContents `json:"contents"`
}

func (c *Client) wholeWorkspace(ctx context.Context) (wholeWorkspace, error) {
	var w wholeWorkspace
	err := c.Do(ctx, "GET", c.ws(""), nil, &w)
	return w, err
}

// holds says in a line what is in a workspace.
func holds(c domain.WorkspaceContents) string {
	return cmp.Or(domain.CountKinds(c.Infra), "nothing yet")
}

func workspaceShowCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "show [NAME]",
		Short: "Show what a workspace holds and your role in it (default: the one in use)",
		Example: `  capibox workspace show
  capibox workspace show Marketing -o json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			if _, _, err := c.at(cmd.Context(), strings.Join(args, "")); err != nil {
				return err
			}
			whole, err := c.wholeWorkspace(cmd.Context())
			if err != nil {
				return err
			}
			if output == "json" || output == "yaml" {
				return render(output, whole, nil)
			}
			fmt.Printf("Workspace: %s (%s)\n", whole.Name, whole.ID)
			fmt.Printf("Your role: %s\n", whole.Role)
			fmt.Printf("Members:   %d\n", whole.Contents.Members)
			fmt.Printf("Projects:  %d\n", whole.Contents.Projects)
			fmt.Printf("Holds:     %s\n", holds(whole.Contents))
			if n := whole.Contents.Manifests; n > 0 {
				fmt.Printf("Kept by:   %s of the server's manifests folder\n", plural(n, "file", "files"))
			}
			return nil
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

func workspaceCreateCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "create NAME",
		Short:   "Create a workspace (you own it)",
		Example: `  capibox workspace create Marketing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			var w workspace
			if err := c.Do(cmd.Context(), "POST", "/workspaces", map[string]any{"name": args[0]}, &w); err != nil {
				return err
			}
			fmt.Printf("Created workspace %q (%s). Switch to it with: capibox use %s\n", w.Name, w.ID, quoted(w.Name))
			return nil
		},
	}
}

func workspaceEditCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "edit NAME",
		Short: "Rename a workspace you own",
		Long: `Gives a workspace another name; everything in it stays as it is. Logins of other
computers go on working. Files of the server's manifests folder find a
workspace by its name: rename its folder there too.`,
		Example: `  capibox workspace edit Marketing --name "Marketing and sales"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return errors.New("nothing to change: use --name")
			}
			c, err := connectServer()
			if err != nil {
				return err
			}
			w, _, err := c.at(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			was := w.Name
			if err := c.Do(cmd.Context(), "PATCH", c.ws(""), map[string]any{"name": name}, &w); err != nil {
				return err
			}
			fmt.Printf("The workspace %s is now called %s.\n", was, w.Name)
			return rememberWorkspace(w.ID, w)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the new name")
	return cmd
}

func workspaceLeaveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "leave NAME",
		Short: "Leave a workspace somebody else owns",
		Long: `Takes you out of a workspace; what you made in it stays. To come back, its
owner or an admin has to add you again. The owner passes the workspace on first
(capibox workspace member edit EMAIL --role owner), or deletes it.`,
		Example: `  capibox workspace leave Marketing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			w, inUse, err := c.at(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := confirm(yes, fmt.Sprintf("You will no longer see the workspace %s. Leave it?", w.Name)); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", c.ws("/leave"), nil, nil); err != nil {
				return err
			}
			fmt.Printf("You left the workspace %s.\n", w.Name)
			return c.gone(cmd.Context(), w, inUse)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return cmd
}

func workspaceDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete NAME",
		Short: "Delete a workspace you own, once it is empty",
		Long: `Deletes a workspace for good, with its projects, its members' places in it and
its activity log. What runs in it is deleted first, by hand (containers, domains,
volumes and the rest): with anything left, the command says what, and deletes
nothing. It asks for the workspace's name. Backups made before still have it.`,
		Example: `  capibox workspace delete Marketing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			w, inUse, err := c.at(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			whole, err := c.wholeWorkspace(cmd.Context())
			if err != nil {
				return err
			}
			if whole.Contents.InUse() != "" {
				return &domain.WorkspaceInUse{Contents: whole.Contents}
			}
			fmt.Fprintf(stderr, "The workspace %s has %s and %s.\n", w.Name,
				plural(whole.Contents.Projects, "project", "projects"), plural(whole.Contents.Members, "member", "members"))
			if err := confirmDelete(yes, "the workspace", w.Name); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws("?name="+url.QueryEscape(w.Name)), nil, nil); err != nil {
				return err
			}
			fmt.Printf("Deleted the workspace %s.\n", w.Name)
			return c.gone(cmd.Context(), w, inUse)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return cmd
}

// gone forgets a workspace this login no longer has, in the saved logins too,
// and says how to go on when it was the one in use.
func (c *Client) gone(ctx context.Context, w workspace, inUse bool) error {
	if err := rememberWorkspace(w.ID, workspace{}); err != nil || !inUse {
		return err
	}
	list, err := c.workspaces(ctx)
	if err != nil || len(list) == 0 {
		fmt.Println("You are in no workspace now. Create one with: capibox workspace create NAME")
		return nil
	}
	fmt.Printf("It was the one in use. Choose another with: capibox use %s (yours: %s)\n", quoted(list[0].Name), wsNames(list))
	return nil
}

// rememberWorkspace puts a workspace's new name in the saved logins that are
// in it, or takes it out of them when now is empty.
func rememberWorkspace(id string, now workspace) error {
	f, _, err := readCtlFile()
	if err != nil {
		return err
	}
	changed := false
	for i := range f.Contexts {
		if f.Contexts[i].Workspace == id {
			f.Contexts[i].Workspace, f.Contexts[i].WorkspaceName, changed = now.ID, now.Name, true
		}
	}
	if f.Local != nil && f.Local.Workspace == id {
		f.Local, changed = &localChoice{Workspace: now.ID, WorkspaceName: now.Name}, true
		if now.ID == "" {
			f.Local = nil
		}
	}
	if !changed {
		return nil
	}
	_, err = writeCtlFile(f)
	return err
}
