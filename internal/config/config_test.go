package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestACMEConfig(t *testing.T) {
	v := New()
	if c := Load(v); c.ACMEEnabled || c.HTTPAddr != "" || c.HTTPSAddr != "" || c.ACMEDirectory == "" {
		t.Fatalf("defaults: %+v", c)
	}
	t.Setenv("CAPIBOX_ACME_ENABLED", "true")
	t.Setenv("CAPIBOX_PUBLIC_HOST", "Box.Example.com.")
	c := Load(New())
	if !c.ACMEEnabled || c.HTTPAddr != ":80" || c.HTTPSAddr != ":443" || c.PublicHost != "box.example.com" {
		t.Fatalf("acme on: %+v", c)
	}
	t.Setenv("CAPIBOX_HTTPS_ADDR", ":8443")
	if c := Load(New()); c.HTTPSAddr != ":8443" || c.HTTPAddr != "" {
		t.Fatalf("an explicit listener keeps the other off: %+v", c)
	}
}

// Running ./capibox from its own folder must not read the binary as config.
func TestReadFileIgnoresBinaryNamedCapibox(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	os.Chdir(dir)
	os.WriteFile(filepath.Join(dir, "capibox"), []byte("\x7fELF\x00\x01binary"), 0o755)
	v := New()
	if err := ReadFile(v, ""); err != nil {
		t.Fatalf("binary was read as config: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "capibox.yaml"), []byte("port: \"9999\"\n"), 0o644)
	v = New()
	if err := ReadFile(v, ""); err != nil || v.GetString("port") != "9999" {
		t.Fatalf("capibox.yaml not read: %v %q", err, v.GetString("port"))
	}
}

// deploy/config.example.yaml in the repository is generated; it must match the code.
func TestExampleFileIsCurrent(t *testing.T) {
	want := Example()
	got, err := os.ReadFile("../../deploy/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("deploy/config.example.yaml is out of date: run `go run . local config example > deploy/config.example.yaml`")
	}
	if probs := Validate(want); len(probs) > 0 {
		t.Fatalf("the example does not validate: %v", probs)
	}
}

// A limit of what may be sent names the command that sends it.
func TestLimitsNameTheirCommand(t *testing.T) {
	want := map[string]string{"containers.volume_upload_max_mb": "capibox volume cp", "containers.build_context_max_mb": "capibox image build"}
	for _, k := range Keys {
		if command, ok := want[k.Name]; ok && !strings.Contains(k.Help, command) {
			t.Errorf("%s does not name %q: %s", k.Name, command, k.Help)
		}
		delete(want, k.Name)
	}
	if len(want) > 0 {
		t.Errorf("no such setting: %v", want)
	}
}

func TestValidate(t *testing.T) {
	probs := Validate([]byte("prot: 1\nport: \"8000\"\ndb:\n  driver: oracle\nbackup:\n  keep: many\n"))
	if len(probs) != 3 || !probs[0].Warning || probs[0].Line != 1 || probs[1].Key != "db.driver" || probs[2].Key != "backup.keep" {
		t.Fatalf("problems: %+v", probs)
	}
}

// What the server refuses to start with is an error here too: a name written
// twice, in a section or outside one, and a section written twice.
func TestValidateRepeatedNames(t *testing.T) {
	for text, want := range map[string]string{
		"port: \"8000\"\npaused: true\nport: \"9000\"\n":                      "line 3: port: already on line 1",
		"db:\n  driver: sqlite\n  driver: postgres\n":                         "line 3: db.driver: already on line 2",
		"backup:\n  keep: 10\nport: \"8000\"\nbackup:\n  dir: /srv/backups\n": "line 4: backup: already on line 1",
	} {
		probs := Validate([]byte(text))
		if len(probs) != 1 || probs[0].Warning || !strings.HasPrefix(probs[0].String(), want) {
			t.Errorf("%q: %v", text, probs)
		}
		file := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ReadFile(New(), file); err == nil {
			t.Errorf("%q: the server reads it", text)
		}
	}
	// The rest of what its reader refuses.
	if p := Validate([]byte("? [a, b]\n: 1\n")); len(p) != 1 || p[0].Warning {
		t.Errorf("a name that is a list: %v", p)
	}
}

