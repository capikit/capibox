package ctl

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/infra/resource"
)

// The commands of the kinds: one group for each, made from the kinds'
// catalog, with the same grammar for all of them:
//
//	capibox <kind> list | show NAME | create NAME | edit NAME | delete NAME
//	capibox <kind> <action> NAME ...      (logs, exec, restart, run…)
//
// Changing the copies, the image or anything else is changing that field
// (edit, or apply a file): there are no separate commands that would
// drift from the stored definition.

// outcome is what create, edit, delete and apply answer.
type outcome desk.Outcome

func (o outcome) line() string {
	verb := o.Action
	if o.DryRun && o.Action != "unchanged" {
		verb = "would be " + o.Action
	}
	line := fmt.Sprintf("%s/%s %s", o.Kind, o.Name, verb)
	if o.Note != "" {
		line += ": " + o.Note
	}
	return line
}

func printOutcomes(list []outcome, output string) error {
	if output == "json" || output == "yaml" {
		return render(output, list, nil)
	}
	for _, o := range list {
		fmt.Println(o.line())
		if len(o.Domains) > 0 {
			fmt.Println("  " + desk.LeadNowhere(o.Domains))
		}
		if len(o.Filled) > 0 {
			fmt.Println("  written by the template:")
			for _, p := range o.Filled {
				fmt.Println("  " + p.String())
			}
		}
		if ch := resource.FormatChanges(o.Changes); ch != "" && o.Action != "created" && o.Action != "deleted" {
			for _, l := range strings.Split(strings.TrimRight(ch, "\n"), "\n") {
				fmt.Println("  " + l)
			}
		}
	}
	return nil
}

// resourcePath is the API path of a kind, a resource or below it.
func (c *Client) resourcePath(kind, name string, more ...string) string {
	p := "/infra/" + kind
	if name != "" {
		p += "/" + url.PathEscape(name)
	}
	for _, m := range more {
		p += "/" + m
	}
	return c.ws(p)
}

// KindCommands are the groups of every kind.
func KindCommands() []*cobra.Command {
	var out []*cobra.Command
	for _, k := range resource.Kinds() {
		out = append(out, kindCommand(k))
	}
	return out
}

func kindCommand(k resource.Kind) *cobra.Command {
	list := kindListCmd(k)
	verbs := "The same verbs as every kind: " + strings.Join(k.Verbs(), ", ") + "."
	if !k.Edit {
		verbs = "Its verbs: " + strings.Join(k.Verbs(), ", ") + " (" + article(k.Name) + " is not edited: create another)."
	}
	root := &cobra.Command{
		Use:   k.Name,
		Short: headline(k.Help),
		Long: strings.Join(wrap(k.Title+": "+k.Help+". Alone, it lists them.", 80), "\n") + fmt.Sprintf(`

%s
In a file: capibox apply -f, capibox diff -f and capibox export %s.
Its fields: capibox explain %s`, verbs, k.Name, k.Name),
		Example: strings.Join([]string{"  " + resource.Command(k.Name), exampleOf(k, "create", samples[k.Name].create[:1]),
			exampleOf(k, "show", nil), exampleOf(k, "delete", nil)}, "\n"),
		Args: cobra.NoArgs,
		RunE: list.RunE,
	}
	if many := kindPlural(k.Name); !strings.Contains(many, " ") {
		root.Aliases = []string{many}
	}
	root.Flags().AddFlagSet(list.Flags())
	root.AddCommand(list, kindShowCmd(k))
	if k.Create {
		root.AddCommand(kindWriteCmd(k, "create"))
	}
	if k.Edit {
		root.AddCommand(kindWriteCmd(k, "edit"))
	}
	if k.Delete {
		root.AddCommand(kindDeleteCmd(k))
	}
	for _, a := range k.Actions {
		if k.Name == "volume" && volumeFileVerbs[a.Name] != "" {
			continue // capibox volume file
		}
		root.AddCommand(actionCmd(k, a))
	}
	switch k.Name {
	case "container":
		root.AddCommand(containerCpCmd(k))
	case "volume":
		root.AddCommand(volumeCpCmd(), volumeFileCmd(k))
	case "image":
		root.AddCommand(imageBuildCmd())
	}
	return root
}

