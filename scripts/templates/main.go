// Command templates prepares the templates of the folder templates/ to be
// published as one list, which servers download.
//
//	go run ./scripts/templates note       # after changing one: gives the list its next number
//	go run ./scripts/templates check      # fails when one changed and note was not run
//	go run ./scripts/templates pack DIR   # writes DIR/templates.json, the list to be signed
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"aead.dev/minisign"

	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/templates"
)

const (
	// recordFile, beside the templates, says which list they are.
	recordFile = "published.json"
	// listFile is the list before it is signed (scripts/release-sign).
	listFile = "templates.json"
)

// record is the number of a list, which only grows, and what it holds.
type record struct {
	Serial int    `json:"serial"`
	Digest string `json:"digest"`
}

func main() {
	if err := run("templates", os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "templates:", err)
		os.Exit(1)
	}
}

func run(dir string, args []string, out io.Writer) error {
	files, err := read(dir)
	if err != nil {
		return err
	}
	names := strings.Join(slices.Sorted(maps.Keys(files)), ", ")
	path, digest := filepath.Join(dir, recordFile), templates.Digest(files)
	last, err := readRecord(path)
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "note":
		if last.Digest == digest {
			fmt.Fprintf(out, "Nothing changed: this is list %d.\n", last.Serial)
			return nil
		}
		b, err := json.MarshalIndent(record{last.Serial + 1, digest}, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(out, "This is list %d now: %s.\n", last.Serial+1, names)
		return nil
	case len(args) == 1 && args[0] == "check":
		if err := last.holds(digest); err != nil {
			return err
		}
		fmt.Fprintf(out, "List %d: %s.\n", last.Serial, names)
		return nil
	case len(args) == 2 && args[0] == "pack":
		if err := last.holds(digest); err != nil {
			return err
		}
		return pack(args[1], templates.List{Serial: last.Serial, Templates: files})
	}
	return errors.New("use: templates note | templates check | templates pack DIR")
}

// read gives the templates of dir by their names: one in each file, which is
// named after it.
func read(dir string) (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("there are no templates in %s", dir)
	}
	out := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		t, err := resource.ParseTemplate(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if t.Name+".yaml" != filepath.Base(p) {
			return nil, fmt.Errorf("%s holds the template %s: name the file after it", p, t.Name)
		}
		out[t.Name] = string(b)
	}
	return out, nil
}

// readRecord reads the last list; one that was never noted has the number 0.
func readRecord(path string) (r record, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		return r, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

// holds says whether these are the templates of the list.
func (r record) holds(digest string) error {
	if r.Serial < 1 || r.Digest != digest {
		return errors.New("the templates changed and their list still has its last number: run make templates")
	}
	return nil
}

// pack writes the list in dir, once a server's own code has taken it.
func pack(dir string, l templates.List) error {
	if err := taken(l); err != nil {
		return fmt.Errorf("a server would not take this list: %w", err)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, listFile), b, 0o644)
}

// taken gives the list to a server's shelf, signed with a key made for this,
// and looks at what it then offers.
func taken(l templates.List) error {
	key, private, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signed, err := l.Sign(private)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "capibox-templates-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, templates.ListFile), signed, 0o600); err != nil {
		return err
	}
	src, err := templates.NewSource(dir)
	if err != nil {
		return err
	}
	shelf := &templates.Shelf{Dir: filepath.Join(dir, "server"), Source: src, Key: key, Log: slog.New(slog.DiscardHandler)}
	if err := shelf.Sync(context.Background()); err != nil {
		return err
	}
	if !maps.Equal(shelf.Files(), l.Templates) {
		return errors.New("it offers other templates than the ones in the list")
	}
	return nil
}
