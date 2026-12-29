package ctl

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/resource"
)

// What the shell offers when somebody presses Tab where a name goes: the
// names of what exists on the server in use.

// tabWait is how long Tab waits for the server. After it nothing is offered,
// and the line that is being typed goes on.
var tabWait = time.Second

// names is where the names that a command takes come from.
type names func(ctx context.Context) []string

// namesOf are the names that the verbs of a group take, nil for a group whose
// verbs take something else.
func namesOf(group string) names {
	switch group {
	case "workspace":
		return workspaceNames
	case "project":
		return projectNames
	case "running":
		return listed(func(c *Client) string { return c.ws("/containers") })
	case "file": // capibox volume file list VOLUME
		return kindNames("volume")
	}
	return kindNames(group)
}

// kindNames are the names of one kind.
func kindNames(kind string) names {
	k := resource.KindOf(kind)
	if k == nil {
		return nil
	}
	return listed(func(c *Client) string { return c.resourcePath(k.Name, "") })
}

var projectNames = listed(func(c *Client) string { return c.ws("/projects") })

// listed are the names in a list of the workspace in use. Whatever goes wrong
// there are none: an error would end up in the line of somebody typing.
func listed(path func(*Client) string) names {
	return func(ctx context.Context) []string {
		ctx, cancel := context.WithTimeout(ctx, tabWait)
		defer cancel()
		warnedVersion = true
		c, err := connectIn(ctx)
		if err != nil {
			return nil
		}
		var list []struct {
			Name string `json:"name"`
		}
		if err := c.Do(ctx, "GET", path(c), nil, &list); err != nil {
			return nil
		}
		var out []string
		for _, one := range list {
			out = append(out, one.Name)
		}
		return out
	}
}

// offerNames lets Tab complete what a verb of a group takes.
func offerNames(group, verb *cobra.Command) {
	words := strings.Fields(verb.Use)
	of := namesOf(group.Name())
	if len(words) < 2 || of == nil || verb.ValidArgsFunction != nil {
		return
	}
	switch strings.Trim(words[1], "[].") {
	case "SRC":
		verb.ValidArgsFunction = offerSides(of)
	case "NAME", "VOLUME":
		if verb.Name() == "create" && group.Name() != "image" { // the name is a new one
			of = func(context.Context) []string { return nil }
		}
		verb.ValidArgsFunction = offer(of, strings.HasSuffix(words[1], "..."))
	}
}

// offer completes a name, and more than one for a command that takes several.
func offer(of names, several bool) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 && !several {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return slices.DeleteFunc(of(cmd.Context()), func(name string) bool {
			return !strings.HasPrefix(name, typed) || slices.Contains(args, name)
		}), cobra.ShellCompDirectiveNoFileComp
	}
}

// offerSides completes the two sides of a copy: NAME:PATH on the server, and
// a path of this computer, which the shell knows how to complete.
func offerSides(of names) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		remote := func(side string) bool { return strings.Contains(side, ":") }
		switch {
		case len(args) > 1 || remote(typed):
			return nil, cobra.ShellCompDirectiveNoFileComp
		case len(args) == 1 && remote(args[0]), strings.HasPrefix(typed, "."), strings.Contains(typed, "/"):
			return nil, cobra.ShellCompDirectiveDefault
		}
		var out []string
		for _, name := range of(cmd.Context()) {
			if strings.HasPrefix(name, typed) {
				out = append(out, name+":")
			}
		}
		return out, cobra.ShellCompDirectiveNoSpace
	}
}
