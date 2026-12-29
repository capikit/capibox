package ctl

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// Groups of the command line: the headings of "capibox --help".
const (
	GroupContext = "context"
	GroupRuns    = "runs"
	GroupMadeOf  = "made-of"
	GroupReach   = "reach"
	GroupLook    = "look"
	GroupAccount = "account"
	GroupFiles   = "files"
	GroupServer  = "server"
)

// HelpGroups are the headings of "capibox --help", in order.
func HelpGroups() []*cobra.Group {
	return []*cobra.Group{
		{ID: GroupContext, Title: "Servers (which server a command acts on: capibox status):"},
		{ID: GroupRuns, Title: "What runs, and how people get to it:"},
		{ID: GroupMadeOf, Title: "What it is made of:"},
		{ID: GroupReach, Title: "Who reaches what:"},
		{ID: GroupLook, Title: "Looking at all of it:"},
		{ID: GroupAccount, Title: "Your keys, the workspace and the server:"},
		{ID: GroupFiles, Title: "Files and reference:"},
		{ID: GroupServer, Title: "This machine (runs here, not through a context):"},
	}
}

// kindsOf puts each kind of the catalog under a heading, in the order the help
// shows them.
var kindsOf = map[string][]string{
	GroupRuns:   {"container", "domain", "job"},
	GroupMadeOf: {"image", "build", "registry", "volume", "secret", "config"},
	GroupReach:  {"network", "service", "firewall", "addresses"},
}

// Commands builds the client commands of capibox: a group for each kind of
// the catalog, all with the same verbs (list, show, create, edit, delete), and
// those about the server, the workspace and files. annotations marks them as
// not needing the server's config file.
func Commands(annotations map[string]string) []*cobra.Command {
	cobra.EnableCommandSorting = false // the order below is the order of the help
	var out []*cobra.Command
	add := func(group string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = group
			out = append(out, c)
		}
	}
	kinds := KindCommands()
	addKinds := func(group string) {
		for _, name := range kindsOf[group] {
			for _, c := range kinds {
				if c.Name() == name {
					add(group, c)
				}
			}
		}
	}
	add(GroupContext, loginCmd(), logoutCmd(), statusCmd(), useCmd())
	addKinds(GroupRuns)
	add(GroupRuns, runCmd())
	addKinds(GroupMadeOf)
	addKinds(GroupReach)
	add(GroupLook, eventsCmd(), topCmd(), runningCmd())
	add(GroupAccount, keyCmd(), workspaceCmd(), adminCmd())
	add(GroupFiles, applyCmd(), diffCmd(), exportCmd(), explainCmd(), apiCmd())

	for _, c := range out {
		normalize(c)
		c.Annotations = annotations
		c.SilenceUsage = true
	}
	return out
}

func adminCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Administer the server: its version, accounts, invites, backups, HTTPS, manifests folder and activity log",
		Long: `What concerns the server as a whole, for its administrators. It acts on the
server in use, from any machine; what has to be done on the server itself is in
capibox local.`,
		Example: `  capibox admin update
  capibox admin user
  capibox admin backup create
  capibox admin audit`,
	}
	cmd.AddCommand(updateCmd(), userCmd(), inviteCmd(), backupCmd(), httpsCmd(), manifestCmd(), auditCmd(true))
	return cmd
}

// short are the forms people type out of habit: they work in every group.
var short = map[string]string{"list": "ls", "show": "get", "delete": "rm"}

