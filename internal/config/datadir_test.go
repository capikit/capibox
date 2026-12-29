package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultDataDir(t *testing.T) {
	home := func() (string, error) { return "/home/user", nil }
	if d := defaultDataDir(0, home); d != "/opt/capibox/data" {
		t.Fatalf("root: %s", d)
	}
	if d := defaultDataDir(1000, home); d != filepath.Join("/home/user", ".capibox", "data") {
		t.Fatalf("user: %s", d)
	}
	noHome := func() (string, error) { return "", errors.New("no home") }
	if d := defaultDataDir(1000, noHome); d != "data" {
		t.Fatalf("no home: %s", d)
	}
}

func TestDataDirSetWins(t *testing.T) {
	t.Setenv("CAPIBOX_DATA_DIR", "/srv/box")
	if c := Load(New()); c.DataDir != "/srv/box" {
		t.Fatalf("env: %+v", c.DataDir)
	}
}
