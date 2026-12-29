package ctl

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// volumeServer has volumes with the files given, VOLUME:PATH, and takes new
// ones. It returns the files it has now.
func volumeServer(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	volumes := map[string]bool{}
	for name := range files {
		volume, _, _ := strings.Cut(name, ":")
		volumes[volume] = true
	}
	refuse := func(w http.ResponseWriter, status int, message string) {
		_, text, _ := strings.Cut(refusing(status, message), " ")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/"+testWorkspace)
		at := strings.Split(rest, "/")
		inside := r.URL.Query().Get("path")
		switch {
		case r.URL.Path == "/api/v1/workspaces":
			_, _ = io.WriteString(w, "[]")
		case rest == "/infra/volume" && r.Method == "POST":
			var o struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&o)
			volumes[o.Name] = true
			_, _ = fmt.Fprintf(w, `{"kind":"volume","name":%q,"action":"created"}`, o.Name)
		case strings.HasPrefix(rest, "/infra/volume/"):
			if !volumes[at[3]] {
				refuse(w, 404, "not found")
				return
			}
			_, _ = fmt.Fprintf(w, `{"kind":"volume","name":%q}`, at[3])
		case strings.HasSuffix(rest, "/files/content") && r.Method == "PUT":
			b, _ := io.ReadAll(r.Body)
			if string(b) == "too big" {
				refuse(w, 413, "the file is over the limit")
				return
			}
			files[at[2]+":"+inside] = string(b)
			_, _ = io.WriteString(w, "{}")
		case strings.HasSuffix(rest, "/files/content"):
			text, ok := files[at[2]+":"+inside]
			if !ok {
				refuse(w, 404, "not found")
				return
			}
			_, _ = io.WriteString(w, text)
		case strings.HasSuffix(rest, "/files"):
			entries := map[string]volumeEntry{}
			for name := range files {
				volume, file, _ := strings.Cut(name, ":")
				if volume != at[2] || inside != "" && !strings.HasPrefix(file, inside+"/") {
					continue
				}
				first, _, dir := strings.Cut(strings.TrimPrefix(file[len(inside):], "/"), "/")
				entries[first] = volumeEntry{Name: first, Dir: dir}
			}
			if len(entries) == 0 && (inside != "" || !volumes[at[2]]) {
				refuse(w, 404, "not found")
				return
			}
			list := []volumeEntry{{Name: "../../outside"}, {Name: ".."}} // never followed
			for _, e := range entries {
				list = append(list, e)
			}
			_ = json.NewEncoder(w).Encode(list)
		default:
			t.Errorf("the server was asked %s %s", r.Method, r.URL)
		}
	})
	return files
}