// 0 in a setting where it does not mean "none" is said: the default counts.
func TestValidateZero(t *testing.T) {
	probs := Validate([]byte("drain_timeout: 0s\nroutes:\n  access_log_days: -1\nbackup:\n  keep: 0\n"))
	if len(probs) != 2 {
		t.Fatalf("problems: %v", probs)
	}
	for _, p := range probs {
		if !p.Warning || !strings.Contains(p.Message, "means the default") {
			t.Errorf("%v", p)
		}
	}
	// It is what Load does.
	v := New()
	for _, k := range Keys {
		if k.NoZero {
			v.Set(k.Name, 0)
		}
	}
	c, d := Load(v), Load(New())
	if c.AccessLogDays != d.AccessLogDays || c.BackupKeep != d.BackupKeep {
		t.Errorf("0 does not give the default: %+v", c)
	}
}

// outbound.allow takes only CIDR ranges, addresses and host names.
func TestValidateOutboundAllow(t *testing.T) {
	if p := Validate([]byte("outbound:\n  allow: [127.0.0.1/32, \"::1\", nas.lan]\n  allow_private: true\n")); len(p) != 0 {
		t.Fatalf("good entries: %v", p)
	}
	if p := Validate([]byte("outbound:\n  allow: [\"http://nas:8080\"]\n")); len(p) != 1 || !strings.Contains(p[0].Message, "outbound.allow") {
		t.Fatalf("bad entry: %v", p)
	}
}

