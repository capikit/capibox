package ctl

import (
	"net/url"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/domain"
)

// auditCmd shows a workspace's activity, or the server's own (server).
func auditCmd(server bool) *cobra.Command {
	var output, projectName, action, actor string
	var limit int
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Show the workspace's activity log (admins)",
		Example: `  capibox workspace audit --limit 20
  capibox workspace audit --action infra.secret.,member. -o json
  capibox workspace audit --project Billing
  capibox workspace audit -o csv > audit.csv`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// The server's own log is of no workspace.
			at := connect
			if server {
				at = connectServer
			}
			c, err := at()
			if err != nil {
				return err
			}
			path := c.ws("/audit")
			if server {
				path = "/audit"
			}
			q := url.Values{}
			if limit > 0 && (output != "csv" || cmd.Flags().Changed("limit")) {
				q.Set("limit", strconv.Itoa(limit))
			}
			if action != "" {
				q.Set("action", action)
			}
			if actor != "" {
				q.Set("actor", actor)
			}
			if projectName != "" {
				p, err := c.project(cmd.Context(), projectName)
				if err != nil {
					return err
				}
				q.Set("projectId", p.ID)
			}
			if output == "csv" {
				q.Set("format", "csv")
				var data []byte
				if err := c.Do(cmd.Context(), "GET", path+"?"+q.Encode(), nil, &data); err != nil {
					return err
				}
				_, err = os.Stdout.Write(data)
				return err
			}
			var list []domain.AuditEvent
			if err := c.Do(cmd.Context(), "GET", path+"?"+q.Encode(), nil, &list); err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				head := []string{"WHEN", "WHO", "VIA", "ACTION", "TARGET"}
				if server {
					head = append(head, "FROM")
				}
				t.head(head...)
				for _, e := range list {
					who := e.UserName
					if who == "" {
						who = e.Actor
					}
					target := e.TargetName
					if target == "" {
						target = e.Target
					}
					row := []string{e.CreatedAt.Local().Format("2006-01-02 15:04:05"), dash(who), dash(e.Via), e.Action, dash(target)}
					if server {
						row = append(row, dash(e.IP))
					}
					t.row(row...)
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json, yaml or csv")
	if server {
		cmd.Short = "Show what happened to the server: sign-ins, accounts, invites, backups, updates"
		cmd.Example = `  capibox admin audit --limit 20
  capibox admin audit --action auth.,user.
  capibox admin audit -o csv > server.csv`
	} else {
		cmd.Flags().StringVar(&projectName, "project", "", "only this project")
	}
	cmd.Flags().StringVar(&action, "action", "", "only actions that start with this (infra.container., member.add); several with commas")
	cmd.Flags().StringVar(&actor, "actor", "", "only what was done by: user (a person, or a program with their key) or system (capibox itself)")
	cmd.Flags().IntVar(&limit, "limit", 50, "most entries (csv: 1000 unless given)")
	return cmd
}
