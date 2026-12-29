package ctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/resource"
)

// What works on files of any kind: apply, diff, export and explain.

func applyCmd() *cobra.Command {
	var files []string
	var output string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "apply -f FILE|FOLDER|-",
		Short: "Create or change what YAML files describe",
		Long: `Creates what the files describe, or changes it when it exists: containers,
domains, secrets and every other kind, several in a file separated by ---. A
field a file leaves out keeps its value, and applying the same file again
changes nothing.

A FOLDER is its files that end in .yaml or .yml; "-" is standard input. All the
files are read and checked together before anything changes, and applied in one
go in the order that lets each find what it uses, so a container and its secret
may be in different files, in any order.

capibox diff -f shows first what would change, capibox explain how a file is
written, and capibox export writes one from what the workspace has.`,
		Example: `  capibox apply -f shop.yaml
  capibox apply -f shop.yaml -f shop-domain.yaml
  capibox apply -f shop/                 # every file of the folder
  capibox apply -f shop*.yaml            # all those the shell finds
  capibox apply -f shop.yaml --dry-run   # the same as capibox diff -f shop.yaml
  capibox export container --context staging | capibox apply --context prod -f -`,
		Args: cobra.ArbitraryArgs, // files too: what the shell makes of shop*.yaml
		RunE: func(cmd *cobra.Command, args []string) error {
			set, err := readFiles(append(files, args...))
			if err != nil {
				return err
			}
			c, err := connect()
			if err != nil {
				return err
			}
			results, err := set.check(cmd.Context(), c)
			if err != nil {
				return err
			}
			if !dryRun {
				if results, err = set.send(cmd.Context(), c, false); err != nil && len(results) > 0 {
					err = fmt.Errorf("%w\nwhat is listed above was done before it", err)
				}
			}
			return errors.Join(printOutcomes(results, output), err)
		},
	}
	filesFlag(cmd, &files)
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only show what would change (the same as capibox diff)")
	cmd.Flags().StringVarP(&output, "output", "o", "", "what changed as yaml or json")
	return cmd
}

func diffCmd() *cobra.Command {
	var files []string
	var output string
	cmd := &cobra.Command{
		Use:   "diff -f FILE|FOLDER|-",
		Short: "Show what capibox apply would change, without changing it",
		Long: `Compares files with what the workspace has: what would be created or updated
and, for what exists, each field that differs: + added, - removed, ~ changed.
Secrets are never shown.

It also checks the files: one that capibox apply would refuse is an error here.`,
		Example: `  capibox diff -f shop.yaml
  capibox diff -f shop/
  capibox diff -f shop.yaml -o json`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			set, err := readFiles(append(files, args...))
			if err != nil {
				return err
			}
			c, err := connect()
			if err != nil {
				return err
			}
			results, err := set.check(cmd.Context(), c)
			if err != nil {
				return err
			}
			return printOutcomes(results, output)
		},
	}
	filesFlag(cmd, &files)
	cmd.Flags().StringVarP(&output, "output", "o", "", "yaml or json")
	return cmd
}

func filesFlag(cmd *cobra.Command, files *[]string) {
	cmd.Flags().StringArrayVarP(files, "file", "f", nil, "a `FILE`, a folder of .yaml and .yml files, or - for standard input (repeat for several)")
	_ = cmd.MarkFlagFilename("file", "yaml", "yml")
}

// fileObject is a resource as a file describes it.
type fileObject struct {
	resource.Object
	file string
	n    int // which one of the file; 0 when it is the only one
}

// ref is what the object is called in messages and in the server's answers.
func (o fileObject) ref() string {
	kind, name := strings.ToLower(o.Kind), o.Name
	if k := resource.KindOf(o.Kind); k != nil {
		kind, name = k.Name, k.CleanName(o.Name)
	}
	return kind + "/" + name
}

// refused says what is wrong with the object, and where to find it.
func (o fileObject) refused(why string) error {
	at := o.file
	if o.n > 0 {
		at += fmt.Sprintf(", document %d", o.n)
	}
	if o.Name != "" {
		at += " (" + o.ref() + ")"
	}
	return fmt.Errorf("%s: %s", at, why)
}