// onDisk are the files of a folder: path, then what it holds.
func onDisk(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		got[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Copying to a volume follows cp -r, and makes the volume when there is none.
func TestVolumeCpIn(t *testing.T) {
	dir := inFolder(t, map[string]string{"site/index.html": "<h1>", "site/img/logo.svg": "<svg>", "one.txt": "1", "big.bin": "too big", "none/x/.keep": ""})
	if err := os.Remove(filepath.Join(dir, "none/x/.keep")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("one.txt", filepath.Join(dir, "site/link")); err != nil { // not followed
		t.Fatal(err)
	}
	for _, c := range []struct {
		from, to string
		there    map[string]string // before
		want     []string          // what is new
	}{
		{"one.txt", "data:", nil, []string{"data:one.txt"}},
		{"one.txt", "data:/notes/first.txt", nil, []string{"data:notes/first.txt"}},
		{"one.txt", "data:notes/", nil, []string{"data:notes/one.txt"}},
		{"one.txt", "data:notes", map[string]string{"data:notes/a": "a"}, []string{"data:notes/one.txt"}},
		{"site", "data:", nil, []string{"data:site/img/logo.svg", "data:site/index.html"}},
		{"site", "data:www", nil, []string{"data:www/img/logo.svg", "data:www/index.html"}},
		{"site", "data:www", map[string]string{"data:www/a": "a"}, []string{"data:www/site/img/logo.svg", "data:www/site/index.html"}},
	} {
		before := map[string]string{}
		for k, v := range c.there {
			before[k] = v
		}
		files := volumeServer(t, before)
		out, _, err := run(t, "volume", "cp", filepath.Join(dir, c.from), c.to)
		var got []string
		for name := range files {
			if _, old := c.there[name]; !old {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("cp %s %s copied %v, want %v (%v)", c.from, c.to, got, c.want, err)
		}
		if made := strings.HasPrefix(out, "volume/data created\n"); made != (c.there == nil) || !strings.HasSuffix(out, " -> "+c.want[len(c.want)-1]+"\n") {
			t.Errorf("cp %s %s wrote %q", c.from, c.to, out)
		}
	}
	files := volumeServer(t, map[string]string{"data:a": "a"})
	if out, _, err := run(t, "volume", "cp", filepath.Join(dir, "none"), "data:"); err != nil || out != "no files in "+filepath.Join(dir, "none")+"\n" || len(files) != 1 {
		t.Errorf("an empty folder: %q %v %v", out, files, err)
	}
	if _, _, err := run(t, "volume", "cp", filepath.Join(dir, "big.bin"), "data:"); err == nil || !strings.Contains(err.Error(), "big.bin: the file is over the limit") {
		t.Errorf("too big: %v", err)
	}
	if _, _, err := run(t, "volume", "cp", filepath.Join(dir, "nope"), "new:"); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("one that is not there: %v", err)
	}
}

func TestVolumeCpOut(t *testing.T) {
	volumeServer(t, map[string]string{"data:www/index.html": "<h1>", "data:www/img/logo.svg": "<svg>", "data:one.txt": "1"})
	for _, c := range []struct {
		from, to string // to: inside a folder that exists
		want     map[string]string
	}{
		{"data:one.txt", "", map[string]string{"one.txt": "1"}},
		{"data:one.txt", "first.txt", map[string]string{"first.txt": "1"}},
		{"data:www", "", map[string]string{"www/index.html": "<h1>", "www/img/logo.svg": "<svg>"}},
		{"data:www", "site", map[string]string{"site/index.html": "<h1>", "site/img/logo.svg": "<svg>"}},
		{"data:", "", map[string]string{"data/one.txt": "1", "data/www/index.html": "<h1>", "data/www/img/logo.svg": "<svg>"}},
	} {
		dir := t.TempDir()
		if _, _, err := run(t, "volume", "cp", c.from, filepath.Join(dir, c.to)); err != nil {
			t.Errorf("cp %s: %v", c.from, err)
		}
		if got := onDisk(t, dir); !reflect.DeepEqual(got, c.want) {
			t.Errorf("cp %s %q wrote %v, want %v", c.from, c.to, got, c.want)
		}
	}
	if out, _, err := run(t, "volume", "cp", "data:one.txt", "-"); err != nil || out != "1" {
		t.Errorf("to standard output: %q %v", out, err)
	}
	for _, c := range [][3]string{
		{"data:nope", ".", "there is no nope in the volume data"},
		{"nope:x", ".", "there is no volume nope (capibox volume list shows them)"},
		{"data:www", "-", "only a file can be written to standard output"},
		{"data:a", "data:b", "one side must be a path here and the other VOLUME:PATH"},
		{"./a", "./b", "one side must be a path here and the other VOLUME:PATH"},
		{"data:one.txt", filepath.Join(t.TempDir(), "no", "folder"), "no such file"},
	} {
		if _, _, err := run(t, "volume", "cp", c[0], c[1]); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("cp %s %s: %v, want %s", c[0], c[1], err, c[2])
		}
	}
}

func TestVolumePaths(t *testing.T) {
	for text, want := range map[string]string{"data:a/b": "data:a/b", "data:/a/": "data:a", "data:": "data:", `C:\dir`: "", "C:/dir": "", "./x:y": "", ":x": "", "plain": "", "a b:c": ""} {
		ref, ok := parseVolumeRef(text)
		if ok != (want != "") || ok && ref.String() != want {
			t.Errorf("%q is read as %v, %v", text, ref, ok)
		}
	}
}

// The files of a volume, one by one: the path is the second word.
func TestVolumeFile(t *testing.T) {
	const at = "POST ws/infra/volume/assets/actions/"
	srv := play(t, map[string]string{at + "files": `[{"name":"audio","dir":true},{"name":"notes.txt","size":5}]`, at + "read": `{"content":"hello"}`,
		at + "write": `{"path":"notes.txt"}`, at + "remove": `{"path":"notes.txt"}`})
	for _, c := range []struct {
		args, action string
		want         map[string]any
	}{
		{"file list assets", "files", nil},
		{"file list assets audio", "files", map[string]any{"path": "audio"}},
		{"file show assets notes.txt", "read", map[string]any{"path": "notes.txt"}},
		{"file write assets notes.txt --content hello", "write", map[string]any{"path": "notes.txt", "content": "hello"}},
		{"file delete assets audio --recursive --yes", "remove", map[string]any{"path": "audio", "recursive": true}},
		{"file delete assets notes.txt", "remove", map[string]any{"path": "notes.txt"}},
	} {
		atTerminal(t, "assets:notes.txt")
		if _, _, err := run(t, append([]string{"volume"}, strings.Fields(c.args)...)...); err != nil {
			t.Errorf("capibox volume %s: %v", c.args, err)
			continue
		}
		if got, _ := srv.sent(t, at+c.action)["args"].(map[string]any); !reflect.DeepEqual(got, c.want) && len(got)+len(c.want) > 0 {
			t.Errorf("capibox volume %s sent %v, want %v", c.args, got, c.want)
		}
	}
	srv.took()
	atTerminal(t, "no")
	if _, _, err := run(t, "volume", "file", "delete", "assets", "notes.txt"); err == nil || err.Error() != "nothing was deleted" {
		t.Errorf("not confirmed: %v", err)
	}
	if got := srv.took(); len(got) != 0 {
		t.Errorf("deleted anyway: %v", got)
	}
	if _, _, err := run(t, "volume", "file", "show", "assets"); err == nil {
		t.Error("show needs the file")
	}
}
