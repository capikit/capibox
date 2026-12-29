package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/container/containertest"
	"github.com/capikit/capibox/internal/crypto"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// machine is a data folder with the server that runs on it.
type machine struct {
	t    *testing.T
	data string
	port string
	http *http.Client
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	jar, _ := cookiejar.New(nil)
	return &machine{t: t, data: filepath.Join(t.TempDir(), "data"), port: strconv.Itoa(l.Addr().(*net.TCPAddr).Port),
		http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

// env points the command line at this machine. The server takes the key out
// of the environment when it starts, so it is set before each command.
func (m *machine) env(key string) {
	m.t.Setenv("CAPIBOX_DATA_DIR", m.data)
	m.t.Setenv("CAPIBOX_PORT", m.port)
	m.t.Setenv("CAPIBOX_MASTER_KEY", key)
	m.t.Setenv("CAPIBOX_TEMPLATES_SOURCE", filepath.Dir(m.data)) // no list there, and nothing to download
}

func capibox(ctx context.Context, args ...string) error {
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	return root.ExecuteContext(ctx)
}

// start runs "capibox local run" with flags until the returned function stops
// it.
func (m *machine) start(key string, flags ...string) (stop func()) {
	m.t.Helper()
	m.env(key)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- capibox(ctx, append([]string{"local", "run"}, flags...)...) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				m.t.Errorf("the server ended with %v", err)
			}
		case <-time.After(30 * time.Second):
			m.t.Error("the server did not stop")
		}
	}
	m.t.Cleanup(stop)
	for range 200 {
		select {
		case err := <-done:
			done <- nil
			m.t.Fatalf("the server did not start: %v", err)
		default:
		}
		if res, err := m.http.Get("http://127.0.0.1:" + m.port + "/api/v1/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return stop
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.t.Fatal("the server does not answer")
	return nil
}

func (m *machine) call(method, path string, body any) map[string]any {
	m.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, "http://127.0.0.1:"+m.port+"/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "capibox")
	res, err := m.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		m.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	var out any
	_ = json.Unmarshal(b, &out)
	if o, ok := out.(map[string]any); ok {
		return o
	}
	return map[string]any{"items": out}
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// everything is one of each thing a workspace keeps, for a container whose
// program is not the root of its files.
const everything = `
kind: secret
name: mail
data: {password: made-up}
---
kind: config
name: site
data: {title: Shop}
---
kind: volume
name: orders
---
kind: container
name: shop
image: local/shop
user: "1000:1000"
port: 8080
env:
  GREETING: {secret: mail, key: password}
  TITLE: {config: site, key: title}
volumes: ["orders:/data"]
---
kind: addresses
name: office
cidrs: [203.0.113.7]
---
kind: domain
name: shop.example.com
to: shop
allow: [office]
tls: "off"
---
kind: job
name: report
image: local/shop
command: [/bin/app, echo, done]
schedule: 0 3 1 1 *
`

// export is what a workspace has, as the files that would make it again.
func (m *machine) export(ws string) string {
	m.t.Helper()
	res, err := m.http.Get("http://127.0.0.1:" + m.port + "/api/v1/workspaces/" + ws + "/infra/export")
	if err != nil {
		m.t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		m.t.Fatalf("export: %s %v %s", res.Status, err, b)
	}
	return string(b)
}

// volume is the folder a workspace's volume has in an engine's folder.
func volume(t *testing.T, root, name string) string {
	t.Helper()
	dirs, _ := filepath.Glob(filepath.Join(root, "volumes", "*_"+name))
	if len(dirs) != 1 {
		t.Fatalf("the folders of the volume %s: %v", name, dirs)
	}
	return dirs[0]
}

// A server's backup, put back on an empty machine with the same master key,
// is the same server: the person signs in, everything the workspace had is
// there, its secret opens, a volume's files belong to the container user that
// wrote them, and so is the image that was only ever on that server.
func TestBackupBringsAServerBack(t *testing.T) {
	key := crypto.GenerateKey()
	from := newMachine(t)
	root := filepath.Join(from.data, "containers")
	eng := containertest.EngineAt(t, root)
	stop := from.start(key)
	ws := from.signUp()
	if err := eng.ImageStore().Tag(containertest.Image, "local/shop", ws); err != nil {
		t.Fatal(err)
	}
	from.call("POST", "/workspaces/"+ws+"/infra/apply", map[string]any{"yaml": everything})
	had := from.export(ws)
	for _, name := range []string{"mail", "site", "orders", "shop", "office", "shop.example.com", "report"} {
		if !strings.Contains(had, "name: "+name+"\n") {
			t.Fatalf("%s is not in what the workspace has:\n%s", name, had)
		}
	}
	// Where a container has a single user, its files are the server's own.
	many := container.NewVolumeRestorer() != nil
	if many {
		if err := os.Chmod(volume(t, root, "orders"), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	from.inside(ws, "shop", "write", "/data/kept", "the order")
	file := from.backup()

	// While the server runs, and with a damaged file, nothing is touched.
	from.env(key)
	if err := capibox(context.Background(), "local", "restore", file, "--yes"); err == nil || !strings.Contains(err.Error(), "is running") {
		t.Errorf("restoring under a running server: %v", err)
	}
	from.call("DELETE", "/workspaces/"+ws+"/infra/container/shop", nil)
	stop()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(t.TempDir(), filepath.Base(file))
	if err := os.WriteFile(cut, raw[:len(raw)-20], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := capibox(context.Background(), "local", "restore", cut, "--yes"); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("restoring a truncated file: %v", err)
	}
	if aside, _ := filepath.Glob(filepath.Join(from.data, "before-restore-*")); len(aside) > 0 {
		t.Errorf("a damaged backup moved the data aside: %v", aside)
	}

	to := newMachine(t)
	root = filepath.Join(to.data, "containers")
	// The engine alone, without the image local/shop: that one is in the backup.
	containertest.EngineAt(t, root)
	to.env(key)
	if err := capibox(context.Background(), "local", "restore", file, "--yes"); err != nil {
		t.Fatal(err)
	}
	other := crypto.GenerateKey()
	to.env(other)
	if err := capibox(context.Background(), "local", "run"); err == nil || !strings.Contains(err.Error(), "does not match the key") {
		t.Errorf("starting with another master key: %v", err)
	}

	stop = to.start(key)
	to.signIn()
	if has := to.export(ws); has != had {
		t.Errorf("the workspace had:\n%s\nand has:\n%s", had, has)
	}
	if facts := to.inside(ws, "shop", "facts"); !strings.Contains(facts, "env=made-up") || !strings.Contains(facts, "uid=1000") {
		t.Errorf("the container does not get its secret, or its user: %s", facts)
	}
	if got := to.inside(ws, "shop", "cat", "/data/kept"); !strings.Contains(got, "the order") {
		t.Errorf("the volume after the restore: %s", got)
	}
	to.inside(ws, "shop", "write", "/data/kept", "another") // its user still owns the file
	to.call("DELETE", "/workspaces/"+ws+"/infra/container/shop", nil)
	stop()

	images, err := container.OpenImages(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := images.Get("local/shop"); err != nil || !images.Allowed("local/shop", ws) || images.Allowed("local/shop", "another") {
		t.Errorf("the image made on the first server: %v", err)
	}
	// A second restore moves the volume, which holds another user's files, aside.
	to.env(key)
	if err := capibox(context.Background(), "local", "restore", file, "--yes"); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Base(volume(t, root, "orders"))
	if old, _ := filepath.Glob(filepath.Join(to.data, "before-restore-*", "volumes", kept, "kept")); len(old) != 1 {
		t.Errorf("the replaced volume was not kept aside: %v", old)
	}
	if !many {
		t.Skip("containers have a single user on this machine: file owners not checked")
	}
}