// mistake is what can be seen to be wrong with the object without asking the
// server; "" when nothing is.
func (o fileObject) mistake() string {
	k := resource.KindOf(o.Kind)
	if k == nil {
		return noKind(o.Kind).Error()
	}
	valid := resource.ValidName
	switch {
	case k.ImageNames:
		valid = resource.ValidImageName
	case k.DomainNames:
		valid = resource.ValidDomainName
	}
	for _, err := range []error{valid(k.CleanName(o.Name)), resource.ValidLabels(o.Labels), resource.DecodeSpec(o.Object, k.NewSpec())} {
		if err != nil {
			return err.Error()
		}
	}
	return ""
}

// noKind says that there is no such kind, and what to write instead.
func noKind(name string) error {
	if hint := resource.Elsewhere(name); hint != "" {
		return errors.New(hint)
	}
	return fmt.Errorf("there is no kind %q (there are: %s)", name, strings.Join(resource.KindNames(), ", "))
}

// fileSet is everything the files given to a command describe.
type fileSet []fileObject

// readFiles reads the files, and says at once everything that keeps them from
// being understood. A thing described twice is refused: which one counts
// would be left to chance.
func readFiles(names []string) (fileSet, error) {
	if len(names) == 0 {
		return nil, errors.New("name a file or a folder with -f (-f - for standard input)")
	}
	names, err := openFolders(names)
	if err != nil {
		return nil, err
	}
	var set fileSet
	var bad []error
	seen := map[string]fileObject{}
	for _, name := range names {
		data, err := readInput(name)
		if err != nil {
			bad = append(bad, err)
			continue
		}
		if name == "-" {
			name = "standard input"
		}
		objs, err := resource.Decode(data)
		if err != nil {
			why := err.Error()
			if !bytes.Contains(data, []byte("\n---")) {
				why = strings.TrimPrefix(why, "document 1: ") // it is the only one
			}
			bad = append(bad, fmt.Errorf("%s: %s", name, why))
			continue
		}
		for i, o := range objs {
			d := fileObject{Object: o, file: name}
			if len(objs) > 1 {
				d.n = i + 1
			}
			if first, twice := seen[d.ref()]; twice && d.Name != "" {
				bad = append(bad, d.refused("it is described twice, here and in "+first.file+": keep one of them"))
				continue
			}
			seen[d.ref()] = d
			set = append(set, d)
		}
	}
	return set, errors.Join(bad...)
}

// openFolders puts in the place of each folder its YAML files, by name. As in
// the server's manifests folder, hidden files are left out, and so is what is
// in folders inside it.
func openFolders(names []string) ([]string, error) {
	var out []string
	for _, name := range names {
		info, err := os.Stat(name)
		if name == "-" || err != nil || !info.IsDir() {
			out = append(out, name) // reading it says what is wrong with it
			continue
		}
		entries, err := os.ReadDir(name)
		if err != nil {
			return nil, err
		}
		var found, inside []string
		for _, e := range entries {
			path := filepath.Join(name, e.Name())
			ext := strings.ToLower(filepath.Ext(path))
			info, err := os.Stat(path) // a link counts as what it leads to
			switch {
			case strings.HasPrefix(e.Name(), ".") || err != nil:
			case info.IsDir():
				inside = append(inside, path)
			case info.Mode().IsRegular() && (ext == ".yaml" || ext == ".yml"):
				found = append(found, path)
			}
		}
		more := ""
		if len(inside) > 0 {
			more = "folders inside it are not read, name them too: -f " + strings.Join(inside, " -f ")
		}
		if len(found) == 0 {
			return nil, errors.New(strings.TrimSuffix("no .yaml or .yml file in "+name+"; "+more, "; "))
		}
		if more != "" {
			fmt.Fprintf(stderr, "Note: %s: %s\n", name, more)
		}
		out = append(out, found...)
	}
	// The same file may be named twice: by itself and by its folder.
	seen := map[string]bool{}
	return slices.DeleteFunc(out, func(name string) bool {
		name = filepath.Clean(name)
		again := seen[name]
		seen[name] = true
		return again
	}), nil
}

