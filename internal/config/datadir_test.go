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

// A folder written from where the server starts, like ./data, is kept whole:
// the containers start from another place and would not find it.
func TestRelativeFoldersAreMadeWhole(t *testing.T) {
	t.Setenv("CAPIBOX_DATA_DIR", "./data")
	t.Setenv("CAPIBOX_BACKUP_DIR", "copies")
	t.Setenv("CAPIBOX_MANIFESTS_DIR", "../files")
	here := t.TempDir()
	t.Chdir(here)
	c := Load(New())
	for name, got := range map[string][2]string{
		"data":      {c.DataDir, filepath.Join(here, "data")},
		"backups":   {c.BackupDir, filepath.Join(here, "copies")},
		"manifests": {c.ManifestsDir, filepath.Join(filepath.Dir(here), "files")},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: %s, want %s", name, got[0], got[1])
		}
	}
	t.Setenv("CAPIBOX_MANIFESTS_DIR", "off")
	if c := Load(New()); c.ManifestsDir != "" {
		t.Errorf("manifests turned off: %s", c.ManifestsDir)
	}
}