// normalize gives every group the same words: the short forms of its verbs,
// "list" where the group lists when called alone, and errors that say what to
// type instead.
func normalize(c *cobra.Command) {
	if says := listSays[c.CommandPath()]; says != "" && !hasChild(c, "list") {
		list := &cobra.Command{
			Use:   "list",
			Short: says + " (the same as capibox " + c.CommandPath() + " alone)",
			Args:  c.Args,
			RunE:  c.RunE,
		}
		list.Flags().AddFlagSet(c.LocalNonPersistentFlags())
		subs := c.Commands()
		c.RemoveCommand(subs...)
		c.AddCommand(append([]*cobra.Command{list}, subs...)...)
	}
	for _, sub := range c.Commands() {
		if s := short[sub.Name()]; s != "" {
			sub.Aliases = append(sub.Aliases, s)
		}
		offerNames(c, sub)
		normalize(sub)
	}
	if c.Flags().Lookup("project") != nil {
		// Refused for a flag that is shared with the group, which has it already.
		_ = c.RegisterFlagCompletionFunc("project", func(cmd *cobra.Command, _ []string, typed string) ([]string, cobra.ShellCompDirective) {
			return offer(projectNames, false)(cmd, nil, typed)
		})
	}
	if c.HasSubCommands() {
		// "capibox workspace members ad --role editor" would only hear that
		// --role is unknown: say that the word before it is not a command.
		c.SetFlagErrorFunc(func(at *cobra.Command, err error) error {
			if words := at.Flags().Args(); at.HasSubCommands() && len(words) > 0 {
				return notACommand(at, words[0])
			}
			return err
		})
		if !c.Runnable() {
			// Alone it shows its help, and so did a wrong word after it, as
			// if all had gone well: a script would not notice.
			c.Run, c.Args = func(c *cobra.Command, _ []string) { _ = c.Help() }, cobra.NoArgs
			c.DisableFlagsInUseLine = true
		}
	}
	if check := c.Args; check != nil {
		c.Args = func(c *cobra.Command, words []string) error {
			if err := check(c, words); err != nil {
				return sayHow(c, words, err)
			}
			return nil
		}
	}
}

// notACommand refuses a word that no command of a group answers to.
func notACommand(group *cobra.Command, word string) error {
	var has []string
	for _, s := range group.Commands() {
		if s.IsAvailableCommand() {
			has = append(has, s.Name())
		}
	}
	return fmt.Errorf("unknown command %q for %q (it has: %s)", word, group.CommandPath(), strings.Join(has, ", "))
}

// counted is how cobra refuses a number of words: "accepts 1 arg(s), received
// 0", "requires at least 2 arg(s), only received 1".
var counted = regexp.MustCompile(`(\d+) arg\(s\).* received (\d+)`)

// sayHow turns what cobra says of the words it was given, which names nothing,
// into how the command is written. What a command says itself stays.
func sayHow(c *cobra.Command, words []string, err error) error {
	n := counted.FindStringSubmatch(err.Error())
	if n == nil {
		switch {
		case !strings.HasPrefix(err.Error(), "unknown command"):
			return err
		case c.HasSubCommands():
			return notACommand(c, words[0])
		}
		return fmt.Errorf("%s takes no words, only flags: %q is one too many (%[1]s --help)", c.CommandPath(), words[0])
	}
	written := strings.TrimSuffix(c.UseLine(), " [flags]")
	takes, _ := strconv.Atoi(n[1])
	switch got, _ := strconv.Atoi(n[2]); {
	case got <= takes:
		return errors.New("something is missing: " + written)
	case strings.HasPrefix(c.CommandPath()+" ", "capibox workspace ") || c.Name() == "use": // the names people give
		return errors.New("too many words (a name with spaces goes in quotes): " + written)
	}
	return errors.New("too many words: " + written)
}

// listSays is what "list" shows in each group that lists when called alone.
var listSays = map[string]string{
	"running":           "List what runs now, one by one",
	"workspace":         "List your workspaces",
	"workspace member":  "List the workspace's members and their roles",
	"workspace project": "List the workspace's projects",
	"admin user":        "List the server's accounts",
	"admin invite":      "List the invites",
	"admin backup":      "List the backups, where they are and when the next one is made",
}

func hasChild(c *cobra.Command, name string) bool {
	for _, s := range c.Commands() {
		if s.Name() == name {
			return true
		}
	}
	return false
}
