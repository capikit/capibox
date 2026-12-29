package infra

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/supply"
	"github.com/capikit/capibox/internal/orchestrator"
)

// volumeEngine keeps volumes as folders under dir, like the built-in engine.
type volumeEngine struct {
	container.Engine
	dir string
}

func (e volumeEngine) OpenVolumeRoot(name string, create bool) (*os.Root, error) {
	if name == "" || strings.Contains(name, "/") || strings.HasPrefix(name, ".") {
		return nil, container.ErrNotFound
	}
	p := filepath.Join(e.dir, name)
	if create {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(p); err != nil {
		return nil, container.ErrNotFound
	}
	return os.OpenRoot(p)
}

// dockerLike has no reachable volume files.
type dockerLike struct{ container.Engine }

func volumeSetup(t *testing.T) (*Manager, string) {
	m, _ := setup(t)
	dir := t.TempDir()
	keepVolumes(t, m, "ws", "assets", "v")
	m.Engine = volumeEngine{dir: filepath.Join(dir, "volumes")}
	return m, dir
}

// tarGz is an archive of files with these names.
func tarGz(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: 1, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte("x"))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func TestVolumeFilesRoundTrip(t *testing.T) {
	m, _ := volumeSetup(t)
	ctx := context.Background()
	n, err := m.Supply().WriteVolumeFile(ctx, "ws", "assets", "chars/hero.yaml", strings.NewReader("name: hero\n"))
	if err != nil || n != 11 {
		t.Fatalf("write: %d %v", n, err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "assets", "music.ogg", strings.NewReader("OGG")); err != nil {
		t.Fatal(err)
	}
	list, err := m.Supply().ListVolumeFiles(ctx, "ws", "assets", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "chars" || !list[0].Dir || list[1].Name != "music.ogg" || list[1].Size != 3 {
		t.Fatalf("list: %+v", list)
	}
	f, fi, err := m.Supply().OpenVolumeFile(ctx, "ws", "assets", "chars/hero.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "name: hero\n" || fi.Name() != "hero.yaml" {
		t.Fatalf("read %q", b)
	}
	// Uploading again replaces the file.
	m.Supply().WriteVolumeFile(ctx, "ws", "assets", "music.ogg", strings.NewReader("OGG2"))
	if list, _ := m.Supply().ListVolumeFiles(ctx, "ws", "assets", "."); list[1].Size != 4 {
		t.Fatalf("after replace: %+v", list)
	}
	// The upload claimed the volume for the workspace: another one cannot
	// see it nor write to it.
	if _, err := m.Supply().ListVolumeFiles(ctx, "other", "assets", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other workspace listed: %v", err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "other", "assets", "x", strings.NewReader("x")); err == nil {
		t.Fatal("other workspace wrote into the volume")
	}
	if _, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "assets", "chars"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("opened a folder as a file: %v", err)
	}
}

func TestVolumeFilesStayInside(t *testing.T) {
	m, dir := volumeSetup(t)
	ctx := context.Background()
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "ok.txt", strings.NewReader("ok")); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret")
	os.WriteFile(secret, []byte("nope"), 0o600)
	os.Symlink(secret, filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "link"))
	os.Symlink(dir, filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "up"))

	for _, p := range []string{"../secret", "/../secret", "a/../../secret", "..", "../../", "a/.."} {
		if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", p, strings.NewReader("x")); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("write %q: %v, want invalid", p, err)
		}
		if _, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "v", p); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("open %q: %v, want invalid", p, err)
		}
		if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", p, true); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("remove %q: %v, want invalid", p, err)
		}
		if _, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", p); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("list %q: %v, want invalid", p, err)
		}
	}
	// "/" is the volume's root, as for a program that mounts it.
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "/etc/passwd", strings.NewReader("mine")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "etc", "passwd")); string(b) != "mine" {
		t.Fatalf("an absolute path went elsewhere: %q", b)
	}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", "/etc"); err != nil || len(list) != 1 || list[0].Name != "passwd" {
		t.Fatalf("list /etc of the volume: %+v %v", list, err)
	}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", "/"); err != nil || len(list) < 2 {
		t.Fatalf("list / of the volume: %+v %v", list, err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "/", true); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("remove the whole volume: %v", err)
	}
	// Links a container left in the volume lead nowhere outside it.
	if f, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "v", "link"); err == nil {
		f.Close()
		t.Fatal("followed a link out of the volume")
	}
	if _, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", "up"); err == nil {
		t.Fatal("listed a folder outside the volume")
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "up/secret", strings.NewReader("x")); err == nil {
		t.Fatal("wrote through a link out of the volume")
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "up/secret", false); err == nil {
		t.Fatal("deleted through a link out of the volume")
	}
	if b, _ := os.ReadFile(secret); string(b) != "nope" {
		t.Fatalf("secret changed: %q", b)
	}
	// Deleting the link removes the link, not what it points at.
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "up", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