// headline is as much of a kind's description as fits on a line of the help:
// capibox KIND --help has all of it.
func headline(s string) string {
	for _, end := range []string{"; ", ". ", ": "} {
		if i := strings.Index(s, end); i > 0 && len(s) > 100 {
			s = s[:i]
		}
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// article names one of a kind ("addresses" already reads as several).
func article(kind string) string {
	switch kind {
	case "image":
		return "an image"
	case "addresses":
		return "an addresses list"
	case "registry":
		return "a registry login"
	}
	return "a " + kind
}

// kindPlural names several of a kind.
func kindPlural(kind string) string {
	switch kind {
	case "addresses":
		return "addresses lists"
	case "registry":
		return "registries"
	}
	return kind + "s"
}

func kindListCmd(k resource.Kind) *cobra.Command {
	var output, project string
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List the " + kindPlural(k.Name) + " of the workspace",
		Example: exampleOf(k, "list", []string{"", "--project Shop", "-o json"}),
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			one := fmt.Sprintf("%s show %s", resource.Command(k.Name), args[0])
			if k.Name == "volume" {
				one += ", and the files in it: capibox volume file list " + args[0]
			}
			return fmt.Errorf("this lists all of them; one alone: %s", one)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []resource.Object
			if err := c.Do(cmd.Context(), "GET", c.resourcePath(k.Name, "")+projectQuery(project), nil, &list); err != nil {
				return err
			}
			if output == "yaml" {
				objs := make([]resource.Object, 0, len(list))
				for _, o := range list {
					objs = append(objs, o.Clean())
				}
				b, err := resource.EncodeYAML(objs...)
				if err != nil {
					return err
				}
				_, err = os.Stdout.Write(b)
				return err
			}
			return render(output, list, func(t *table) {
				rows := [][]string{{"NAME", "STATE", "SUMMARY", "OPENS AT", "PROJECT", "AGE"}}
				some := false // of them open at an address
				for _, o := range list {
					summary, created, at := "", "", opensAt(o)
					if o.Status != nil {
						summary = o.Status.Summary
					}
					if o.Meta != nil && !o.Meta.CreatedAt.IsZero() {
						created = ago(o.Meta.CreatedAt)
					}
					some = some || at != ""
					rows = append(rows, []string{o.Name, stateOf(o), dash(summary), dash(at), dash(o.Project), dash(created)})
				}
				if room := screenWidth(); !some || room > 0 && lineWidth(rows) > room {
					for i := range rows {
						rows[i] = slices.Delete(rows[i], 3, 4)
					}
				}
				t.head(rows[0]...)
				for _, r := range rows[1:] {
					t.row(r...)
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "table (default), yaml or json")
	projectFlag(cmd, &project, kindPlural(k.Name))
	return cmd
}

// opensAt is the address a domain opens at: "" for any other kind, and while
// nobody can open it.
func opensAt(o resource.Object) string {
	if o.Kind != "domain" || o.Status == nil {
		return ""
	}
	details, _ := o.Status.Details.(map[string]any)
	at, _ := details["url"].(string)
	return at
}

// stateOf is how a resource is, with the reason when there is one.
func stateOf(o resource.Object) string {
	switch {
	case o.Status == nil:
		return resource.StateUnknown
	case o.Status.Reason != "":
		return o.Status.State + " (" + o.Status.Reason + ")"
	}
	return o.Status.State
}

func kindShowCmd(k resource.Kind) *cobra.Command {
	var output string
	name := samples[k.Name].name
	cmd := &cobra.Command{
		Use:     "show NAME",
		Short:   "Show " + article(k.Name) + ": its fields and how it is",
		Example: exampleOf(k, "show", []string{name, name + " -o yaml   # as a file"}),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var o resource.Object
			if err := c.Do(cmd.Context(), "GET", c.resourcePath(k.Name, args[0]), nil, &o); err != nil {
				return err
			}
			switch output {
			case "yaml":
				b, err := resource.EncodeYAML(o.Clean())
				if err != nil {
					return err
				}
				_, err = os.Stdout.Write(b)
				return err
			case "json":
				return render("json", o, nil)
			}
			if follows(k.Name) {
				w, err := whyOf(cmd.Context(), c, k.Name, args[0])
				if err != nil {
					return err
				}
				fmt.Print(w.text())
				if !w.Works {
					return nil
				}
				o.Status = nil // said above
				fmt.Println()
			}
			describe(o)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "a description (default), yaml (the file) or json")
	return cmd
}

// describe prints a resource for people: how it is, then its file.
func describe(o resource.Object) {
	fmt.Printf("%s/%s\n", o.Kind, o.Name)
	if st := o.Status; st != nil {
		line := "State:    " + st.State
		if st.Summary != "" && st.Summary != st.State {
			line += ", " + st.Summary
		}
		fmt.Println(line)
		if why := strings.Trim(st.Reason+": "+st.Message, ": "); why != "" {
			fmt.Printf("Reason:   %s\n", why)
		}
	}
	if m := o.Meta; m != nil {
		if m.Owner != "" {
			fmt.Printf("Owner:    %s\n", m.Owner)
		}
		if !m.UpdatedAt.IsZero() {
			fmt.Printf("Changed:  %s\n", ago(m.UpdatedAt))
		}
	}
	if b, err := resource.EncodeYAML(o.Clean()); err == nil {
		fmt.Println("\n" + strings.TrimRight(string(b), "\n"))
	}
	if st := o.Status; st != nil && st.Details != nil {
		if b, err := json.Marshal(st.Details); err == nil {
			var generic any
			_ = json.Unmarshal(b, &generic)
			fmt.Println()
			_ = render("yaml", map[string]any{"status": generic}, nil)
		}
	}
}

// typedValues keeps what was typed for a field, each time its flag was
// given: FieldValue reads it, the same as a form's. Its type is only for the
// help, which says what to write.
type typedValues struct {
	list *[]string
	what string
}

func (v typedValues) String() string { return "" }
func (v typedValues) Type() string   { return v.what }
func (v typedValues) Set(s string) error {
	*v.list = append(*v.list, s)
	return nil
}

// typedFlag adds the flag of a field or of an action's argument.
func typedFlag(cmd *cobra.Command, f resource.Field, help string) *[]string {
	list := new([]string)
	cmd.Flags().Var(typedValues{list, f.Typed()}, f.FlagName(), help)
	if f.Type == "bool" {
		cmd.Flags().Lookup(f.FlagName()).NoOptDefVal = "true"
	}
	return list
}

// specFlags adds a flag for each field; read gives the values of those that
// were typed.
func specFlags(cmd *cobra.Command, fields []resource.Field) (read func() (map[string]any, error)) {
	typed := map[string]*[]string{}
	for _, f := range fields {
		help := f.Help
		switch {
		case f.Name == "env": // its own help shows the form of a file
			help = "a variable, or a key of a secret or config: NAME=value, NAME=secret:db/password, NAME=config:site/lang (repeat)"
		case f.Type == "map":
			help += " (repeat)"
		case f.Type == "strings":
			help += " (repeat, or a,b)"
		}
		typed[f.Name] = typedFlag(cmd, f, help)
	}
	return func() (map[string]any, error) {
		spec := map[string]any{}
		for _, f := range fields {
			if !cmd.Flags().Changed(f.FlagName()) {
				continue
			}
			v, err := resource.FieldValue(f, *typed[f.Name])
			if err != nil {
				return nil, err
			}
			spec[f.Name] = v
		}
		return spec, nil
	}
}

// fieldFlags adds the flags of a kind: its fields, and what every resource
// has. read gives what was typed, as an object to create or merge.
func fieldFlags(cmd *cobra.Command, k resource.Kind) (read func() (resource.Object, error)) {
	fields := specFlags(cmd, k.Fields)
	var sets []string
	if len(k.Fields) > 0 { // a network has only its name
		cmd.Flags().StringArrayVar(&sets, "set", nil, "set any field by its path, `PATH=value`: "+samples[k.Name].set+" (repeat)")
	}
	labels := cmd.Flags().StringArray("label", nil, "a label, `KEY=value` (KEY- removes it; repeat)")
	project := cmd.Flags().String("project", "", `the project it is in ("none": in no project)`)
	return func() (resource.Object, error) {
		spec, err := fields()
		o := resource.Object{Kind: k.Name, Spec: spec}
		if err != nil {
			return o, err
		}
		for _, s := range sets {
			if err := resource.SetPath(o.Spec, s); err != nil {
				return o, err
			}
		}
		if len(*labels) > 0 {
			o.Labels = map[string]string{}
			for _, l := range *labels {
				if key, ok := strings.CutSuffix(l, "-"); ok && !strings.Contains(l, "=") {
					o.Labels[key] = ""
					continue
				}
				key, v, ok := strings.Cut(l, "=")
				if !ok {
					return o, fmt.Errorf("--label %q: write KEY=value", l)
				}
				o.Labels[key] = v
			}
		}
		o.Project = *project
		return o, nil
	}
}

// kindWriteCmd is create or edit.
func kindWriteCmd(k resource.Kind, verb string) *cobra.Command {
	var file, output string
	var dryRun bool
	cmd := &cobra.Command{Args: cobra.ExactArgs(1)}
	if k.ImageNames {
		cmd.Use = verb + " IMAGE"
	} else {
		cmd.Use = verb + " NAME"
	}
	detach := true
	if verb == "create" && k.Name == "container" {
		cmd.Aliases = []string{"run"} // capibox run is once, to its end
		cmd.Short = "Create a container and keep it running, from flags or a file"
		cmd.Long = `Creates the container and waits until it works, or says why it does not
(--detach leaves at once). It is kept running from then on: started again when
it stops, and changed with capibox container edit.

For a program that runs once, to its end: capibox run IMAGE.`
		cmd.Example = exampleOf(k, verb, samples[k.Name].create)
		cmd.Flags().BoolVarP(&detach, "detach", "d", false, "do not wait until it works")
	} else if verb == "create" {
		cmd.Short = "Create " + article(k.Name) + " from flags or a file"
		if k.Name == "image" {
			cmd.Aliases = []string{"pull"}
			cmd.Short = "Download an image and keep it on the server"
			cmd.Long = `Downloads an image from its registry. One that is there is downloaded again
when the registry has a newer one under the same name; the containers that run
it take the new one when they are restarted.`
		}
		cmd.Example = exampleOf(k, verb, samples[k.Name].create)
	} else {
		cmd.Short = "Change fields of " + article(k.Name) + "; the others keep their values"
		cmd.Long = `Changes only the fields given (flags, --set or a file with just those fields);
the others keep their values. With no change given, in a terminal, it opens
the resource in your editor ($EDITOR) and saves what you change.`
		cmd.Example = exampleOf(k, verb, samples[k.Name].edit)
	}
	read := fieldFlags(cmd, k)
	var login *registryLogin
	if k.Name == "registry" {
		login = registryPassword(cmd, verb == "create")
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "read the fields from a YAML file (- for standard input)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only show what would change")
	cmd.Flags().StringVarP(&output, "output", "o", "", "what changed as yaml or json")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		o, err := read()
		if err != nil {
			return err
		}
		if file != "" {
			data, err := readInput(file)
			if err != nil {
				return err
			}
			fromFile, err := oneFrom(data, k)
			if err != nil {
				return err
			}
			for key, v := range o.Spec {
				fromFile.Spec[key] = v
			}
			if o.Project != "" {
				fromFile.Project = o.Project
			}
			if o.Labels != nil {
				fromFile.Labels = o.Labels
			}
			o = fromFile
		}
		o.Kind, o.Name = k.Name, args[0]
		c, err := connect()
		if err != nil {
			return err
		}
		if login != nil {
			if err := login.password(c, &o, file == "-", dryRun); err != nil {
				return err
			}
		}
		if verb == "edit" && file == "" && len(o.Spec) == 0 && o.Labels == nil && o.Project == "" {
			if o, err = editInEditor(cmd.Context(), c, k, args[0]); err != nil {
				return err
			}
		}
		q := ""
		if dryRun {
			q = "?dryRun=1"
		}
		var out outcome
		if verb == "create" {
			err = c.Do(cmd.Context(), "POST", c.resourcePath(k.Name, "")+q, o, &out)
		} else {
			err = c.Do(cmd.Context(), "PATCH", c.resourcePath(k.Name, args[0])+q, o, &out)
		}
		if err != nil {
			return err
		}
		if err := printOutcomes([]outcome{out}, output); err != nil || detach || dryRun || output != "" {
			return err
		}
		return waitWorks(cmd.Context(), c, k.Name, args[0])
	}
	return cmd
}

// waitEvery is the time between two looks of a command that waits for
// something. Tests shorten it.
var waitEvery = time.Second

// Waiting for a container that was just made: for how long, and how long a
// failure stands before it is told (an image being fetched again, a program
// that needs a second try).
var (
	waitMost   = 3 * time.Minute
	waitFailed = 5 * time.Second
)

// waitWorks follows a container until it works, and says how it is reached,
// or why it does not work and how to look further.
func waitWorks(ctx context.Context, c *Client, kind, name string) error {
	start, failing, last := time.Now(), time.Time{}, ""
	undone := "" // an update undone before this one is old news
	for look := 0; ; look++ {
		var o resource.Object
		if err := c.Do(ctx, "GET", c.resourcePath(kind, name), nil, &o); err != nil {
			return err
		}
		st := resource.Status{State: resource.StateUnknown}
		if o.Status != nil {
			st = *o.Status
		}
		more := "\nLook further: capibox container show " + name + ", capibox container logs " + name
		if look == 0 && st.Reason == "RolledBack" {
			undone = st.Message
		}
		switch state := st.State; {
		case state == resource.StateReady && st.Reason == "RolledBack" && st.Message != undone:
			if w, err := whyOf(ctx, c, kind, name); err == nil && w.Refused != nil {
				return w.notWorking()
			}
			return errors.New(st.Message + more)
		case state == resource.StateReady:
			fmt.Printf("it works: %s\n", st.Summary)
			if port := o.Spec["port"]; port != nil && o.Spec["login"] == nil { // one with a login is not for browsers
				fmt.Printf("give it an address: capibox domain create shop.example.com --to %s\n", name)
			}
			return nil
		case state == resource.StateStopped, state == resource.StateIdle:
			fmt.Println(dash(st.Summary))
			return nil
		case state == resource.StateFailed, state == resource.StateProgressing && st.Reason == "Updating" && st.Message != "":
			// It does not work, or its new version does not while the one
			// before goes on answering.
			if failing.IsZero() {
				failing = time.Now()
			}
			if time.Since(failing) >= waitFailed {
				if w, err := whyOf(ctx, c, kind, name); err == nil && (!w.Works || w.Reason != nil) {
					return w.notWorking()
				}
				return fmt.Errorf("it was made, and does not work yet: %s%s", st.Message, more)
			}
		default:
			failing = time.Time{}
			if line := strings.TrimSpace(st.Summary + " " + st.Message); line != last {
				fmt.Println("waiting:", line)
				last = line
			}
		}
		if time.Since(start) > waitMost {
			return fmt.Errorf("it was made, and is still starting after %s: %s%s", waitMost, st.Message, more)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitEvery):
		}
	}
}

// oneFrom reads the one resource a file describes, for a command about the
// kind k: the file need not say it.
func oneFrom(data []byte, k resource.Kind) (resource.Object, error) {
	objs, err := resource.DecodeAs(data, k.Name)
	if err != nil {
		return resource.Object{}, err
	}
	if len(objs) != 1 {
		return resource.Object{}, fmt.Errorf("the file has %d resources, and this command takes one: capibox apply -f takes them all", len(objs))
	}
	if is := resource.KindOf(objs[0].Kind); is == nil || is.Name != k.Name {
		return resource.Object{}, fmt.Errorf("the file describes a %s, not %s", objs[0].Kind, article(k.Name))
	}
	return objs[0], nil
}

// editInEditor opens the resource's file in $EDITOR and returns what the
// person changed.
func editInEditor(ctx context.Context, c *Client, k resource.Kind, name string) (resource.Object, error) {
	if _, typed := terminal(); !typed {
		return resource.Object{}, errors.New("say what to change (flags, --set or -f FILE)")
	}
	var cur resource.Object
	if err := c.Do(ctx, "GET", c.resourcePath(k.Name, name), nil, &cur); err != nil {
		return cur, err
	}
	b, err := resource.EncodeYAML(cur.Clean())
	if err != nil {
		return cur, err
	}
	f, err := os.CreateTemp("", "capibox-"+k.Name+"-*.yaml")
	if err != nil {
		return cur, err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		return cur, err
	}
	f.Close()
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	run := exec.CommandContext(ctx, parts[0], append(parts[1:], f.Name())...)
	run.Stdin, run.Stdout, run.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := run.Run(); err != nil {
		return cur, fmt.Errorf("the editor ended with an error: %w", err)
	}
	after, err := os.ReadFile(f.Name())
	if err != nil {
		return cur, err
	}
	o, err := oneFrom(after, k)
	if err != nil {
		return cur, err
	}
	// A field taken out of the file is removed.
	for key := range cur.Spec {
		if _, ok := o.Spec[key]; !ok {
			o.Spec[key] = nil
		}
	}
	// So is a label (an empty value removes it).
	for key := range cur.Labels {
		if _, ok := o.Labels[key]; !ok {
			if o.Labels == nil {
				o.Labels = map[string]string{}
			}
			o.Labels[key] = ""
		}
	}
	return o, nil
}

func kindDeleteCmd(k resource.Kind) *cobra.Command {
	var yes, dryRun bool
	var output string
	name := samples[k.Name].name
	cmd := &cobra.Command{
		Use:     "delete NAME",
		Short:   "Delete " + article(k.Name),
		Example: exampleOf(k, "delete", []string{name, name + " --yes"}),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if !dryRun {
				if !yes && k.Name == "container" {
					// The domains it would leave leading nowhere, before asking.
					var plan outcome
					if err := c.Do(cmd.Context(), "DELETE", c.resourcePath(k.Name, args[0])+"?dryRun=1", nil, &plan); err != nil {
						return err
					}
					if len(plan.Domains) > 0 {
						fmt.Fprintln(stderr, desk.LeadNowhere(plan.Domains))
					}
				}
				if err := confirmDelete(yes, k.Name, args[0]); err != nil {
					return err
				}
			}
			q := ""
			if dryRun {
				q = "?dryRun=1"
			}
			var out outcome
			if err := c.Do(cmd.Context(), "DELETE", c.resourcePath(k.Name, args[0])+q, nil, &out); err != nil {
				return err
			}
			return printOutcomes([]outcome{out}, output)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask first")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only check it could be deleted")
	cmd.Flags().StringVarP(&output, "output", "o", "", "the answer as yaml or json")
	return cmd
}

// takeSeveral are the actions done to as many as are named: capibox container
// stop web worker.
var takeSeveral = map[string]bool{"start": true, "stop": true, "restart": true}

// actionCmd is one action of a kind: capibox container restart api.
func actionCmd(k resource.Kind, a resource.Action) *cobra.Command {
	cmd := &cobra.Command{Use: a.Name + " NAME", Short: strings.ToUpper(a.Help[:1]) + a.Help[1:], Args: cobra.ExactArgs(1),
		Example: exampleOf(k, a.Name, samples[k.Name].actions[a.Name])}
	if a.Scope == resource.ScopeKind {
		cmd.Use, cmd.Args = a.Name, cobra.NoArgs
	} else if takeSeveral[a.Name] {
		cmd.Use, cmd.Args = a.Name+" NAME...", cobra.MinimumNArgs(1)
	}
	switch a.Mode {
	case resource.ModeStream:
		return logsCmd(k, cmd)
	case resource.ModeTerminal:
		return shellCmd(k, cmd)
	case resource.ModeTunnel:
		return portForwardCmd(k, cmd)
	}
	if a.Name == "exec" {
		return execCmd(k, cmd)
	}
	typed := map[string]*[]string{}
	for _, f := range a.Args {
		typed[f.Name] = typedFlag(cmd, f, f.Help)
	}
	var output string
	var dryRun, wait bool
	var timeout time.Duration
	cmd.Flags().StringVarP(&output, "output", "o", "", "the whole answer, as yaml or json")
	if a.Write {
		cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only say what it would do")
	}
	if k.Name == "build" && a.Name == "run" {
		buildWaitFlags(cmd, &wait, &timeout)
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("timeout") && !wait {
			return errors.New("--timeout says how long --wait waits: give both")
		}
		c, err := connect()
		if err != nil {
			return err
		}
		in := map[string]any{}
		for _, f := range a.Args {
			if !cmd.Flags().Changed(f.FlagName()) {
				continue
			}
			v, err := resource.FieldValue(f, *typed[f.Name])
			if err != nil {
				return err
			}
			if len(args) > 1 {
				return fmt.Errorf("--%s goes with one %s, not with several", f.FlagName(), k.Name)
			}
			in[f.Name] = v
		}
		name := ""
		if len(args) == 1 {
			name = args[0]
		}
		act := func(name string) (out any, err error) {
			err = c.Do(cmd.Context(), "POST", c.resourcePath(k.Name, name, "actions", a.Name), map[string]any{"args": in, "dryRun": dryRun}, &out)
			return out, err
		}
		if len(args) > 1 {
			return actOnEach(k.Name, a.Name, args, output, act)
		}
		if a.Name == "wait" {
			return c.waitFor(cmd.Context(), k.Name, name, in, output)
		}
		out, err := act(name)
		if err != nil {
			return err
		}
		switch {
		case a.Name != "run" || dryRun:
		case wait:
			return waitBuilt(cmd.Context(), c, name, out, timeout, output)
		case output == "":
			fmt.Printf("%s/%s started; what it writes: %s logs %s%s\n", k.Name, name, resource.Command(k.Name), name, map[bool]string{true: " -f"}[k.Name == "job"])
			return nil
		}
		return printAction(a.Name, out, output)
	}
	return cmd
}

// actOnEach does an action to each one named. One that fails does not keep
// the others from being done: what failed is told at the end, as the
// command's error.
func actOnEach(kind, action string, names []string, output string, act func(name string) (any, error)) error {
	var bad []error
	answers := []any{}
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			continue
		}
		who := kind + "/" + name
		named := func(text string) bool {
			return strings.Contains(text, who) || strings.Contains(text, strconv.Quote(name))
		}
		out, err := act(name)
		if err != nil {
			if !named(err.Error()) {
				err = fmt.Errorf("%s: %w", who, err)
			}
			bad = append(bad, err)
			continue
		}
		line := actionLine(action, out)
		if output != "" || line == "" {
			answers = append(answers, out)
			continue
		}
		if !named(line) {
			line = who + ": " + line
		}
		fmt.Println(line)
	}
	if output != "" || len(answers) > 0 {
		bad = append(bad, render(output, answers, nil))
	}
	return errors.Join(bad...)
}

