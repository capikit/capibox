// Command release makes the key of the releases and signs what servers take
// from GitHub: a release, and the list of templates. People call it by the
// Makefile: make new-key, make sign-release VERSION=v1.2.3 and make
// sign-templates. How it works is in github.com/capikit/release/signing.
//
// The private key never goes to GitHub. It is the one of the whole family:
// ~/.config/capikit/release.key, or the file that CAPIKIT_RELEASE_KEY names. The
// password is asked for, or comes from CAPIKIT_RELEASE_PASSWORD.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"aead.dev/minisign"

	"github.com/capikit/release"
	"github.com/capikit/release/signing"

	"github.com/capikit/capibox/internal/templates"
	"github.com/capikit/capibox/internal/update"
)

func main() { tool().Main() }

func tool() signing.Tool {
	return signing.Tool{
		Program:   update.Program,
		PublicKey: "internal/update/release.pub",
		AlsoIn: []signing.Place{
			{File: "deploy/install.sh", Pattern: `CAPIBOX_PUBLIC_KEY:-([^}]+)}`},
			{File: "SECURITY.md", Pattern: `minisign -Vm SHA256SUMS -P (\S+)`},
		},
		KeyFile:  "capikit/release.key",
		Variable: "CAPIKIT_RELEASE_KEY",
		Password: "CAPIKIT_RELEASE_PASSWORD",
		Prepare:  [][]string{{"make", "runc"}, {"make", "web"}},
		Build:    []string{"make", "release", "VERSION=$VERSION"},
		Before: func(ctx context.Context, w *signing.Work) error {
			return templatesFirst(ctx, w.Dir, w.Published)
		},
		Lists: []signing.List{{
			Name:  tag,
			File:  templates.ListFile,
			Title: "Templates",
			Notes: "The signed list of templates. Servers download it from here; this is not a version of capibox.",
			Done:  "Servers take it within 12 hours.",
			Build: func(ctx context.Context, w *signing.Work) ([]byte, string, error) {
				return listTemplates(ctx, filepath.Join(w.Dir, "dist", "templates"), w.Run, w.Published)
			},
			Sign: func(_ context.Context, _ *signing.Work, list []byte, key minisign.PrivateKey) ([]byte, error) {
				return signTemplates(list, key)
			},
		}},
	}
}

// tag is the release where servers find the list.
const tag = "templates"

type (
	// runner runs a command in the clean copy, as signing.Work does.
	runner func(ctx context.Context, args ...string) (string, error)
	// getter brings a file of a release, as signing.Work does.
	getter func(ctx context.Context, tag, name string) ([]byte, error)
)

// errOther is a list that is there and that no server takes, because the key of
// the program did not sign it.
var errOther = errors.New("the published list is not signed with the key of this source")

// published is the list that servers find now, empty when there is none yet.
func published(ctx context.Context, get getter) (templates.List, error) {
	b, err := get(ctx, tag, templates.ListFile)
	if errors.Is(err, release.ErrMissing) {
		return templates.List{}, nil
	}
	if err != nil {
		return templates.List{}, err
	}
	key, err := update.Program.PublicKey("")
	if err != nil {
		return templates.List{}, err
	}
	l, err := templates.Open(key, b)
	if err != nil {
		return templates.List{}, fmt.Errorf("%w: %w", errOther, err)
	}
	return l, nil
}

// templatesFirst refuses a version whose templates are not published: a new
// server has none until their list is out.
func templatesFirst(ctx context.Context, dir string, get getter) error {
	b, err := os.ReadFile(filepath.Join(dir, "templates", "published.json"))
	if err != nil {
		return err
	}
	var need struct{ Serial int }
	if err := json.Unmarshal(b, &need); err != nil {
		return err
	}
	if need.Serial < 1 {
		return errors.New("its list of templates has no number")
	}
	have, err := published(ctx, get)
	if errors.Is(err, errOther) {
		return fmt.Errorf("%w: run make sign-templates first", err)
	}
	if err != nil {
		return err
	}
	if have.Serial < need.Serial {
		return fmt.Errorf("its templates are list %d, which is not published yet: run make sign-templates first", need.Serial)
	}
	return nil
}

// listTemplates has tools/templates pack the list in out, which also sees
// that it was noted and that a server takes it. There is none when it is
// published already.
func listTemplates(ctx context.Context, out string, run runner, get getter) ([]byte, string, error) {
	if _, err := run(ctx, "go", "run", "./tools/templates", "pack", out); err != nil {
		return nil, "", err
	}
	list, err := os.ReadFile(filepath.Join(out, "templates.json"))
	if err != nil {
		return nil, "", err
	}
	var l templates.List
	if err := json.Unmarshal(list, &l); err != nil {
		return nil, "", err
	}
	have, err := published(ctx, get)
	if errors.Is(err, errOther) { // the key is another since then
		return list, fmt.Sprintf("The published list is not signed with the key of this source: list %d takes its place.\n", l.Serial) + changes(have, l), nil
	}
	if err != nil {
		return nil, "", err
	}
	if l.Serial <= have.Serial {
		return nil, fmt.Sprintf("List %d is published already.", have.Serial), nil
	}
	return list, changes(have, l), nil
}

// changes says what who signs is about to publish.
func changes(old, l templates.List) string {
	var added, changed, gone []string
	for name, text := range l.Templates {
		switch before, ok := old.Templates[name]; {
		case !ok:
			added = append(added, name)
		case before != text:
			changed = append(changed, name)
		}
	}
	for name := range old.Templates {
		if _, ok := l.Templates[name]; !ok {
			gone = append(gone, name)
		}
	}
	said := fmt.Sprintf("List %d, with %d templates.", l.Serial, len(l.Templates))
	for _, part := range []struct {
		what  string
		names []string
	}{{"New", added}, {"Changed", changed}, {"Not in it any more", gone}} {
		if len(part.names) > 0 {
			slices.Sort(part.names)
			said += "\n" + part.what + ": " + strings.Join(part.names, ", ")
		}
	}
	return said
}

// signTemplates signs a list that tools/templates packed.
func signTemplates(list []byte, key minisign.PrivateKey) ([]byte, error) {
	var l templates.List
	if err := json.Unmarshal(list, &l); err != nil {
		return nil, err
	}
	if l.Serial < 1 || len(l.Templates) == 0 {
		return nil, errors.New("it holds no templates")
	}
	signed, err := l.Sign(key)
	if err != nil {
		return nil, err
	}
	public, _ := key.Public().(minisign.PublicKey)
	if _, err := templates.Open(public, signed); err != nil {
		return nil, err
	}
	return signed, nil
}
