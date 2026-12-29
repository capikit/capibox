package ctl

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/coder/websocket"
)

// inContainer is a command of a container as the server joins it to capibox: it
// is told to start, reads its input and writes, and ends with a code or, on
// an error, without one.
type inContainer func(start map[string]any, in io.Reader, out, errOut io.Writer) (int, error)

// joinedServer runs the command each path (after the workspace's) has.
func joinedServer(t *testing.T, commands map[string]inContainer) {
	t.Helper()
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		run := commands[strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/"+testWorkspace+"/")]
		if run == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"message":"no such copy"}}`)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		var start map[string]any
		if _, first, err := conn.Read(r.Context()); err != nil || json.Unmarshal(first, &start) != nil {
			t.Errorf("the first message: %q %v", first, err)
			return
		}
		pr, pw := io.Pipe()
		go func() {
			for {
				typ, data, err := conn.Read(r.Context())
				if err != nil {
					pw.CloseWithError(io.ErrUnexpectedEOF)
					return
				}
				if typ == websocket.MessageText && strings.Contains(string(data), "eof") {
					pw.Close()
				} else if typ == websocket.MessageBinary {
					_, _ = pw.Write(data)
				}
			}
		}()
		writer := func(mark byte) io.Writer {
			return writerFunc(func(p []byte) (int, error) {
				return len(p), conn.Write(r.Context(), websocket.MessageBinary, append([]byte{mark}, p...))
			})
		}
		code, err := run(start, pr, writer(1), writer(2))
		pr.Close()
		if err == errCut {
			return
		}
		end := map[string]any{"type": "exit", "code": code}
		if err != nil {
			end = map[string]any{"type": "error", "message": err.Error()}
		}
		raw, _ := json.Marshal(end)
		_ = conn.Write(r.Context(), websocket.MessageText, raw)
		conn.Close(websocket.StatusNormalClosure, "")
	})
}

// errCut ends a command by ending its connection.
var errCut = errors.New("cut")

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestCommandInAContainer(t *testing.T) {
	joinedServer(t, map[string]inContainer{
		"broken": func(_ map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
			io.WriteString(out, "half")
			return 0, errCut
		},
		"failed": func(map[string]any, io.Reader, io.Writer, io.Writer) (int, error) {
			return 0, errors.New("the container is gone")
		},
		"repeat": func(_ map[string]any, in io.Reader, out, errOut io.Writer) (int, error) {
			b, err := io.ReadAll(in)
			if err != nil {
				return 0, err
			}
			io.WriteString(errOut, "warn")
			_, err = out.Write(b)
			return 3, err
		},
		// It ends without reading what comes in.
		"deaf": func(_ map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
			io.WriteString(out, "done")
			return 0, nil
		},
	})
	c, err := connect()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	try := func(what string, in io.Reader) (int, string, string, error) {
		var out, errOut bytes.Buffer
		code, err := c.command(ctx, "/"+what, nil, in, &out, &errOut)
		return code, out.String(), errOut.String(), err
	}
	if code, _, _, err := try("broken", nil); code != -1 || err == nil || !strings.Contains(err.Error(), "ended before") {
		t.Errorf("broken: %d %v", code, err)
	}
	if code, _, _, err := try("failed", nil); code != -1 || err == nil || err.Error() != "the container is gone" {
		t.Errorf("failed: %d %v", code, err)
	}
	if _, _, _, err := try("missing", nil); err == nil || err.Error() != "no such copy" {
		t.Errorf("missing: %v", err)
	}
	if code, out, errOut, err := try("repeat", strings.NewReader("a\x00\xffz")); code != 3 || out != "a\x00\xffz" || errOut != "warn" || err != nil {
		t.Errorf("repeat: %d %q %q %v", code, out, errOut, err)
	}
	if code, out, _, err := try("repeat", nil); code != 3 || out != "" || err != nil {
		t.Errorf("with nothing to read: %d %q %v", code, out, err)
	}
	// Whoever gave the input never says that it ended.
	silent, open := io.Pipe()
	defer open.Close()
	if code, out, _, err := try("deaf", silent); code != 0 || out != "done" || err != nil {
		t.Errorf("deaf: %d %q %v", code, out, err)
	}
	// Half of the input is not taken for all of it, nor half of the output.
	if _, _, _, err := try("repeat", io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errors.New("bad disk")))); err == nil || !strings.Contains(err.Error(), "bad disk") {
		t.Errorf("an input that fails: %v", err)
	}
	if _, err := c.command(ctx, "/repeat", nil, strings.NewReader("x"), &failAfter{}, io.Discard); err == nil || strings.Contains(err.Error(), "ended before") {
		t.Errorf("an output that fails: %v", err)
	}
}

// A server that has no such way in yet is older than this capibox.
func TestCommandOnAnOlderServer(t *testing.T) {
	covServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) })
	if _, _, err := run(t, "container", "exec", "api", "--", "ls"); err == nil || !strings.Contains(err.Error(), "capibox admin update") {
		t.Fatalf("on an older server: %v", err)
	}
}

func TestRunningExec(t *testing.T) {
	var got map[string]any
	joinedServer(t, map[string]inContainer{"containers/web-1/exec": func(start map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
		got = start
		_, err := io.WriteString(out, "hello\n")
		return 0, err
	}})
	out, _, err := run(t, "running", "exec", "web-1", "-e", "A=1", "--", "echo", "hello")
	if err != nil || out != "hello\n" {
		t.Fatalf("exec: %q %v", out, err)
	}
	if env, _ := got["env"].(map[string]any); env["A"] != "1" {
		t.Fatalf("start: %v", got)
	}
	if _, _, err := run(t, "running", "exec", "missing", "--", "true"); err == nil {
		t.Fatal("an unknown container")
	}
}

func TestContainerCp(t *testing.T) {
	fails := func(code int, said string) inContainer {
		return func(_ map[string]any, _ io.Reader, _, errOut io.Writer) (int, error) {
			_, err := io.WriteString(errOut, said+"\n")
			return code, err
		}
	}
	// A tar of pack/a.txt, padded as tar pads it.
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	tw.WriteHeader(&tar.Header{Name: "pack/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "pack/a.txt", Mode: 0o644, Size: 2})
	tw.Write([]byte("hi"))
	tw.Close()
	archive.Write(make([]byte, 300<<10))

	var sent bytes.Buffer
	joinedServer(t, map[string]inContainer{
		"infra/container/api/exec": func(start map[string]any, in io.Reader, out, _ io.Writer) (int, error) {
			cmd, _ := json.Marshal(start["cmd"])
			var err error
			if strings.Contains(string(cmd), "tar xf") {
				sent.Reset()
				_, err = sent.ReadFrom(in)
			} else {
				_, err = out.Write(archive.Bytes())
			}
			return 0, err
		},
		"infra/container/garbled/exec": func(_ map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
			_, _ = io.WriteString(out, strings.Repeat("not an archive ", 100))
			return 0, nil
		},
		"infra/container/bare/exec":  fails(127, "sh: 1: tar: not found"),
		"infra/container/empty/exec": fails(127, `exec: "tar": executable file not found in $PATH`),
		"infra/container/shut/exec":  fails(2, "tar: /x: Permission denied"),
	})

	dst := t.TempDir()
	if _, _, err := run(t, "container", "cp", "api:/app/pack", dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "pack", "a.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("copied out: %q %v", b, err)
	}
	src := filepath.Join(t.TempDir(), "conf.txt")
	big := bytes.Repeat([]byte("value"), 5<<20)
	os.WriteFile(src, big, 0o644)
	if _, _, err := run(t, "container", "cp", src, "api:/etc/app"); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&sent)
	if h, err := tr.Next(); err != nil || h.Name != "conf.txt" {
		t.Fatalf("sent archive: %v %v", h, err)
	}
	if b, _ := io.ReadAll(tr); !bytes.Equal(b, big) {
		t.Fatalf("%d bytes arrived of %d", len(b), len(big))
	}
	noTar := "the container has no tar, which copying uses; files kept in a volume need nothing inside it (capibox volume cp)"
	for name, want := range map[string]string{"garbled": "tar", "bare": noTar, "empty": noTar, "shut": "copy failed: tar: /x: Permission denied", "gone": "no such copy"} {
		if _, _, err := run(t, "container", "cp", name+":/x", dst); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("out of %s: %v", name, err)
		}
		if _, _, err := run(t, "container", "cp", src, name+":/x"); name != "garbled" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("into %s: %v", name, err)
		}
	}
}

// Copying in follows cp: into a folder that is there, or that ends with /, and
// otherwise to the name given. The lines meant for the container run in the
// shell of this machine, in a folder of the test.
func TestContainerCpGivesTheName(t *testing.T) {
	var inside string
	joinedServer(t, map[string]inContainer{
		"infra/container/api/exec": func(start map[string]any, in io.Reader, out, errOut io.Writer) (int, error) {
			list, _ := start["cmd"].([]any)
			argv := make([]string, len(list))
			for i := range list {
				argv[i], _ = list[i].(string)
			}
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = inside, in, out, errOut
			err := cmd.Run()
			var ended *exec.ExitError
			if errors.As(err, &ended) {
				return ended.ExitCode(), nil
			}
			return 0, err
		},
	})
	here := inFolder(t, map[string]string{"menu.txt": "soup", "pack/a.txt": "a", "pack/sub/b.txt": "b"})
	for _, c := range []struct{ from, to, want string }{
		{"menu.txt", "conf", "conf/menu.txt=soup conf/old.txt=old"},
		{"menu.txt", "conf/", "conf/menu.txt=soup conf/old.txt=old"},
		{"menu.txt", "conf/old.txt", "conf/old.txt=soup"},
		{"menu.txt", "conf/today.txt", "conf/old.txt=old conf/today.txt=soup"},
		{"menu.txt", "new/deep/today.txt", "conf/old.txt=old new/deep/today.txt=soup"},
		{"menu.txt", "new/deep/", "conf/old.txt=old new/deep/menu.txt=soup"},
		{"menu.txt", "today.txt", "conf/old.txt=old today.txt=soup"},
		{"menu.txt", ".", "conf/old.txt=old menu.txt=soup"},
		{"pack", "conf", "conf/old.txt=old conf/pack/a.txt=a conf/pack/sub/b.txt=b"},
		{"pack/", "conf/new", "conf/new/a.txt=a conf/new/sub/b.txt=b conf/old.txt=old"},
	} {
		inside = inFolder(t, map[string]string{"conf/old.txt": "old"})
		if _, _, err := run(t, "container", "cp", here+"/"+c.from, "api:"+c.to); err != nil {
			t.Errorf("cp %s %s: %v", c.from, c.to, err)
			continue
		}
		var got []string
		_ = filepath.WalkDir(inside, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				rel, _ := filepath.Rel(inside, p)
				got = append(got, rel+"="+string(b))
			}
			return err
		})
		if strings.Join(got, " ") != c.want {
			t.Errorf("cp %s %s:\n%v, want\n%v", c.from, c.to, got, c.want)
		}
	}
	// What cannot be written says so.
	inside = inFolder(t, map[string]string{"conf": "a file"})
	if _, _, err := run(t, "container", "cp", here+"/menu.txt", "api:conf/today.txt"); err == nil || !strings.Contains(err.Error(), "copy failed: ") {
		t.Errorf("into a file: %v", err)
	}
}

// failAfter accepts n bytes, then fails.
type failAfter struct{ n int }

func (f *failAfter) Write(b []byte) (int, error) {
	if len(b) > f.n {
		return 0, io.ErrShortWrite
	}
	f.n -= len(b)
	return len(b), nil
}

// A socket cannot go in an archive and is left out; a writer that fails
// in the middle of a file stops the archive.
func TestTarPathSocketAndShortWrite(t *testing.T) {
	dir, err := os.MkdirTemp("", "ctl")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("content"), 0o644)
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Skip("no unix sockets:", err)
	}
	defer ln.Close()
	var b bytes.Buffer
	if err := tarPath(dir, "x", &b); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	tr := tar.NewReader(&b)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		names[filepath.Base(h.Name)] = true
	}
	if !names["a.txt"] || names["s.sock"] {
		t.Fatalf("archive: %v", names)
	}
	if err := tarPath(filepath.Join(dir, "a.txt"), "x", &failAfter{n: 512}); err == nil {
		t.Fatal("a writer that fails in the middle of a file")
	}
}