// logsCmd prints what a container's copies wrote, each line marked with the
// name of its copy, or a run of a job; -f goes on with the new lines.
func logsCmd(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var follow bool
	var tail int
	var which, output string
	of := "copy"
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines")
	cmd.Flags().IntVar(&tail, "tail", 200, "how many of the last lines")
	if k.Name == "job" {
		of = "run"
		cmd.Example = "  capibox job logs backup\n  capibox job logs backup -f\n  capibox job logs backup --run 01h2x --tail 50"
		cmd.Flags().StringVar(&which, "run", "", "this run, by its id or the start of it (default: the last)")
		cmd.Flags().StringVarP(&output, "output", "o", "", "the run, its status and output, as yaml or json")
	} else {
		cmd.Example = fmt.Sprintf("  %s logs api\n  %s logs api -f\n  %s logs api --tail 50 --copy api-1a2b", resource.Command(k.Name), resource.Command(k.Name), resource.Command(k.Name))
		cmd.Flags().StringVar(&which, "copy", "", "only this copy")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := connect()
		if err != nil {
			return err
		}
		if output != "" {
			var out any
			err := c.Do(cmd.Context(), "POST", c.resourcePath(k.Name, args[0], "actions", "logs"), map[string]any{"args": map[string]any{of: which, "tail": tail}}, &out)
			if err != nil {
				return err
			}
			return render(output, out, nil)
		}
		q := url.Values{"tail": {strconv.Itoa(tail)}}
		if follow {
			q.Set("follow", "1")
		}
		if which != "" {
			q.Set(of, which)
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		resp, err := c.Stream(ctx, "GET", c.resourcePath(k.Name, args[0], "logs")+"?"+q.Encode(), nil, "")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(os.Stdout, resp.Body)
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	return cmd
}

func execCmd(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var which, user, workDir string
	var env []string
	var tty, interactive bool
	cmd.Use = "exec NAME [flags] -- COMMAND [ARGS...]"
	cmd.Args = cobra.MinimumNArgs(2)
	cmd.Long = `Runs a command in the container (its first ready copy, or --copy) and
prints what it writes; capibox ends with the command's exit code. What is piped in
goes to the command as it comes, and both ways byte by byte, whatever the size:
a database's dump goes out with "> file" and back in with "< file". With -it the
command gets a terminal joined to this one (the same as
capibox ` + k.Name + ` shell NAME -- COMMAND).`
	cmd.Example = fmt.Sprintf("  %s exec api -- ls -la /app\n  echo 'select 1' | %s exec db -- psql -U postgres\n  %s exec db -- pg_dump -U postgres -Fc shop > shop.dump\n  %s exec -it api -- sh", resource.Command(k.Name), resource.Command(k.Name), resource.Command(k.Name), resource.Command(k.Name))
	cmd.Flags().StringVar(&which, "copy", "", "in this copy")
	cmd.Flags().StringVarP(&user, "user", "u", "", "user to run as")
	cmd.Flags().StringVarP(&workDir, "workdir", "w", "", "folder to run in")
	cmd.Flags().StringArrayVarP(&env, "env", "e", nil, "variable, `KEY=value` (repeat)")
	cmd.Flags().BoolVarP(&tty, "tty", "t", false, "give the command a terminal")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "send what is typed here to the command too (piped input always goes; implied by -t)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := connect()
		if err != nil {
			return err
		}
		q := ""
		if which != "" {
			q = "?copy=" + url.QueryEscape(which)
		}
		if tty {
			return exitWith(c.terminal(cmd.Context(), strings.TrimPrefix(c.resourcePath(k.Name, args[0], "shell"), c.ws(""))+q, args[1:], user))
		}
		body := map[string]any{"cmd": args[1:], "workDir": workDir, "user": user}
		if len(env) > 0 {
			body["env"] = keyValues(env)
		}
		return exitWith(c.command(cmd.Context(), strings.TrimPrefix(c.resourcePath(k.Name, args[0], "exec"), c.ws(""))+q, body, pipedInput(interactive), os.Stdout, stderr))
	}
	return cmd
}

// exitWith ends the command as the program it ran ended.
func exitWith(code int, err error) error {
	if err != nil {
		return err
	}
	if code != 0 {
		exit(code)
	}
	return nil
}

// exit ends capibox with the exit code of the program it ran. Tests replace it.
var exit = os.Exit

func shellCmd(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var which, user string
	cmd.Use = "shell NAME [flags] [-- COMMAND [ARGS...]]"
	cmd.Args = cobra.MinimumNArgs(1)
	cmd.Long = `Opens a terminal in the container: bash where the image has it, else sh, or the
command after "--". It needs a role that may change the workspace, is
recorded in the activity log, and closes after 30 minutes with nothing typed.`
	cmd.Example = fmt.Sprintf("  %s shell api\n  %s shell db -u postgres -- psql", resource.Command(k.Name), resource.Command(k.Name))
	cmd.Flags().StringVar(&which, "copy", "", "in this copy (default: the first ready one)")
	cmd.Flags().StringVarP(&user, "user", "u", "", "user to run as")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := connect()
		if err != nil {
			return err
		}
		q := ""
		if which != "" {
			q = "?copy=" + url.QueryEscape(which)
		}
		return exitWith(c.terminal(cmd.Context(), strings.TrimPrefix(c.resourcePath(k.Name, args[0], "shell"), c.ws(""))+q, args[1:], user))
	}
	return cmd
}

