package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

// Projects put the resources of a workspace in groups. Every kind takes
// --project: in its list, only the project's; when it is created or edited,
// the project it is put in.

// projectQuery is the ?project= of a list ("" when not filtered); the API
// takes a project's id or name, or "none".
func projectQuery(name string) string {
	if name == "" {
		return ""
	}
	return "?project=" + url.QueryEscape(name)
}

// projectFlag adds --project to a list command.
func projectFlag(cmd *cobra.Command, to *string, what string) {
	cmd.Flags().StringVar(to, "project", "", `only the `+what+` of this project ("none": those in no project)`)
}

// project is one as the server lists it: with how many of each kind it has.
type project struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Infra       int            `json:"infra"`
	Kinds       map[string]int `json:"kinds"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

func (c *Client) projects(ctx context.Context) ([]project, error) {
	var list []project
	return list, c.Do(ctx, "GET", c.ws("/projects"), nil, &list)
}

// project finds one by its name or id.
func (c *Client) project(ctx context.Context, ref string) (project, error) {
	list, err := c.projects(ctx)
	if err != nil {
		return project{}, err
	}
	var names []string
	for _, p := range list {
		if strings.EqualFold(p.Name, ref) || p.ID == ref {
			return p, nil
		}
		names = append(names, p.Name)
	}
	if len(names) == 0 {
		return project{}, fmt.Errorf("no project named %q: the workspace has none", ref)
	}
	return project{}, fmt.Errorf("no project named %q (projects: %s)", ref, strings.Join(names, ", "))
}

func projectCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "project",
		Aliases: []string{"projects"},
		Short:   "Projects: groups of what the workspace has; list, show, create, edit and delete them",
		Long: `Lists the workspace's projects and what each has. A project only puts together
what belongs together; it does not keep anything apart: containers of two
projects reach each other the same. Put something in one with --project, when it
is created or later:

  capibox container create shop --image nginx:1.27-alpine --project Billing
  capibox domain edit shop.example.com --project Billing`,
		Example: `  capibox workspace project
  capibox workspace project create Billing --description "Invoices and payments"
  capibox workspace project show Billing
  capibox workspace project edit Billing --name Finance
  capibox workspace project delete Finance --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			list, err := c.projects(cmd.Context())
			if err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "HAS", "DESCRIPTION", "CHANGED")
				for _, p := range list {
					t.row(p.Name, dash(domain.CountKinds(p.Kinds)), dash(p.Description), ago(p.UpdatedAt))
				}
			})
		},
	}
	outputFlag(cmd, &output)
	cmd.AddCommand(projectShowCmd(), projectCreateCmd(), projectEditCmd(), projectDeleteCmd())
	return cmd
}

func projectShowCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "show NAME",
		Short:   "Show a project and what is in it",
		Example: `  capibox workspace project show Billing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			p, err := c.project(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if output == "json" || output == "yaml" {
				return render(output, p, nil)
			}
			// Read before anything is printed: an error is not half an answer.
			var has []resource.Object
			for _, k := range resource.KindNames() {
				if p.Kinds[k] == 0 {
					continue
				}
				var list []resource.Object
				if err := c.Do(cmd.Context(), "GET", c.resourcePath(k, "")+projectQuery(p.ID), nil, &list); err != nil {
					return err
				}
				has = slices.Concat(has, list)
			}
			fmt.Printf("Project:     %s (%s)\n", p.Name, p.ID)
			if p.Description != "" {
				fmt.Printf("Description: %s\n", p.Description)
			}
			fmt.Printf("Changed:     %s\n\n", ago(p.UpdatedAt))
			if len(has) == 0 {
				fmt.Println("Nothing is in it yet.")
				return nil
			}
			t := newTable()
			t.head("KIND", "NAME", "STATE")
			for _, o := range has {
				t.row(o.Kind, o.Name, stateOf(o))
			}
			t.flush()
			return nil
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

func projectCreateCmd() *cobra.Command {
	var description string
	cmd := &cobra.Command{
		Use:     "create NAME",
		Short:   "Create a project",
		Example: `  capibox workspace project create Billing --description "Invoices and payments"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var p domain.Project
			if err := c.Do(cmd.Context(), "POST", c.ws("/projects"), map[string]any{"name": args[0], "description": description}, &p); err != nil {
				return err
			}
			fmt.Printf("Created project %q (%s).\n", p.Name, p.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "what the project is for")
	return cmd
}

func projectEditCmd() *cobra.Command {
	var name, description string
	cmd := &cobra.Command{
		Use:     "edit NAME",
		Short:   "Change a project's name or description",
		Example: `  capibox workspace project edit Billing --name Finance --description "Invoices"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]any{}
			if cmd.Flags().Changed("name") {
				body["name"] = name
			}
			if cmd.Flags().Changed("description") {
				body["description"] = description
			}
			if len(body) == 0 {
				return errors.New("nothing to change: use --name or --description")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			p, err := c.project(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			var out domain.Project
			if err := c.Do(cmd.Context(), "PATCH", c.ws("/projects/"+url.PathEscape(p.ID)), body, &out); err != nil {
				return err
			}
			fmt.Printf("Updated project %q.\n", out.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "new name")
	cmd.Flags().StringVar(&description, "description", "", "new description")
	return cmd
}

func projectDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete NAME",
		Short: "Delete an empty project (a workspace keeps at least one)",
		Long: `Deletes a project with nothing in it. Put what it has in another project first
(capibox container edit NAME --project OTHER), or delete it: with anything left,
the answer says what, and the project stays.`,
		Example: `  capibox workspace project delete Old --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			p, err := c.project(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := confirmDelete(yes, "project", p.Name); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws("/projects/"+url.PathEscape(p.ID)), nil, nil); err != nil {
				return err
			}
			fmt.Printf("Deleted project %q.\n", p.Name)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return cmd
}
