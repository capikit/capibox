package ctl

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/resource"
)

// registryLogin gets the password of a registry login without it being typed
// in the command, where the shell's history would keep it.
type registryLogin struct {
	create bool
	piped  bool // --password-stdin
}

// registryPassword adds to registry create or edit what they say of the
// password.
func registryPassword(cmd *cobra.Command, create bool) *registryLogin {
	l := &registryLogin{create: create}
	when := `With --server or --username, it asks for the password without showing it. Enter
keeps the one it has, which only serves the same server.`
	if create {
		when = "It asks for the password without showing it."
	}
	cmd.Long = strings.TrimSpace(cmd.Long + "\n\n" + when + `

In a script, --password-stdin reads the password from standard input. --password
VALUE works too, but the shell's history keeps it.`)
	cmd.Flags().BoolVar(&l.piped, "password-stdin", false, "read the password from standard input")
	cmd.Flags().Lookup("password").Usage = "the password or access token (leave it out to be asked, or see --password-stdin)"
	return l
}

// password puts in o the password to send, asking for it when that is what is
// left. fileOnStdin says that standard input is already taken by the file.
func (l *registryLogin) password(c *Client, o *resource.Object, fileOnStdin, dryRun bool) error {
	_, given := o.Spec["password"]
	_, server := o.Spec["server"]
	_, username := o.Spec["username"]
	switch {
	case l.piped && given:
		return errors.New("give the password once: with --password-stdin, with --password or in the file")
	case l.piped && fileOnStdin:
		return errors.New("standard input is the file (-f -): put the password in it, or the file somewhere else")
	case !l.piped && (given || dryRun || !l.create && !server && !username):
		return nil
	}
	if !dryRun {
		c.announceTarget(true) // whoever types a password sees first which server it goes to
	}
	if l.piped {
		pass, err := pipedPassword()
		if err != nil {
			return err
		}
		o.Spec["password"] = pass
		return nil
	}
	prompt := "Password or access token"
	if !l.create {
		prompt += " (Enter keeps the one it has)"
	}
	pass, err := readHidden(prompt)
	switch {
	case errors.Is(err, errNoTerminal) && l.create:
		return errors.New("a registry login needs its password: capibox registry create ... --password-stdin < FILE reads it from a file")
	case errors.Is(err, errNoTerminal):
		return nil // the server says when it cannot do without it
	case err != nil:
		return err
	case pass == "" && l.create:
		return errors.New("no password was typed: nothing was created")
	case pass != "":
		o.Spec["password"] = pass
	}
	return nil
}

// pipedPassword reads the password from standard input: a file or what another
// command prints, or what is typed when it is a terminal.
func pipedPassword() (string, error) {
	pass, err := readHidden("Password or access token")
	if errors.Is(err, errNoTerminal) {
		var data []byte
		data, err = readStdin()
		pass = strings.TrimRight(string(data), "\r\n")
	}
	if err == nil && pass == "" {
		err = errors.New("standard input has no password in it")
	}
	return pass, err
}
