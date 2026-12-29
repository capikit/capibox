package ctl

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/resource"
)

// wholeTree is the client's part of the command line.
func wholeTree() *cobra.Command {
	root := &cobra.Command{Use: "capibox", SilenceErrors: true, SilenceUsage: true}
	GlobalFlags(root)
	root.AddGroup(HelpGroups()...)
	root.AddCommand(Commands(map[string]string{"x": "1"})...)
	return root
}

// eachCommand calls do for every command below c.
func eachCommand(c *cobra.Command, do func(*cobra.Command)) {
	for _, sub := range c.Commands() {
		do(sub)
		eachCommand(sub, do)
	}
}

// The help shows the commands under their headings, in the order somebody new
// needs them.
func TestCommandTree(t *testing.T) {
	root := wholeTree()
	var got []string
	for _, g := range root.Groups() {
		var names []string
		for _, c := range root.Commands() {
			if c.GroupID == g.ID {
				names = append(names, c.Name())
			}
		}
		got = append(got, g.Title+" "+strings.Join(names, " "))
	}
	want := []string{
		"Servers (which server a command acts on: capibox status): login logout status use",
		"What runs, and how people get to it: container domain job run",
		"What it is made of: image build registry volume secret config",
		"Who reaches what: network service firewall addresses",
		"Looking at all of it: events top running",
		"Your keys, the workspace and the server: key workspace admin",
		"Files and reference: apply diff export explain api",
		"This machine (runs here, not through a context): ", // internal/cli adds it
	}
	if !slices.Equal(got, want) {
		t.Errorf("the headings and their commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range root.Commands() {
		if c.GroupID == "" {
			t.Errorf("%s is under no heading", c.Name())
		}
		if c.Annotations["x"] == "" {
			t.Errorf("%s would read the server's own settings", c.Name())
		}
	}

	// A kind that is new in the catalog needs a place here.
	for _, k := range resource.KindNames() {
		if c, _, err := root.Find([]string{k}); err != nil || c.Name() != k {
			t.Errorf("the kind %s is under no heading of kindsOf", k)
		}
	}

	for _, path := range []string{
		"container create", "container edit", "container exec", "container port-forward", "container cp", "container templates", "container visits",
		"domain create", "domain logs", "job run", "job stop", "image create", "image build", "image prune", "build run", "build logs", "registry create", "registry edit",
		"volume cp", "volume file write", "volume file delete", "secret create", "config edit", "network list", "service request", "firewall edit", "addresses create",
		"running logs", "running exec", "running stop", "running start", "running delete",
		"workspace list", "workspace show", "workspace create", "workspace edit", "workspace use", "workspace leave", "workspace delete",
		"workspace member add", "workspace member edit", "workspace member delete", "workspace project show", "workspace project create", "workspace project delete",
		"workspace quota", "workspace audit",
		"admin update", "admin update list", "admin user disable", "admin invite delete", "admin backup create", "admin https set", "admin manifest", "admin audit",
	} {
		if c, rest, err := root.Find(strings.Fields(path)); err != nil || len(rest) > 0 || c.CommandPath() != "capibox "+path {
			t.Errorf("capibox %s: not found (%v, %v)", path, rest, err)
		}
	}
	// What people type out of habit.
	for path, want := range map[string]string{"container ls": "list", "domain rm": "delete", "secret get": "show", "containers": "container", "registries": "registry",
		"container run": "create", "ps": "running", "running ps": "running", "running rm": "delete", "ws": "workspace", "workspace members ls": "list", "admin backups rm": "delete"} {
		if c, _, err := root.Find(strings.Fields(path)); err != nil || c.Name() != want {
			t.Errorf("capibox %s is %v, want %s", path, c.CommandPath(), want)
		}
	}
	// These were of another product, or said the same as list, edit or delete.
	for _, path := range []string{"infra", "workflow", "app", "table", "room", "connection", "update", "auth", "ctl", "settings"} {
		if c, _, _ := root.Find([]string{path}); c != nil && c != root {
			t.Errorf("capibox %s answers", path)
		}
	}
	for _, path := range []string{"workspace key", "workspace folder", "workspace connection", "workspace member set-role", "workspace project rename", "volume remove", "volume read",
		"running top", "admin module", "container attach", "container detach"} {
		if _, rest, err := root.Find(strings.Fields(path)); err == nil && len(rest) == 0 {
			t.Errorf("capibox %s answers", path)
		}
	}
}

// Every group speaks the same way: no two commands answer to one name, the
// short forms work everywhere and a wrong word is named.
func TestGroupsSpeakTheSame(t *testing.T) {
	root := wholeTree()
	eachCommand(root, func(c *cobra.Command) {
		seen := map[string]bool{}
		for _, s := range c.Commands() {
			for _, n := range append([]string{s.Name()}, s.Aliases...) {
				if seen[n] {
					t.Errorf("%s: two commands answer to %q", c.CommandPath(), n)
				}
				seen[n] = true
			}
		}
		if s := short[c.Name()]; s != "" && !c.HasAlias(s) {
			t.Errorf("%s does not answer to %s", c.CommandPath(), s)
		}
	})
	for args, want := range map[string]string{
		"container restar api":                      `unknown command "restar" for "capibox container" (it has: list, show, create, edit, delete, `,
		"workspace member insert ana --role editor": `unknown command "insert" for "capibox workspace member" (it has: list, add, edit, delete)`,
		"admin invite make --days 3":                `unknown command "make" for "capibox admin invite" (it has: list, delete)`,
	} {
		root.SetArgs(strings.Fields(args))
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("capibox %s: %v, want %s", args, err, want)
		}
	}
	// A group that does nothing alone shows its help, and only alone.
	for _, group := range []string{"admin", "volume file"} {
		if out, _, err := run(t, strings.Fields(group)...); err != nil || !strings.Contains(out, "Available Commands:") {
			t.Errorf("capibox %s: %v\n%s", group, err, out)
		}
		if out, _, err := run(t, append(strings.Fields(group), "nope")...); err == nil || out != "" || !strings.Contains(err.Error(), `unknown command "nope" for "capibox `+group+`" (it has: `) {
			t.Errorf("capibox %s nope: %v\n%s", group, err, out)
		}
	}
	// A flag that is not there is still what is wrong with a right command.
	root.SetArgs([]string{"container", "list", "--nope"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "unknown flag: --nope") {
		t.Errorf("a wrong flag: %v", err)
	}
}

// The wrong number of words is answered with how the command is written.
func TestWrongWordsShowHowItIsWritten(t *testing.T) {
	for args, want := range map[string]string{
		"container show":                         "something is missing: capibox container show NAME",
		"container create":                       "something is missing: capibox container create NAME",
		"volume cp a":                            "something is missing: capibox volume cp SRC DST",
		"container exec site":                    "something is missing: capibox container exec NAME [flags] -- COMMAND [ARGS...]",
		"container delete web worker":            "too many words: capibox container delete NAME",
		"use Harbor Coffee":                      "too many words (a name with spaces goes in quotes): capibox use [WORKSPACE | SERVER | SERVER/WORKSPACE]",
		"workspace project create Harbor Coffee": "too many words (a name with spaces goes in quotes): capibox workspace project create NAME",
		"events container":                       `capibox events takes no words, only flags: "container" is one too many (capibox events --help)`,
		"container list site":                    "this lists all of them; one alone: capibox container show site",
		"volume ls data":                         "this lists all of them; one alone: capibox volume show data, and the files in it: capibox volume file list data",
		"run":                                    "name the image to run: capibox run alpine:3 -- date",
	} {
		if out, _, err := run(t, strings.Fields(args)...); err == nil || err.Error() != want || out != "" {
			t.Errorf("capibox %s: %v, want %s\n%s", args, err, want, out)
		}
	}
	eachCommand(wholeTree(), func(c *cobra.Command) {
		if c.Args == nil {
			t.Errorf("%s takes any words and says nothing of the ones it does not use", c.CommandPath())
		}
	})
}

// "list" says what it lists in every group, each in its own words.
func TestListSaysWhat(t *testing.T) {
	said := map[string]string{}
	eachCommand(wholeTree(), func(c *cobra.Command) {
		if c.Name() != "list" {
			return
		}
		if other, ok := said[c.Short]; ok || len(c.Short) < 12 || strings.HasPrefix(c.Short, " (") {
			t.Errorf("%s says %q, like %q", c.CommandPath(), c.Short, other)
		}
		said[c.Short] = c.CommandPath()
	})
	// Every kind, the groups of listSays, volume file and admin update.
	if want := len(resource.Kinds()) + len(listSays) + 2; len(said) != want {
		t.Errorf("%d lists, want %d: %v", len(said), want, said)
	}
}

// The words are those of this product: what a command says of a field is
// about its own kind, and nothing is called what it was before.
func TestWordsOfTheHelp(t *testing.T) {
	for _, c := range KindCommands() {
		k := resource.KindOf(c.Name())
		for _, verb := range c.Commands() {
			f := verb.Flags().Lookup("set")
			if takes := (verb.Name() == "create" || verb.Name() == "edit") && len(k.Fields) > 0; f == nil || !takes {
				if (f != nil) != takes {
					t.Errorf("capibox %s %s has --set: %v, want %v", k.Name, verb.Name(), f != nil, takes)
				}
				continue
			}
			example, _, _ := strings.Cut(strings.TrimPrefix(f.Usage, "set any field by its path, `PATH=value`: "), " (")
			spec := map[string]any{}
			if err := resource.SetPath(spec, example); err != nil {
				t.Errorf("capibox %s %s --set %s: %v", k.Name, verb.Name(), example, err)
			}
			for name := range spec {
				if !slices.ContainsFunc(k.Fields, func(f resource.Field) bool { return f.Name == name }) {
					t.Errorf("capibox %s %s: the example of --set names %q, which %s does not have", k.Name, verb.Name(), name, article(k.Name))
				}
			}
		}
	}
	old := regexp.MustCompile(`(?i)\b(applications?|workflows?|executions?|rooms?|replicas?|instance administrators?|infra(structure)?)\b`)
	actions := regexp.MustCompile(`\binfra\.[a-z]+\.`) // as the activity log writes them
	root := wholeTree()
	eachCommand(root, func(c *cobra.Command) {
		text := c.Short + "\n" + c.Long + "\n" + c.Example + "\n" + c.LocalFlags().FlagUsages()
		if w := old.FindString(actions.ReplaceAllString(text, "")); w != "" {
			t.Errorf("%s says %q", c.CommandPath(), w)
		}
		if strings.HasSuffix(c.Short, ".") || c.Short == "" || strings.ToUpper(c.Short[:1]) != c.Short[:1] {
			t.Errorf("%s: %q is not said like the others", c.CommandPath(), c.Short)
		}
		if strings.Contains(c.Use, " ") && c.Example == "" {
			t.Errorf("%s takes more than its name and has no example", c.CommandPath())
		}
		for _, l := range strings.Split(c.Long, "\n") {
			if len([]rune(l)) > 100 {
				t.Errorf("%s: a line of %d characters: %s", c.CommandPath(), len([]rune(l)), l)
			}
		}
	})
}

// shellWords splits a line as a shell does; what is in $( ) becomes "x".
func shellWords(line string) []string {
	line = regexp.MustCompile(`\$\([^)]*\)`).ReplaceAllString(line, "x")
	var out []string
	var word strings.Builder
	quote, in := rune(0), false
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote, in = r, true
		case quote == 0 && r == ' ':
			if in {
				out = append(out, word.String())
			}
			word.Reset()
			in = false
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, word.String())
	}
	return out
}

