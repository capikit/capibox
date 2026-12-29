package ctl

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// containerInfo is one of the containers that run, or ran, in the workspace.
type containerInfo struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Image      string            `json:"image"`
	State      string            `json:"state"`
	ExitCode   int               `json:"exitCode"`
	CreatedAt  time.Time         `json:"createdAt"`
	StartedAt  *time.Time        `json:"startedAt"`
	Labels     map[string]string `json:"labels"`
	Network    string            `json:"network"`
	Note       string            `json:"note"`
	FinishedAt *time.Time        `json:"finishedAt"`
}

func runningCmd() *cobra.Command {
	var output string
	var all bool
	cmd := &cobra.Command{
		Use:     "running",
		Aliases: []string{"ps"},
		Short:   "What is running now, one by one: each copy of a container, runs of jobs, containers that run once",
		Long: `Lists what is running now, one by one: each copy of every container, the runs of
jobs and the containers of capibox run. FOR says what each one is part of. The
commands below act on one of them, by its name in the list; to act on every copy
of a container: capibox container.`,
		Example: `  capibox running
  capibox running --all                  # also what ended
  capibox running logs web-1a2b --tail 50
  capibox running exec -it web-1a2b -- sh`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []containerInfo
			if err := c.Do(cmd.Context(), "GET", c.ws("/containers"), nil, &list); err != nil {
				return err
			}
			if !all {
				kept := list[:0]
				for _, ct := range list {
					if ct.State == "running" || ct.State == "paused" {
						kept = append(kept, ct)
					}
				}
				list = kept
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "IMAGE", "STATE", "FOR", "STARTED")
				for _, ct := range list {
					state := ct.State
					if state == "exited" {
						state = fmt.Sprintf("exited (%d)", ct.ExitCode)
					}
					t.row(ct.Name, ct.Image, state, partOf(ct), agoPtr(ct.StartedAt))
				}
			})
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "also those that ended")
	outputFlag(cmd, &output)
	cmd.AddCommand(runningLogsCmd(), runningExecCmd(), runningActionCmd("stop"), runningActionCmd("start"), runningDeleteCmd())
	return cmd
}

// partOf says what runs in a container, from its labels: a copy and a run are
// named NAME-SUFFIX after the container or job they are of.
func partOf(ct containerInfo) string {
	name := ct.Name
	if i := strings.LastIndex(name, "-"); i > 0 {
		name = name[:i]
	}
	switch {
	case ct.Labels["io.capibox.service"] != "":
		return "container/" + name
	case ct.Labels["io.capibox.job"] != "":
		return "job/" + name
	}
	return "runs once"
}

func runningPath(c *Client, name string, more ...string) string {
	return c.ws("/containers/" + strings.Join(append([]string{url.PathEscape(name)}, more...), "/"))
}

func runningLogsCmd() *cobra.Command {
	var tail int
	cmd := &cobra.Command{
		Use:     "logs NAME",
		Short:   "Show what one of them wrote",
		Example: `  capibox running logs web-1a2b --tail 50`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var lines []struct {
				Stream string `json:"stream"`
				Text   string `json:"text"`
			}
			if err := c.Do(cmd.Context(), "GET", runningPath(c, args[0], "logs")+fmt.Sprintf("?tail=%d", tail), nil, &lines); err != nil {
				return err
			}
			for _, l := range lines {
				if l.Stream == "stderr" {
					fmt.Fprintln(stderr, l.Text)
				} else {
					fmt.Println(l.Text)
				}
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&tail, "tail", 300, "how many of the last lines")
	return cmd
}

func runningExecCmd() *cobra.Command {
	var env []string
	var workDir, user string
	var tty, interactive bool
	cmd := &cobra.Command{
		Use:   "exec NAME [flags] -- COMMAND [ARGS...]",
		Short: "Run a command inside one of them",
		Long: `Runs a command inside a running container, among its files and in its network,
and prints what it writes; capibox ends with the command's exit code. What is
piped in goes to the command. With -it the command gets a terminal joined to
this one, as a shell or an editor needs (it closes after 30 minutes with nothing
typed).`,
		Example: `  capibox running exec web-1a2b -- ls -la /app
  capibox running exec db-9f3c -u postgres -- psql -c 'select 1'
  echo 'print(1+1)' | capibox running exec tools-1a2b -- python3 -
  capibox running exec -it web-1a2b -- sh`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			path := "/containers/" + url.PathEscape(args[0])
			if tty {
				if workDir != "" || len(env) > 0 {
					return errors.New("-t does not take --workdir or --env: set them in the shell")
				}
				return exitWith(c.terminal(cmd.Context(), path+"/shell", args[1:], user))
			}
			body := map[string]any{"cmd": args[1:], "workDir": workDir, "user": user}
			if len(env) > 0 {
				body["env"] = keyValues(env)
			}
			return exitWith(c.command(cmd.Context(), path+"/exec", body, pipedInput(interactive), os.Stdout, stderr))
		},
	}
	cmd.Flags().StringArrayVarP(&env, "env", "e", nil, "a variable, `KEY=value` (repeat)")
	cmd.Flags().StringVarP(&workDir, "workdir", "w", "", "folder to run in (default: the container's)")
	cmd.Flags().StringVarP(&user, "user", "u", "", "user to run as (default: the container's; root, a name or uid[:gid])")
	cmd.Flags().BoolVarP(&tty, "tty", "t", false, "give the command a terminal joined to this one")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "send what is typed here to the command too (piped input always goes; implied by -t)")
	return cmd
}

// keyValues reads the variables of a command, KEY=value each.
func keyValues(list []string) map[string]string {
	m := map[string]string{}
	for _, kv := range list {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

func runningActionCmd(action string) *cobra.Command {
	return &cobra.Command{
		Use: action + " NAME",
		Short: map[string]string{
			"stop":  "Stop one of them (a copy is started again: capibox container stop turns the container off)",
			"start": "Start one that stopped (capibox running --all lists them)"}[action],
		Example: "  capibox running " + action + " tools-1a2b",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", runningPath(c, args[0], action), nil, nil); err != nil {
				return err
			}
			fmt.Println(args[0], map[string]string{"stop": "stopped", "start": "started"}[action])
			return nil
		},
	}
}

func runningDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "delete NAME",
		Aliases: []string{"remove"},
		Short:   "End one of them at once and remove it (a new copy takes the place of a copy)",
		Example: "  capibox running delete tools-1a2b",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", runningPath(c, args[0]), nil, nil); err != nil {
				return err
			}
			fmt.Println(args[0], "removed")
			return nil
		},
	}
}
