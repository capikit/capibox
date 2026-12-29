package main

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"

	"github.com/capikit/capibox/internal/templates"
)

// A template that changed in a list with the same number would reach no server.
func TestTheListOfThisProjectIsNoted(t *testing.T) {
	if err := run("../../templates", []string{"check"}, io.Discard); err != nil {
		t.Fatal(err)
	}
}

const cache = "template: cache\ntitle: Cache\nhelp: keeps things at hand\ncontainer: {image: \"cache:1\"}\n"

// folder is a folder of templates to work on.
type folder struct {
	t   *testing.T
	dir string
}

func (f folder) put(name, text string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// run runs the command; want is part of the error it has to end with, or ""
// when it has to work. It answers what was printed.
func (f folder) run(want string, args ...string) string {
	f.t.Helper()
	var out strings.Builder
	err := run(f.dir, args, &out)
	if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		f.t.Errorf("templates %v: %v, want %q", args, err, want)
	}
	return out.String()
}

// The number goes up when a template changes, and only then; a list is packed
// only with the number of what it holds.
func TestNoteCheckAndPack(t *testing.T) {
	f, out := folder{t, t.TempDir()}, filepath.Join(t.TempDir(), "out")
	list := filepath.Join(out, listFile)
	f.put("cache.yaml", cache)
	const old = "run make templates"
	f.run(old, "check")
	f.run(old, "pack", out)
	if _, err := os.Stat(list); err == nil {
		t.Error("a list without a number was packed")
	}
	if said := f.run("", "note"); said != "This is list 1 now: cache.\n" {
		t.Errorf("note: %q", said)
	}
	if said := f.run("", "note"); said != "Nothing changed: this is list 1.\n" {
		t.Errorf("note again: %q", said)
	}
	f.run("", "check")

	changed := strings.Replace(cache, "cache:1", "cache:2", 1)
	f.put("cache.yaml", changed)
	f.put("site.yaml", strings.Replace(cache, "template: cache", "template: site", 1))
	f.run(old, "check")
	f.run(old, "pack", out)
	if said := f.run("", "note"); said != "This is list 2 now: cache, site.\n" {
		t.Errorf("note after a change: %q", said)
	}
	if said := f.run("", "check"); said != "List 2: cache, site.\n" {
		t.Errorf("check: %q", said)
	}
	f.run("", "pack", out)

	// What was packed is, once signed, what a server reads.
	var l templates.List
	b, err := os.ReadFile(list)
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := l.Sign(key)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := templates.Open(pub, signed); err != nil || got.Serial != 2 || len(got.Templates) != 2 || got.Templates["cache"] != changed {
		t.Errorf("%+v %v", got, err)
	}
}

func TestWhatIsRefused(t *testing.T) {
	f, out := folder{t, t.TempDir()}, t.TempDir()
	f.run("there are no templates", "note")
	f.put("cache.yaml", cache)
	f.run("use: ")
	f.run("use: ", "publish")
	f.put("other.yaml", cache)
	f.run("name the file after it", "note")
	f.put("other.yaml", "template: other\nnonsense: 1\n")
	f.run("other.yaml", "note")
	// A server reads lists of up to 4 MB.
	f.put("other.yaml", strings.Replace(cache, "template: cache", "template: other", 1)+"# "+strings.Repeat("x", 5<<20)+"\n")
	f.run("", "note")
	f.run("would not take this list", "pack", out)
	if left, _ := os.ReadDir(out); len(left) > 0 {
		t.Errorf("a list no server takes was packed: %v", left)
	}
	f.put(recordFile, "<<<<<<< HEAD\n")
	f.run(recordFile, "note")
	// A number written by hand is not one.
	f.put(recordFile, `{"serial": 0, "digest": ""}`)
	f.run("run make templates", "check")
}