// Every example can be typed as it is: the command is the one it is shown
// for, or one that is there, and it takes those words and flags.
func TestExamplesCanBeTyped(t *testing.T) {
	seen := 0
	eachCommand(wholeTree(), func(c *cobra.Command) {
		own := false
		for _, line := range strings.Split(c.Example, "\n") {
			_, typed, ok := strings.Cut(line, "capibox ")
			if !ok || strings.HasPrefix(typed, "local ") || strings.Contains(line, "/opt/capibox") { // of internal/cli; a path
				continue
			}
			for _, end := range []string{"  #", "   #", " | ", " && ", " > ", " < "} {
				typed, _, _ = strings.Cut(typed, end)
			}
			words := shellWords(typed)
			at, rest, err := wholeTree().Find(words) // a fresh one: flags keep what was typed
			if err != nil {
				t.Errorf("help of %s: capibox %s: %v", c.CommandPath(), typed, err)
				continue
			}
			seen++
			own = own || at.CommandPath() == c.CommandPath() || strings.HasPrefix(at.CommandPath(), c.CommandPath()+" ")
			if err := at.ParseFlags(rest); err != nil {
				t.Errorf("help of %s: capibox %s: %v", c.CommandPath(), typed, err)
				continue
			}
			if err := at.ValidateArgs(at.Flags().Args()); err != nil {
				t.Errorf("help of %s: capibox %s: %v", c.CommandPath(), typed, err)
			}
		}
		if c.Example != "" && !own {
			t.Errorf("no example of %s is about it:\n%s", c.CommandPath(), c.Example)
		}
	})
	if seen < 200 {
		t.Errorf("only %d examples were tried", seen)
	}
}