// portForwardCmd listens on this machine and carries each connection to a
// port of the container or service, through the server.
func portForwardCmd(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var address string
	cmd.Use = "port-forward NAME [LOCAL:]PORT"
	cmd.Args = cobra.ExactArgs(2)
	cmd.Long = `Opens a port on this machine that reaches a port of the ` + k.Name + ` on the server,
through an authenticated tunnel (the same rights as editing it). Each
connection goes to a ready copy; if copies are replaced, new connections reach
the new ones. Stop it with Ctrl+C.`
	cmd.Example = fmt.Sprintf("  %s port-forward api 8080          # localhost:8080 -> api:8080\n  %s port-forward api 9000:8080     # localhost:9000 -> api:8080", resource.Command(k.Name), resource.Command(k.Name))
	cmd.Flags().StringVar(&address, "address", "127.0.0.1", "the local address to listen on")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		local, remote, ok := strings.Cut(args[1], ":")
		if !ok {
			remote = local
		}
		port, err := strconv.Atoi(remote)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("%q: write PORT or LOCAL:PORT", args[1])
		}
		c, err := connect()
		if err != nil {
			return err
		}
		// A name that is not there is said now, not at the first connection.
		if err := c.Do(cmd.Context(), "GET", c.resourcePath(k.Name, args[0]), nil, nil); err != nil {
			return err
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(address, local))
		if err != nil {
			return err
		}
		defer ln.Close()
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		go func() { <-ctx.Done(); ln.Close() }()
		fmt.Fprintf(stderr, "Forwarding %s -> %s/%s:%d (Ctrl+C to stop)\n", ln.Addr(), k.Name, args[0], port)
		path := c.resourcePath(k.Name, args[0], "port-forward") + "?port=" + strconv.Itoa(port)
		var wg sync.WaitGroup
		for {
			conn, err := ln.Accept()
			if err != nil {
				wg.Wait()
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				if err := c.tunnel(ctx, path, conn); err != nil {
					fmt.Fprintf(stderr, "connection from %s: %v\n", conn.RemoteAddr(), err)
				}
			}()
		}
	}
	return cmd
}