// secure_cookies left unset is told apart from one set to false, so the
// server can treat public_host as HTTPS only in the first case.
func TestSecureCookiesSet(t *testing.T) {
	if c := Load(New()); c.SecureCookies || c.SecureCookiesSet {
		t.Fatalf("default: %+v", c)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "capibox.yaml")
	if err := os.WriteFile(p, []byte("secure_cookies: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := New()
	if err := ReadFile(v, p); err != nil {
		t.Fatal(err)
	}
	if c := Load(v); c.SecureCookies || !c.SecureCookiesSet {
		t.Fatalf("false in the file: %+v", c)
	}
	t.Setenv("CAPIBOX_SECURE_COOKIES", "true")
	if c := Load(New()); !c.SecureCookies || !c.SecureCookiesSet {
		t.Fatalf("true in the environment: %+v", c)
	}
}

// A file written by capibox leaves secure_cookies to it, unless it was
// given a value; one that turns it off beside public_host is told.
func TestWrittenFileLeavesSecureCookiesOut(t *testing.T) {
	set := func(data []byte) (probs []Problem, isSet bool) {
		t.Helper()
		p := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		v := New()
		if err := ReadFile(v, p); err != nil {
			t.Fatal(err)
		}
		return Validate(data), Load(v).SecureCookiesSet
	}
	v := New()
	written := Template(func(k Key) any { return v.Get(k.Name) })
	if probs, isSet := set(written); len(probs) != 0 || isSet || !strings.Contains(string(written), "\n# secure_cookies: false\n") {
		t.Errorf("a new file sets it (%v), problems %v", isSet, probs)
	}
	t.Setenv("CAPIBOX_SECURE_COOKIES", "true")
	v = New()
	if _, isSet := set(Template(func(k Key) any { return v.Get(k.Name) })); !isSet {
		t.Error("the value given was not written")
	}
	os.Unsetenv("CAPIBOX_SECURE_COOKIES")
	for data, warned := range map[string]bool{
		"public_host: box.example.com\nsecure_cookies: false\n": true,
		"public_host: box.example.com\nsecure_cookies: true\n":  false,
		"public_host: box.example.com\n":                        false,
		"public_host: \"\"\nsecure_cookies: false\n":            false,
		"secure_cookies: false\n":                               false,
	} {
		probs := Validate([]byte(data))
		if got := len(probs) == 1 && probs[0].Warning && probs[0].Key == "secure_cookies" && probs[0].Line == 2; got != warned || !warned && len(probs) > 0 {
			t.Errorf("%q: %v", data, probs)
		}
	}
}

// Every key belongs to a section of the example file; one that does not
// would be left out of it without a word.
func TestEveryKeyHasASection(t *testing.T) {
	ex := string(Example())
	for _, k := range Keys {
		leaf := k.Name[strings.LastIndex(k.Name, ".")+1:]
		if !strings.Contains(ex, leaf+":") {
			t.Errorf("%s is not in the example file: add its section to sections", k.Name)
		}
	}
}

// The default memory limit is checked by "config validate" the way the
// server reads it at start, so a typo is found before the restart.
func TestValidateDefaultMemory(t *testing.T) {
	for _, ok := range []string{"auto", "off", "none", "2048", "0", "AUTO"} {
		if probs := Validate([]byte("containers:\n  default_memory_mb: " + ok + "\n")); len(probs) != 0 {
			t.Errorf("%q: %+v", ok, probs)
		}
	}
	for _, bad := range []string{"lots", "-5", "1.5", "2GB"} {
		probs := Validate([]byte("containers:\n  default_memory_mb: " + bad + "\n"))
		if len(probs) != 1 || probs[0].Warning || !strings.Contains(probs[0].Message, "megabytes") {
			t.Errorf("%q: %+v", bad, probs)
		}
	}
}

// The folders inside the data folder follow it, set or not.
func TestFoldersOfTheDataDir(t *testing.T) {
	in := func(c *Config) bool {
		return c.ManifestsDir == filepath.Join(c.DataDir, "manifests") && c.BackupDir == filepath.Join(c.DataDir, "backups")
	}
	if c := Load(New()); !filepath.IsAbs(c.DataDir) || !in(c) {
		t.Errorf("default: data %s, manifests %s, backups %s", c.DataDir, c.ManifestsDir, c.BackupDir)
	}
	t.Setenv("CAPIBOX_DATA_DIR", "/srv/box")
	if c := Load(New()); c.DataDir != "/srv/box" || !in(c) {
		t.Errorf("set: data %s, manifests %s, backups %s", c.DataDir, c.ManifestsDir, c.BackupDir)
	}
	t.Setenv("CAPIBOX_MANIFESTS_DIR", "off")
	t.Setenv("CAPIBOX_BACKUP_DIR", "/srv/copies")
	if c := Load(New()); c.ManifestsDir != "" || c.BackupDir != "/srv/copies" {
		t.Errorf("of their own: manifests %q, backups %s", c.ManifestsDir, c.BackupDir)
	}
}

// A variable with nothing in it says none where that means something: typed
// before the command, or a line of the environment file. Elsewhere it is as if
// it were not there.
func TestEmptyVariables(t *testing.T) {
	t.Setenv("CAPIBOX_ROUTES_TCP_PORTS", "")
	t.Setenv("CAPIBOX_PORT", "")
	v := New()
	if c := Load(v); c.TCPPorts != "" || c.Port != "7171" {
		t.Errorf("without a file: %q, port %q", c.TCPPorts, c.Port)
	}
	unset(t, "CAPIBOX_BACKUP_SCHEDULE")
	if err := ReadFile(v, installed(t, "routes:\n  tcp_ports: 30000-30010\nbackup:\n  schedule: \"0 4 * * *\"\n", "CAPIBOX_BACKUP_SCHEDULE=\n")); err != nil {
		t.Fatal(err)
	}
	if c := Load(v); c.TCPPorts != "" || c.BackupSchedule != "" {
		t.Errorf("over the file: %q, %q", c.TCPPorts, c.BackupSchedule)
	}
	if v.GetString("routes.tcp_ports") != "" {
		t.Error("config show says another thing")
	}
}
