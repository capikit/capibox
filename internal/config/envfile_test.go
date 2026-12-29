package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/crypto"
)

// unset takes variables out of the environment for one test.
func unset(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
}

// installed writes a config file with an environment file beside it, as on an
// installed server.
func installed(t *testing.T, yaml, env string) (file string) {
	t.Helper()
	dir := t.TempDir()
	file = filepath.Join(dir, "config.yaml")
	for name, text := range map[string]string{file: yaml, filepath.Join(dir, EnvFileName): env} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return file
}

// The environment file is read as systemd reads it for the service.
func TestParseEnvFile(t *testing.T) {
	text := strings.Join([]string{
		`# a comment`,
		`; another`,
		``,
		`PLAIN=postgres://ana:pa$$word@example.com:5432/shop?sslmode=disable`,
		`  SPACES = two words   `,
		`DOUBLE="a \"quoted\" \$1 \n # not a comment"`,
		`SINGLE='as \it is $HOME'`,
		`JOINED=one\`,
		`two`,
		`LINES="first`,
		`second"`,
		`INNER=it"s 'fine'`,
		`BACK=a\ b\\c`,
		`EMPTY=`,
		`TWO="a" 'b'`,
		`SHARP=a#b`,
		`not a variable`,
		`export NOT=this`,
		`1NOT=this`,
		`=nor this`,
		"CR=dos\r",
		`LAST="no end`,
	}, "\n")
	got := map[string]string{}
	lines := map[string]int{}
	for _, e := range parseEnvFile(text) {
		got[e.name], lines[e.name] = e.value, e.line
	}
	want := map[string]string{
		"PLAIN": "postgres://ana:pa$$word@example.com:5432/shop?sslmode=disable", "SPACES": "two words",
		"DOUBLE": `a "quoted" $1 \n # not a comment`, "SINGLE": `as \it is $HOME`, "JOINED": "onetwo", "LINES": "first\nsecond",
		"INNER": `it"s 'fine'`, "BACK": `a b\c`, "EMPTY": "", "TWO": "ab", "SHARP": "a#b", "CR": "dos", "LAST": "no end",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if lines["PLAIN"] != 4 || lines["LINES"] != 10 || lines["INNER"] != 12 {
		t.Errorf("lines: %v", lines)
	}
}

// Commands typed on the server see the settings kept in the environment file,
// as the service does; one set before the command wins.
func TestEnvFileCounts(t *testing.T) {
	unset(t, "CAPIBOX_DB_DSN", "CAPIBOX_BACKUP_KEEP", "UNRELATED", crypto.EnvMasterKey, crypto.EnvMasterKeyFile)
	t.Setenv("CAPIBOX_PORT", "9001")
	file := installed(t, "port: \"8000\"\nbackup:\n  keep: 2\n", `CAPIBOX_PORT=9000
CAPIBOX_BACKUP_KEEP=3
CAPIBOX_DB_DSN="file:/srv/shop.db"
CAPIBOX_MASTER_KEY=made-up-too
UNRELATED=1
`)
	v := New()
	if err := ReadFile(v, file); err != nil {
		t.Fatal(err)
	}
	c := Load(v)
	if c.Port != "9001" || c.BackupKeep != 3 || c.DBDSN != "file:/srv/shop.db" {
		t.Errorf("port %q, backups %d, dsn %q", c.Port, c.BackupKeep, c.DBDSN)
	}
	if os.Getenv(crypto.EnvMasterKey) != "made-up-too" {
		t.Error("the master key in the file was not taken")
	}
	if _, set := os.LookupEnv("UNRELATED"); set {
		t.Error("a variable that is no setting was taken")
	}
	if EnvFile("") != "" || EnvFile(filepath.Join(t.TempDir(), "config.yaml")) != "" {
		t.Error("an environment file where there is none")
	}
}

// A master key typed before the command, in either form, is the one used.
func TestEnvFileMasterKeyTyped(t *testing.T) {
	unset(t, crypto.EnvMasterKey)
	t.Setenv(crypto.EnvMasterKeyFile, "old.key")
	if err := ReadFile(New(), installed(t, "", "CAPIBOX_MASTER_KEY=another\n")); err != nil {
		t.Fatal(err)
	}
	if v := os.Getenv(crypto.EnvMasterKey); v != "" {
		t.Errorf("the key of the file came before the one typed: %q", v)
	}
}

// An environment file that cannot be read is said, not passed over.
func TestEnvFileUnreadable(t *testing.T) {
	file := installed(t, "", "CAPIBOX_PORT=9000\n")
	env := filepath.Join(filepath.Dir(file), EnvFileName)
	if err := os.Chmod(env, 0); err != nil {
		t.Fatal(err)
	}
	err := ReadFile(New(), file)
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	var e *EnvFileError
	if !errors.As(err, &e) || e.File != env || !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "use sudo") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateEnv(t *testing.T) {
	probs := ValidateEnv([]byte(`# settings
CAPIBOX_PRT=8000
CAPIBOX_BACKUP_KEEP=many

CAPIBOX_PORT=8000
CAPIBOX_MASTER_KEY=made-up
CAPIBOX_OUTBOUND_ALLOW=192.168.1.20,10.0.0.0/8
CAPIBOX_DB_DSN=
CAPIBOX_ROUTES_ACCESS_LOG_DAYS=0
`))
	if len(probs) != 3 {
		t.Fatalf("problems: %v", probs)
	}
	if p := probs[0]; p.Line != 2 || !p.Warning || !strings.Contains(p.Message, "did you mean CAPIBOX_PORT?") {
		t.Errorf("a typo: %v", p)
	}
	if p := probs[1]; p.Line != 3 || p.Warning || p.Key != "CAPIBOX_BACKUP_KEEP" {
		t.Errorf("a wrong value: %v", p)
	}
	if p := probs[2]; p.Line != 9 || !p.Warning || !strings.Contains(p.Message, "the default, 14") {
		t.Errorf("a zero: %v", p)
	}
}
