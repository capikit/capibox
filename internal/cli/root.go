// Package cli defines the capibox command line with cobra. Every command
// reads its configuration through viper (flags > env > capibox.yaml >
// defaults).
package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/capikit/capibox/internal/app"
	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/ctl"
)

type cli struct {
	cfgFile string
	v       *viper.Viper
}

// Execute runs the CLI.
func Execute() error { return newRoot().Execute() }

// newRoot builds the whole command line.
func newRoot() *cobra.Command {
	c := &cli{v: config.New()}
	root := &cobra.Command{
		Use:   "capibox",
		Short: "Containers, domains and jobs on your own server, in a single binary",
		Long: "capibox keeps containers running on your own server, opens them to people on domains\n" +
			"with HTTPS and runs jobs on a schedule. This one binary is the server and the client\n" +
			"that controls servers from any machine.\n\n" +
			"Everything on a server is of a kind, and every kind has its command and the same verbs:\n" +
			"list (ls), show, create, edit and delete (rm). The same things can be written in YAML\n" +
			"files (capibox apply -f FILE); capibox explain shows what each kind takes.\n\n" +
			"They act on one workspace of one server: sign in to a server once with \"capibox login URL\",\n" +
			"see where you are with \"capibox status\" and switch with \"capibox use WORKSPACE\" or\n" +
			"\"capibox use SERVER\"; for a single command, add --workspace NAME or --context SERVER.\n" +
			"A command that changes something prints its target first: → SERVER (address), workspace NAME.\n\n" +
			"\"capibox admin update\" updates that server; \"capibox local update\" updates this machine.\n" +
			"\"capibox local\" acts on this machine's own server (install, start, config), not through a context.",
		SilenceUsage: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			ctl.Begin(cmd)
			// Client commands and those that need no server settings run
			// anywhere, by anyone, without reading the server's config file.
			for p := cmd; p != nil; p = p.Parent() {
				if p.Annotations[noConfig] != "" {
					return nil
				}
			}
			err := config.ReadFile(c.v, c.cfgFile)
			// The service already has what the environment file holds: systemd
			// reads it as root, and the service's user may not be able to.
			var env *config.EnvFileError
			if errors.As(err, &env) && cmd.Annotations[envGiven] != "" {
				fmt.Fprintln(os.Stderr, "warning:", env)
				return nil
			}
			if bad := (viper.ConfigParseError{}); errors.As(err, &bad) {
				return cmp.Or(c.checkFile(), err)
			}
			return err
		},
	}
	// The server's own settings: the config file, the database and how it
	// listens. One set of flags, shared by every command that reads them.
	serverFlags := pflag.NewFlagSet("server", pflag.ContinueOnError)
	serverFlags.StringVar(&c.cfgFile, "config", os.Getenv("CAPIBOX_CONFIG"), "config file (default: $CAPIBOX_CONFIG, ./capibox.yaml, the user config dir, /etc/capibox, then the install folder's config.yaml)")
	config.BindDBFlags(c.v, serverFlags)
	serveFlags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	config.BindServeFlags(c.v, serveFlags)

	ctl.Version = app.Version
	ctl.GlobalFlags(root)
	root.AddGroup(ctl.HelpGroups()...)
	client := map[string]string{noConfig: "1"}
	root.AddCommand(ctl.Commands(client)...)
	root.AddCommand(c.localCmd(serverFlags, serveFlags), versionCmd())

	return root
}

// noConfig marks a command that does not read the server configuration.
const noConfig = "capibox/no-config"

// envGiven marks a command that runs without the environment file when it
// cannot read it.
const envGiven = "capibox/env-given"

func (c *cli) config() *config.Config { return config.Load(c.v) }

// localCmd is "capibox local": this machine's own server, run here and not
// through a context. The service commands (install, start, stop...) are
// right under it; "run" starts the server in the foreground.
func (c *cli) localCmd(serverFlags, serveFlags *pflag.FlagSet) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "local",
		GroupID: ctl.GroupServer,
		Short:   "THIS machine: update its capibox or its server; install the server as a service, start and stop it, its config, accounts, keys and recovery",
		Long: `Commands that act on THIS machine: they run where the server runs and read its
configuration (flags > CAPIBOX_* environment > capibox.env > config file >
defaults), not through a context. To control a server, this one included, use the other commands:
"capibox login URL" (or the context "local" on the server itself) and "capibox status".

install, uninstall, start, stop, restart, enable, disable, status and logs manage the
systemd service under /opt/capibox; run starts the server in the foreground
(without systemd, in a container image).`,
		Example: `  capibox local update                            # this machine, not a context's server
  sudo capibox local install --public-ports
  sudo capibox local user create --email ana@example.com --admin
  sudo capibox local config validate && sudo capibox local restart
  capibox local logs -f
  capibox local run                               # in the foreground
  sudo capibox local recover --install v0.1.29    # with the server down`,
	}
	cmd.PersistentFlags().AddFlagSet(serverFlags)
	run := c.serveCmd(serveFlags)
	run.Use, run.Short, run.Aliases = "run", "Start the server in the foreground (the service runs this)", []string{"serve"}
	run.Annotations = map[string]string{envGiven: "1"}
	users := c.userCmd()
	users.Use, users.Aliases = "user", []string{"users"}
	restore := c.backupCmd().Commands()[0]
	restore.Short = "Put a backup back into data_dir (stop the server first)"
	recover := c.updateCmd()
	recover.Use = "recover"
	cmd.AddCommand(run, c.migrateCmd(), c.configCmd(), users, keygenCmd(), c.rotateKeyCmd(), recover, restore)
	own := c.localUpdateCmd()
	own.Annotations = map[string]string{noConfig: "1"}
	cmd.AddCommand(own)
	for _, sub := range serviceCmd().Commands() {
		sub.Annotations = map[string]string{noConfig: "1"}
		cmd.AddCommand(sub)
	}
	noOtherWords(cmd)
	return cmd
}

// noOtherWords makes the commands under one refuse a word that they would
// pass over: "migrate statsu" is not a migration.
func noOtherWords(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		if sub.Args == nil && sub.Runnable() {
			sub.Args = cobra.NoArgs
		}
		noOtherWords(sub)
	}
}
