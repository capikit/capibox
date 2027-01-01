package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"aead.dev/minisign"

	"github.com/capikit/release"

	"github.com/capikit/capibox/internal/templates"
	"github.com/capikit/capibox/internal/update"
)

const repository = "../.."

// The program, the installer and the page that tells how to check a download
// have the same key, where the tool looks for it.
func TestOneKeyEverywhere(t *testing.T) {
	tool := tool()
	public, err := tool.Program.PublicKey("")
	if err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(filepath.Join(repository, tool.PublicKey)); err != nil || string(text) != tool.Program.Key {
		t.Errorf("%s is not the key of the program: %v", tool.PublicKey, err)
	}
	for _, p := range tool.AlsoIn {
		text, err := os.ReadFile(filepath.Join(repository, p.File))
		if err != nil {
			t.Fatal(err)
		}
		all := regexp.MustCompile(p.Pattern).FindAllStringSubmatch(string(text), -1)
		if len(all) != 1 || all[0][1] != public.String() {
			t.Errorf("%s has %q, and the program %s", p.File, all, public)
		}
	}
}

// madeKey is a key for the test, which the program trusts until the test ends.
func madeKey(t *testing.T) minisign.PrivateKey {
	t.Helper()
	public, private, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	before := update.Program.Key
	update.Program.Key = public.String()
	t.Cleanup(func() { update.Program.Key = before })
	return private
}

// gives is a GitHub that has only this file; with nil it has none.
func gives(b []byte) getter {
	return func(_ context.Context, tag, name string) ([]byte, error) {
		if b == nil || tag != "templates" || name != "templates.signed" {
			return nil, release.ErrMissing
		}
		return b, nil
	}
}

func signed(t *testing.T, key minisign.PrivateKey, l templates.List) []byte {
	t.Helper()
	b, err := l.Sign(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Servers read these bytes: what is signed and its comment do not change.
func TestSignTemplates(t *testing.T) {
	key := madeKey(t)
	const list = `{"serial":4,"templates":{"cache":"template: cache\n"}}`
	got, err := signTemplates([]byte(list), key)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(got), "\n", 5)
	if len(lines) != 5 || lines[0] != "untrusted comment: signature of capibox's templates" ||
		lines[2] != "trusted comment: capibox templates 4" || lines[4] != list {
		t.Errorf("signed as\n%s", got)
	}
	public, _ := key.Public().(minisign.PublicKey)
	if l, err := templates.Open(public, got); err != nil || l.Serial != 4 || l.Templates["cache"] != "template: cache\n" {
		t.Errorf("a server reads %+v %v", l, err)
	}
	for _, bad := range []string{"{", "{}", `{"serial":4}`, `{"serial":0,"templates":{"cache":"template: cache"}}`} {
		if got, err := signTemplates([]byte(bad), key); err == nil || got != nil {
			t.Errorf("signed %s", bad)
		}
	}
}

// A version waits for its templates, and only a list that servers take counts.
func TestTemplatesFirst(t *testing.T) {
	key := madeKey(t)
	_, other, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	note := func(text string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, "templates"), 0o755),
			os.WriteFile(filepath.Join(dir, "templates", "published.json"), []byte(text), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	list := func(serial int) templates.List {
		return templates.List{Serial: serial, Templates: map[string]string{"cache": "template: cache"}}
	}
	offline := func(context.Context, string, string) ([]byte, error) { return nil, errors.New("no network") }
	if err := templatesFirst(t.Context(), dir, gives(nil)); err == nil {
		t.Error("a version without the number of its list was let through")
	}
	const first = "run make sign-templates first"
	for _, c := range []struct {
		note, want string
		get        getter
	}{
		{`{"serial": 2}`, "", gives(signed(t, key, list(2)))},
		{`{"serial": 2}`, "", gives(signed(t, key, list(3)))},
		{`{"serial": 2}`, first, gives(signed(t, key, list(1)))},
		{`{"serial": 2}`, "key of this source", gives(signed(t, other, list(3)))},
		{`{"serial": 2}`, first, gives(signed(t, other, list(3)))},
		{`{"serial": 2}`, first, gives([]byte("nonsense"))},
		{`{"serial": 2}`, first, gives(nil)},
		{`{"serial": 2}`, "no network", offline},
		{`{"serial": 0}`, "no number", gives(signed(t, key, list(2)))},
		{`{`, "JSON", gives(signed(t, key, list(2)))},
	} {
		note(c.note)
		err := templatesFirst(t.Context(), dir, c.get)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.note, err, c.want)
		}
	}
}

// The templates of this project are packed by their own command, and are a list
// to sign until servers have it.
func TestListTemplates(t *testing.T) {
	key := madeKey(t)
	run := func(ctx context.Context, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Dir = repository
		b, err := cmd.CombinedOutput()
		if err != nil {
			err = fmt.Errorf("%w: %s", err, b)
		}
		return string(b), err
	}
	list, said, err := listTemplates(t.Context(), t.TempDir(), run, gives(nil))
	if err != nil || !strings.HasPrefix(said, "List ") || !strings.Contains(said, "\nNew: mariadb, mysql, postgres") {
		t.Fatalf("%q %v", said, err)
	}
	now, err := signTemplates(list, key)
	if err != nil {
		t.Fatal(err)
	}
	if list, said, err := listTemplates(t.Context(), t.TempDir(), run, gives(now)); list != nil || err != nil || !strings.Contains(said, "published already") {
		t.Errorf("again: %d bytes, %q %v", len(list), said, err)
	}
	_, other, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := signTemplates(list, other)
	if err != nil {
		t.Fatal(err)
	}
	if list, said, err := listTemplates(t.Context(), t.TempDir(), run, gives(theirs)); list == nil || err != nil ||
		!strings.Contains(said, "takes its place.\nList ") || !strings.Contains(said, "\nNew: mariadb, mysql, postgres") {
		t.Errorf("signed with another key: %d bytes, %q %v", len(list), said, err)
	}
	broken := func(context.Context, ...string) (string, error) { return "", errors.New("run make templates") }
	if _, _, err := listTemplates(t.Context(), t.TempDir(), broken, gives(nil)); err == nil {
		t.Error("a list that was not noted was packed")
	}
	silent := func(context.Context, ...string) (string, error) { return "", nil }
	if _, _, err := listTemplates(t.Context(), t.TempDir(), silent, gives(nil)); err == nil {
		t.Error("there is no list, and no error")
	}
	offline := func(context.Context, string, string) ([]byte, error) { return nil, errors.New("no network") }
	if _, _, err := listTemplates(t.Context(), t.TempDir(), run, offline); err == nil {
		t.Error("nobody knows what is published, and no error")
	}
}

func TestChanges(t *testing.T) {
	old := templates.List{Serial: 1, Templates: map[string]string{"a": "1", "b": "1", "c": "1"}}
	now := templates.List{Serial: 2, Templates: map[string]string{"a": "1", "b": "2", "e": "1", "d": "1"}}
	if got, want := changes(old, now), "List 2, with 4 templates.\nNew: d, e\nChanged: b\nNot in it any more: c"; got != want {
		t.Errorf("%q", got)
	}
}