// check asks the server what applying the files would change. The server
// stops at the first it refuses; what can be seen from here to be wrong with
// the others is told with it. (Not before it: a server newer than this
// command may know a field that this command does not.)
func (s fileSet) check(ctx context.Context, c *Client) ([]outcome, error) {
	results, err := s.send(ctx, c, true)
	var ae *APIError
	if err == nil || !errors.As(err, &ae) || ae.Status != http.StatusBadRequest {
		return results, err
	}
	bad := []error{err}
	for _, o := range s {
		if why := o.mistake(); why != "" && o.ref() != ae.Resource {
			bad = append(bad, o.refused(why))
		}
	}
	return nil, errors.Join(bad...)
}

// send applies the files in one request, or only asks what that would change.
// The error of one that is refused says where to find it.
func (s fileSet) send(ctx context.Context, c *Client, dryRun bool) ([]outcome, error) {
	objs := make([]resource.Object, 0, len(s))
	for _, o := range s {
		objs = append(objs, o.Object)
	}
	path := "/infra/apply"
	if dryRun {
		path = "/infra/diff"
	}
	var res struct {
		Results []outcome `json:"results"`
	}
	err := c.Do(ctx, "POST", c.ws(path), map[string]any{"objects": objs, "dryRun": dryRun}, &res)
	var ae *APIError
	if !errors.As(err, &ae) {
		return res.Results, err
	}
	_ = json.Unmarshal(ae.Body, &res) // what was done before the one refused
	for _, o := range s {
		if o.ref() == ae.Resource {
			why := strings.TrimPrefix(ae.Error(), ae.Resource+": ")
			return res.Results, &refusal{o.refused(why), ae}
		}
	}
	return res.Results, err
}

// refusal is the server's error about one of several resources, told with the
// file it is in.
type refusal struct {
	error
	from *APIError
}

func (r *refusal) Unwrap() error { return r.from }

func exportCmd() *cobra.Command {
	var out, kind string
	cmd := &cobra.Command{
		Use:   "export [KIND [NAME]]",
		Short: "Print what the workspace has as a YAML file: all of it, a kind or one resource",
		Long: `Prints resources as the file that capibox apply takes back: to keep in git, to
review, or to make the same in another workspace or server. Alone, it prints
everything the workspace has. The values of secrets and the passwords of
registries stay on the server: the file has only their names.`,
		Example: `  capibox export -o shop.yaml                  # everything
  capibox export container                     # every container
  capibox export container api -o api.yaml     # one of them`,
		Args: cobra.MaximumNArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return resource.KindNames(), cobra.ShellCompDirectiveNoFileComp
			}
			if of := kindNames(args[0]); of != nil {
				return offer(of, false)(cmd, args[1:], typed)
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if kind != "" { // --kind KIND [NAME]
				if len(args) > 1 {
					return errors.New("name one resource, or none for every one of the kind")
				}
				args = append([]string{kind}, args...)
			}
			q := url.Values{}
			if len(args) > 0 {
				k := resource.KindOf(args[0])
				if k == nil {
					return noKind(args[0])
				}
				q.Set("kind", k.Name)
			}
			if len(args) > 1 {
				q.Set("name", args[1])
			}
			c, err := connect()
			if err != nil {
				return err
			}
			var data []byte
			if err := c.Do(cmd.Context(), "GET", c.ws("/infra/export?"+q.Encode()), nil, &data); err != nil {
				return err
			}
			if out == "" || out == "-" {
				_, err = os.Stdout.Write(data)
				return err
			}
			if err := os.WriteFile(out, data, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "Wrote %s\n", out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "output", "o", "", "file to write (default: standard output)")
	cmd.Flags().StringVar(&kind, "kind", "", "the kind to export")
	_ = cmd.Flags().MarkHidden("kind") // the first word
	return cmd
}

func explainCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "explain [KIND]",
		Short: "How the files are written: every kind with its fields and actions, or one of them",
		Long: `Prints the reference of the files capibox apply takes, without asking a server:
how one is written, then every kind with its fields and actions. With a KIND,
only that one.`,
		Example: `  capibox explain
  capibox explain container
  capibox explain domain`,
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: resource.KindNames(),
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				fmt.Print(resource.Reference())
				return nil
			}
			k := resource.KindOf(args[0])
			if k == nil {
				return noKind(args[0])
			}
			fmt.Print(resource.KindReference(*k))
			return nil
		},
	}
}