// tunnel carries one local connection over a WebSocket to path.
func (c *Client) tunnel(ctx context.Context, path string, conn net.Conn) error {
	ws, err := c.dial(ctx, path)
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer cancel()
		buf := make([]byte, 32<<10)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if werr := ws.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return nil
		}
		if _, err := conn.Write(data); err != nil {
			return nil
		}
	}
}

// containerCpCmd copies files between this machine and a container (with the
// tar of its image, as most have).
func containerCpCmd(k resource.Kind) *cobra.Command {
	var which string
	cmd := &cobra.Command{
		Use:   "cp SRC DST",
		Short: "Copy files between this machine and a container (NAME:PATH on its side)",
		Long: `Copies a file or folder into a container or out of it. Its side is
NAME:PATH. When DST is a folder that is there, or ends with /, SRC goes inside
it under its own name; otherwise DST is the new name of SRC.

It uses sh and tar inside the container (most images have them). Files outside
its volumes are lost when it is replaced: keep data in a volume (capibox volume cp).`,
		Example: fmt.Sprintf("  %[1]s cp api:/app/config.json .\n  %[1]s cp ./config.json api:/app/config.json\n  %[1]s cp ./fixtures api:/tmp/", resource.Command(k.Name)),
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			q := ""
			if which != "" {
				q = "?copy=" + url.QueryEscape(which)
			}
			src, dst := args[0], args[1]
			sName, sPath, sRemote := remoteRef(src)
			dName, dPath, dRemote := remoteRef(dst)
			switch {
			case sRemote && !dRemote:
				execPath := strings.TrimPrefix(c.resourcePath(k.Name, sName, "exec"), c.ws("")) + q
				dir, base := path.Split(path.Clean(sPath))
				if dir == "" {
					dir = "."
				}
				pr, pw := io.Pipe()
				unpacked := make(chan error, 1)
				go func() {
					err := untar(pr, dst)
					if err == nil {
						_, err = io.Copy(io.Discard, pr) // what pads an archive
					}
					pr.CloseWithError(err)
					unpacked <- err
				}()
				var errOut bytes.Buffer
				code, err := c.command(cmd.Context(), execPath, map[string]any{"cmd": []string{"tar", "cf", "-", "-C", dir, base}}, nil, pw, &errOut)
				pw.Close()
				uerr := <-unpacked
				if err == nil && code != 0 {
					err = copyFailed(errOut.String())
				}
				return cmp.Or(err, uerr)
			case dRemote && !sRemote:
				if _, err := os.Lstat(src); err != nil {
					return err
				}
				execPath := strings.TrimPrefix(c.resourcePath(k.Name, dName, "exec"), c.ws("")) + q
				var errOut bytes.Buffer
				sh := func(line, on string, in io.Reader) (int, error) {
					return c.command(cmd.Context(), execPath, map[string]any{"cmd": []string{"sh", "-c", line, "sh", on}}, in, io.Discard, &errOut)
				}
				dir, name := path.Clean(dPath), filepath.Base(filepath.Clean(src))
				if !strings.HasSuffix(dPath, "/") {
					code, err := sh(`[ -d "$1" ]`, dir, nil)
					switch {
					case err != nil:
						return err
					case code > 1:
						return copyFailed(errOut.String())
					case code == 1: // no folder: it is the name to give
						dir, name = path.Split(dir)
						dir = cmp.Or(dir, ".")
					}
				}
				pr, pw := io.Pipe()
				go func() { pw.CloseWithError(tarPath(src, name, pw)) }()
				defer pr.Close()
				if code, err := sh(`mkdir -p "$1" && tar xf - -C "$1"`, dir, pr); err != nil {
					return err
				} else if code != 0 {
					return copyFailed(errOut.String())
				}
				return nil
			}
			return errors.New("one side is NAME:PATH in the container, the other a path here")
		},
	}
	cmd.Flags().StringVar(&which, "copy", "", "this copy (default: the first ready one)")
	return cmd
}

