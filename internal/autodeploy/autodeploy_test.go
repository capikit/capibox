package autodeploy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

type call struct{ ws, refs string }

func rig(t *testing.T, fail func(o resource.Object) error) (*Watcher, *[]call) {
	dir := t.TempDir()
	var mu sync.Mutex
	calls := &[]call{}
	w := &Watcher{Dir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Workspaces: func(context.Context) ([]domain.Workspace, error) {
			return []domain.Workspace{{ID: "w1", Name: "Main"}, {ID: "w2", Name: "Marketing"}}, nil
		},
		Apply: func(_ context.Context, ws domain.Workspace, objs []resource.Object) ([]string, error) {
			var refs, did []string
			for _, o := range objs {
				refs = append(refs, o.Ref())
				if fail != nil {
					if err := fail(o); err != nil {
						return did, err
					}
				}
				did = append(did, o.Ref()+" created")
			}
			mu.Lock()
			*calls = append(*calls, call{ws.ID, strings.Join(refs, " ")})
			mu.Unlock()
			return did, nil
		}}
	return w, calls
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScanAppliesChangedFilesInOrder(t *testing.T) {
	w, calls := rig(t, nil)
	ctx := context.Background()
	write(t, w.Dir, "address.yaml", "kind: domain\nname: shop.example.com\nto: container/web\n")
	write(t, w.Dir, "zz-data.yaml", "kind: volume\nname: data\n")
	write(t, w.Dir, "marketing/jobs.yml", "kind: job\nname: a\nimage: x\n---\n# nothing\n---\nkind: job\nname: b\nimage: y\n")
	write(t, w.Dir, "notes.txt", "ignored")
	w.Scan(ctx)
	// The volume before the jobs, the jobs before the domain; what is in one
	// file goes together, and a subfolder's files to the workspace of its name.
	want := []call{{"w1", "volume/data"}, {"w2", "job/a job/b"}, {"w1", "domain/shop.example.com"}}
	if !slices.Equal(*calls, want) {
		t.Fatalf("applied %+v", *calls)
	}
	// Unchanged files are not applied again.
	w.Scan(ctx)
	if len(*calls) != 3 {
		t.Fatalf("applied again: %d", len(*calls))
	}
	write(t, w.Dir, "address.yaml", "kind: domain\nname: shop.example.com\nto: container/shop\n")
	w.Scan(ctx)
	if len(*calls) != 4 {
		t.Fatalf("change not applied: %d", len(*calls))
	}
	files := w.Files()
	if len(files) != 3 || files[0].Status != "applied" || !slices.Equal(files[1].Messages, []string{"job/a created", "job/b created"}) {
		t.Fatalf("files %+v", files)
	}
	if w.FilesFor("w1") != 2 || w.FilesFor("w2") != 1 || w.LastScan().IsZero() {
		t.Errorf("counted %d and %d, last read %v", w.FilesFor("w1"), w.FilesFor("w2"), w.LastScan())
	}
	// A file taken away is forgotten; what it made stays.
	if err := os.Remove(filepath.Join(w.Dir, "zz-data.yaml")); err != nil {
		t.Fatal(err)
	}
	w.Scan(ctx)
	if len(w.Files()) != 2 || len(*calls) != 4 {
		t.Errorf("files %+v, applied %d times", w.Files(), len(*calls))
	}
}

// A new server has capibox's own workspace before the first person's: no file
// goes there, neither from the top of the folder nor from one of its name.
func TestScanLeavesTheSystemWorkspaceAlone(t *testing.T) {
	w, calls := rig(t, nil)
	list := []domain.Workspace{{ID: domain.SystemWorkspaceID, Name: "System"}}
	w.Workspaces = func(context.Context) ([]domain.Workspace, error) { return slices.Clone(list), nil }
	write(t, w.Dir, "top.yaml", "kind: volume\nname: data\n")
	write(t, w.Dir, "system/x.yaml", "kind: volume\nname: data\n")
	w.Scan(t.Context())
	f := w.Files()
	if len(*calls) > 0 || len(f) != 2 || !strings.Contains(f[0].Error, `no workspace named "system"`) || f[1].Error != "there is no workspace yet" {
		t.Fatalf("applied %+v, files %+v", *calls, f)
	}
	// Once somebody has a workspace, the file at the top goes to it.
	list = append(list, domain.Workspace{ID: "w1", Name: "Main"})
	write(t, w.Dir, "top.yaml", "kind: volume\nname: orders\n")
	w.Scan(t.Context())
	if want := []call{{"w1", "volume/orders"}}; !slices.Equal(*calls, want) {
		t.Fatalf("applied %+v", *calls)
	}
}

func TestScanReportsErrors(t *testing.T) {
	w, calls := rig(t, func(o resource.Object) error {
		if o.Name == "bad" {
			return errors.New("job/bad: image is required")
		}
		return nil
	})
	write(t, w.Dir, "unknown/x.yaml", "kind: job\nname: a\n")
	write(t, w.Dir, "bad.yaml", "kind: job\nname: good\nimage: x\n---\nkind: job\nname: bad\n")
	write(t, w.Dir, "text.yaml", "just words\n")
	write(t, w.Dir, "empty.yaml", "# nothing yet\n")
	w.Scan(context.Background())
	for path, want := range map[string]string{
		"unknown/x.yaml": `no workspace named "unknown"`,
		"bad.yaml":       "job/bad: image is required",
		"text.yaml":      "document 1: expected key: value pairs",
		"empty.yaml":     "the file holds no resource",
	} {
		i := slices.IndexFunc(w.Files(), func(f File) bool { return f.Path == path })
		if i < 0 {
			t.Errorf("%s was not seen", path)
		} else if f := w.Files()[i]; f.Status != "error" || !strings.Contains(f.Error, want) {
			t.Errorf("%s: %+v", path, f)
		} else if path == "bad.yaml" && !slices.Equal(f.Messages, []string{"job/good created"}) {
			t.Errorf("what was made before the error is not said: %+v", f)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("applied %+v", *calls)
	}
}

// The folder is made when it is not there, and read until the server stops.
func TestRun(t *testing.T) {
	w, calls := rig(t, nil)
	w.Dir = filepath.Join(w.Dir, "manifests")
	w.Every = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { w.Run(ctx); close(ended) }()
	for end := time.Now().Add(5 * time.Second); w.LastScan().IsZero() && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	write(t, w.Dir, "data.yaml", "kind: volume\nname: data\n")
	for end := time.Now().Add(5 * time.Second); w.FilesFor("w1") == 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	stop()
	<-ended
	if len(*calls) != 1 {
		t.Errorf("applied %+v", *calls)
	}
}

// Which workspace a file goes to.
func TestPick(t *testing.T) {
	two := []domain.Workspace{{ID: "w1", Name: "Main"}, {ID: "w2", Name: "Shop"}, {ID: "w3", Name: "shop"}}
	for rel, want := range map[string]string{"a.yaml": "w1", "MAIN/a.yaml": "w1", "w3/a.yaml": "w3"} {
		if ws, err := pick(two, rel); err != nil || ws.ID != want {
			t.Errorf("%s: %+v %v", rel, ws, err)
		}
	}
	if _, err := pick(two, "shop/a.yaml"); err == nil || !strings.Contains(err.Error(), "2 workspaces are named") {
		t.Errorf("two of the same name: %v", err)
	}
	if _, err := pick(nil, "a.yaml"); err == nil {
		t.Error("a workspace where there is none")
	}
}
