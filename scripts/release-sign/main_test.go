package main

import (
	"crypto/rand"
	"testing"

	"aead.dev/minisign"

	"github.com/capikit/capibox/internal/templates"
)

// The key and the releases have their tests in capikit/release: here is only the list.
func TestSign(t *testing.T) {
	public, private, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	name, signed, said, err := sign([]byte(`{"serial":4,"templates":{"cache":"template: cache"}}`), private)
	if err != nil || name != templates.ListFile || said != "list 4, 1 templates" {
		t.Fatalf("%q, %q: %v", name, said, err)
	}
	if l, err := templates.Open(public, signed); err != nil || l.Serial != 4 || l.Templates["cache"] != "template: cache" {
		t.Errorf("%+v %v", l, err)
	}
	for _, bad := range []string{"{", "{}", `{"serial":4}`, `{"serial":0,"templates":{"cache":"template: cache"}}`} {
		if _, signed, _, err := sign([]byte(bad), private); err == nil || signed != nil {
			t.Errorf("signed %s", bad)
		}
	}
}