// What goes wrong with a path of a volume is said in words that people can act
// on, never as something that went wrong in the server.
func TestVolumeFilesSayWhatIsWrong(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may read and change every file")
	}
	m, dir := volumeSetup(t)
	m.Orch = orchestrator.New(m.Store, nil, quietLog())
	ctx := context.Background()
	files := m.Supply()
	write := func(p string) error {
		_, err := files.WriteVolumeFile(ctx, "ws", "v", p, strings.NewReader("x"))
		return err
	}
	for _, p := range []string{"theirs/file", "shut", "plain"} {
		if err := write(p); err != nil {
			t.Fatal(err)
		}
	}
	on := func(p string) string { return filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), p) }
	// What a container's user made is as closed to capibox as this.
	for p, mode := range map[string]os.FileMode{"theirs": 0, "shut": 0} {
		if err := os.Chmod(on(p), mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Chmod(on("theirs"), 0o700) })
	if err := os.Symlink("/etc", on("out")); err != nil {
		t.Fatal(err)
	}

	open := func(p string) error {
		f, _, err := files.OpenVolumeFile(ctx, "ws", "v", p)
		if err == nil {
			f.Close()
		}
		return err
	}
	list := func(p string) error { _, err := files.ListVolumeFiles(ctx, "ws", "v", p); return err }
	remove := func(p string) error { return files.RemoveVolumePath(ctx, "ws", "v", p, true) }
	unpack := func(p string) error {
		_, err := files.UnpackVolume(ctx, "ws", "v", p, 0, bytes.NewReader(tarGz(t, "a.txt")))
		return err
	}
	const one = "a container that uses this volume"
	theirs := func(p, who string) string {
		return p + " belongs to the user of a program, and capibox may not read or change it: go through " + who + ", with capibox container cp or its terminal"
	}
	type try struct {
		what string
		err  error
		want string
	}
	for _, c := range []try{
		{"list a folder", list("theirs"), theirs(`"theirs"`, one)},
		{"open a file", open("shut"), theirs(`"shut"`, one)},
		{"open a file in a folder", open("theirs/file"), theirs(`"theirs/file"`, one)},
		{"write in a folder", write("theirs/new"), theirs(`"theirs"`, one)},
		{"make a folder in one", write("theirs/a/b"), theirs(`"theirs/a"`, one)},
		{"delete a file in one", remove("theirs/file"), theirs(`"theirs/file"`, one)},
		{"delete it with what it has", remove("theirs"), theirs(`"theirs"`, one)},
		{"unpack in one", unpack("theirs"), theirs(`"theirs"`, one)},
		{"open below a file", open("plain/x"), `part of "plain/x" is a file, not a folder`},
		{"write below a file", write("plain/x"), `part of "plain" is a file, not a folder`},
		{"a name that is too long", write(strings.Repeat("a", 300)), "is too long for the name of a file"},
		{"open through a link", open("out/hosts"), `"out/hosts" is a link that leads out of the volume`},
		{"write through a link", write("out/x"), `"out" is a link that leads out of the volume`},
		{"unpack over all", unpack(""), theirs(`"/"`, one)},
	} {
		if !errors.Is(c.err, domain.ErrInvalid) || !strings.Contains(c.err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.what, c.err, c.want)
		}
	}
	// It names the container that mounts the volume, when there is one.
	if _, err := m.Create(ctx, "ws", objOf("container", "web", map[string]any{"image": "nginx:1", "volumes": []any{"v:/data"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if err := list("theirs"); err == nil || !strings.Contains(err.Error(), theirs(`"theirs"`, "container/web")) {
		t.Errorf("a volume in use: %v", err)
	}
}

func TestVolumeUploadLimit(t *testing.T) {
	m, dir := volumeSetup(t)
	m.VolumeUploadMax = 10
	ctx := context.Background()
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "a.bin", strings.NewReader("0123456789")); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "a.bin", strings.NewReader("0123456789X")); !errors.Is(err, supply.ErrVolumeFileTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	// The old file is intact and nothing was left aside.
	if b, _ := os.ReadFile(filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "a.bin")); string(b) != "0123456789" {
		t.Fatalf("file now %q", b)
	}
	if list, _ := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); len(list) != 1 {
		t.Fatalf("left behind: %+v", list)
	}
	if (&Manager{}).Supply().VolumeUploadLimit() != supply.DefaultVolumeUploadMax {
		t.Fatal("default limit")
	}
}

func TestVolumeRemove(t *testing.T) {
	m, _ := volumeSetup(t)
	ctx := context.Background()
	for _, p := range []string{"out/a.png", "out/b/c.png", "keep.txt"} {
		if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", p, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "out", false); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("folder without recursive: %v", err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "out", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "keep.txt", false); err != nil {
		t.Fatal(err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "keep.txt", false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "", true); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("the volume root: %v", err)
	}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); err != nil || len(list) != 0 {
		t.Fatalf("after remove: %+v %v", list, err)
	}
}

func TestVolumeFilesNeedBuiltInEngine(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	keepVolumes(t, m, "ws", "v")
	m.Engine = dockerLike{}
	if _, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); !errors.Is(err, supply.ErrVolumeFilesUnsupported) {
		t.Fatalf("docker: %v", err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "a", strings.NewReader("x")); !errors.Is(err, supply.ErrVolumeFilesUnsupported) {
		t.Fatalf("docker write: %v", err)
	}
	// A volume no container mounted yet is empty.
	m.Engine = volumeEngine{dir: t.TempDir()}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); err != nil || len(list) != 0 {
		t.Fatalf("unmade volume: %+v %v", list, err)
	}
}