// copyFailed is why files did not go through a container, from what was said
// there.
func copyFailed(said string) error {
	if strings.Contains(said, "executable file not found") || strings.Contains(said, "tar: not found") {
		return errors.New("copy failed: the container has no tar, which copying uses; files kept in a volume need nothing inside it (capibox volume cp)")
	}
	return fmt.Errorf("copy failed: %s", strings.TrimSpace(said))
}

// remoteRef splits NAME:PATH (a local path has no colon before a slash).
func remoteRef(s string) (name, p string, ok bool) {
	name, p, ok = strings.Cut(s, ":")
	if !ok || name == "" || strings.ContainsAny(name, `/\`) || p == "" {
		return "", "", false
	}
	return name, p, true
}

// tarPath writes a file or a folder as a tar archive, under this name.
func tarPath(src, name string, w io.Writer) error {
	if _, err := os.Lstat(src); err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if fi.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		hdr.Name = path.Join(name, filepath.ToSlash(rel))
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if fi.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			if _, err := io.Copy(tw, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// untar writes an archive from a copy into dst: a folder that exists gets
// the entries inside it; otherwise a single file is written as dst.
func untar(r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	into := false
	if fi, err := os.Stat(dst); err == nil && fi.IsDir() {
		into = true
	}
	first := true
	root := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		if name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) {
			return fmt.Errorf("the archive has an unsafe path %q", hdr.Name)
		}
		if first {
			root = strings.SplitN(name, "/", 2)[0]
			first = false
		}
		target := filepath.Join(dst, filepath.FromSlash(name))
		if !into {
			// dst is the new name of the copied file or folder.
			rest := strings.TrimPrefix(strings.TrimPrefix(name, root), "/")
			target = filepath.Join(dst, filepath.FromSlash(rest))
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode).Perm())
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		}
	}
}
