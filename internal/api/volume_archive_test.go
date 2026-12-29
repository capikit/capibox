package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/domain"
)

// packed is a .tar.gz of these entries.
func packed(t *testing.T, entries ...tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		text := h.Uname // where these tests keep what a file holds
		h.Uname, h.Size = "", int64(len(text))
		if h.Mode == 0 && h.Typeflag != tar.TypeXGlobalHeader {
			h.Mode = 0o644
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func file(name, text string) tar.Header {
	return tar.Header{Typeflag: tar.TypeReg, Name: name, Uname: text}
}

// A folder of a volume becomes what an archive has: nothing of before stays,
// and nothing is written outside it.
func TestUnpackVolume(t *testing.T) {
	f := newServer(t)
	dir := t.TempDir()
	f.api.Infra.Engine = folderVolumes{dir: dir}
	cliOK(t, "volume", "create", "code")
	admin := os.Getenv("CAPIBOX_TOKEN")
	_, viewer := memberOf(t, f, "vi@example.com", domain.RoleViewer)
	at := f.server + "/api/v1/workspaces/" + f.ws + "/volumes/code/files/"
	put := func(key, folder, more string, body []byte) (int, string) {
		t.Helper()
		code, out, _ := doReq(t, "PUT", at+"archive?path="+url.QueryEscape(folder)+more, key, bytes.NewReader(body))
		return code, out
	}
	if code, out, _ := doReq(t, "PUT", at+"content?path=src/old.txt", admin, strings.NewReader("old")); code != http.StatusOK {
		t.Fatalf("a file of before: %d %s", code, out)
	}
	repo := packed(t,
		tar.Header{Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "made-up"}},
		tar.Header{Typeflag: tar.TypeDir, Name: "shop-1a2b/", Mode: 0o755},
		file("shop-1a2b/README.md", "# Shop"),
		tar.Header{Typeflag: tar.TypeReg, Name: "shop-1a2b/bin/run.sh", Uname: "echo hi", Mode: 0o755},
		tar.Header{Typeflag: tar.TypeSymlink, Name: "shop-1a2b/bin/again.sh", Linkname: "run.sh"},
		tar.Header{Typeflag: tar.TypeSymlink, Name: "shop-1a2b/bin/up.md", Linkname: "../README.md"},
		tar.Header{Typeflag: tar.TypeSymlink, Name: "shop-1a2b/out", Linkname: "../../secret"},
		tar.Header{Typeflag: tar.TypeSymlink, Name: "shop-1a2b/root", Linkname: "/etc"},
		tar.Header{Typeflag: tar.TypeChar, Name: "shop-1a2b/device"},
		file("shop-1a2b/twice.txt", "first"), file("shop-1a2b/twice.txt", "second"),
		file("../../../escape.txt", "outside"),
	)
	if code, out := put(viewer, "src", "", repo); code != http.StatusForbidden {
		t.Fatalf("a viewer: %d %s", code, out)
	}
	code, out := put(admin, "src", "&strip=1", repo)
	if code != http.StatusOK || !strings.Contains(out, `"files":4`) || !strings.Contains(out, `"path":"src"`) {
		t.Fatalf("unpacked: %d %s", code, out)
	}
	roots, err := os.ReadDir(dir)
	if err != nil || len(roots) != 1 {
		t.Fatalf("volumes: %v %v", roots, err)
	}
	src := filepath.Join(dir, roots[0].Name(), "src")
	for name, want := range map[string]string{"README.md": "# Shop", "bin/again.sh": "echo hi", "bin/up.md": "# Shop", "twice.txt": "second"} {
		if b, err := os.ReadFile(filepath.Join(src, name)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
	if fi, err := os.Stat(filepath.Join(src, "bin/run.sh")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("a program: %v %v", fi, err)
	}
	for _, name := range []string{"old.txt", "out", "root", "device", "shop-1a2b"} {
		if _, err := os.Lstat(filepath.Join(src, name)); err == nil {
			t.Errorf("%s is there", name)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.txt")); len(left) != 0 {
		t.Errorf("written outside the volume: %v", left)
	}
	// The whole volume, and a link of the archive is not a way out.
	through := packed(t, tar.Header{Typeflag: tar.TypeSymlink, Name: "a/up", Linkname: ".."}, file("a/up/in.txt", "in"))
	if code, out := put(admin, "", "", through); code != http.StatusOK {
		t.Errorf("a link inside: %d %s", code, out)
	} else if b, err := os.ReadFile(filepath.Join(dir, roots[0].Name(), "in.txt")); err != nil || string(b) != "in" {
		t.Errorf("through a link inside: %q %v", b, err)
	}
	if _, err := os.Lstat(src); err == nil {
		t.Error("the volume was not emptied")
	}

	log, err := f.st.ListAudit(t.Context(), domain.AuditQuery{WorkspaceID: f.ws, ActionPrefix: "infra.volume.file.unpack"})
	if err != nil || len(log) != 2 {
		t.Errorf("recorded: %+v %v", log, err)
	}
	for what, c := range map[string]struct {
		folder, more string
		body         []byte
		code         int
		says         string
	}{
		"not an archive": {"src", "", []byte("hello"), 400, "not a .tar.gz"},
		"cut":            {"src", "", repo[:len(repo)/2], 400, "cannot be read to its end"},
		"up":             {"../x", "", repo, 400, "not allowed"},
		"strip":          {"src", "&strip=x", repo, 400, "0 to 20"},
	} {
		if code, out := put(admin, c.folder, c.more, c.body); code != c.code || !strings.Contains(out, c.says) {
			t.Errorf("%s: %d %s", what, code, out)
		}
	}
	if code, out, _ := doReq(t, "PUT", f.server+"/api/v1/workspaces/"+f.ws+"/volumes/none/files/archive?path=src", admin, bytes.NewReader(repo)); code != http.StatusNotFound {
		t.Errorf("a volume there is not: %d %s", code, out)
	}
	f.api.Infra.BuildContextMax = 10
	if code, out := put(admin, "src", "", repo); code != http.StatusRequestEntityTooLarge && code != http.StatusBadRequest {
		t.Errorf("too large: %d %s", code, out)
	}
}
