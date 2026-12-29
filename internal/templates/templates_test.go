package templates

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aead.dev/minisign"

	"github.com/capikit/capibox/internal/netguard"
)

const cacheFile = "template: cache\ntitle: Cache\nhelp: keeps things at hand\ncontainer: {image: \"cache:1\"}\n"

func keys(t *testing.T) (minisign.PublicKey, minisign.PrivateKey) {
	t.Helper()
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// served is a source whose answer changes.
type served struct {
	mu    sync.Mutex
	body  []byte
	err   error
	asked atomic.Int32
}

func (s *served) Get(context.Context) ([]byte, error) {
	s.asked.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.body, s.err
}

func (s *served) set(b []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body, s.err = b, err
}

// log is what the server wrote, read while it writes.
type log struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func signed(t *testing.T, key minisign.PrivateKey, l List) []byte {
	t.Helper()
	b, err := l.Sign(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Only what the key signed is a list, whole and as the list it was made for.
func TestOpen(t *testing.T) {
	pub, priv := keys(t)
	other, _ := keys(t)
	good := signed(t, priv, List{Serial: 3, Templates: map[string]string{"cache": cacheFile}})
	l, err := Open(pub, good)
	if err != nil || l.Serial != 3 || l.Templates["cache"] != cacheFile {
		t.Fatalf("%+v %v", l, err)
	}
	elsewhere := minisign.SignWithComments(priv, []byte(`{"serial":3}`), "capibox v1.0.0", "")
	for name, bad := range map[string]struct {
		key  minisign.PublicKey
		data []byte
	}{
		"nothing":            {pub, nil},
		"another key":        {other, good},
		"changed":            {pub, bytes.Replace(good, []byte("cache:1"), []byte("cache:2"), 1)},
		"made for a release": {pub, append(append(bytes.TrimRight(elsewhere, "\n"), '\n'), `{"serial":3}`...)},
		"not JSON":           {pub, append(append(bytes.TrimRight(minisign.Sign(priv, []byte("{")), "\n"), '\n'), '{')},
	} {
		if _, err := Open(bad.key, bad.data); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// The list is kept for the next start, and an older one is never taken.
func TestSyncAndLoad(t *testing.T) {
	pub, priv := keys(t)
	src, out := &served{}, &log{}
	s := &Shelf{Dir: filepath.Join(t.TempDir(), "templates"), Source: src, Key: pub, Log: slog.New(slog.NewTextHandler(out, nil))}
	s.Load() // nothing there yet
	ctx := context.Background()
	src.set(nil, errors.New("no internet"))
	if err := s.Sync(ctx); err == nil || len(s.Files()) != 0 {
		t.Fatalf("without internet: %v %v", err, s.Files())
	}
	src.set(signed(t, priv, List{Serial: 2, Templates: map[string]string{"cache": cacheFile}}), nil)
	if err := s.Sync(ctx); err != nil || s.Files()["cache"] != cacheFile {
		t.Fatalf("%v %v", err, s.Files())
	}
	src.set(signed(t, priv, List{Serial: 1}), nil)
	if err := s.Sync(ctx); err == nil || !strings.Contains(err.Error(), "older") || len(s.Files()) != 1 {
		t.Fatalf("an older list: %v", err)
	}
	// The next start, without internet.
	next := &Shelf{Dir: s.Dir, Source: src, Key: pub, Log: s.Log}
	if next.Load(); next.Files()["cache"] != cacheFile {
		t.Fatalf("not kept: %v", next.Files())
	}
	// What is on the disk is checked too.
	if err := os.WriteFile(s.path(), []byte("a\nb\nc\nd\n{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	spoiled := &Shelf{Dir: s.Dir, Source: src, Key: pub, Log: s.Log}
	if spoiled.Load(); len(spoiled.Files()) != 0 || !strings.Contains(out.String(), "was not used") {
		t.Errorf("a spoiled list: %v, log %s", spoiled.Files(), out)
	}
	// A server with no source offers only its own.
	alone := &Shelf{Dir: s.Dir, Log: s.Log}
	alone.Load()
	alone.Run(ctx)
	if err := alone.Sync(ctx); err != nil || len(alone.Files()) != 0 {
		t.Errorf("no source: %v %v", err, alone.Files())
	}
}

// A template put in the folder is offered at once, in the place of an
// official one of its name; one that cannot be used is told once.
func TestOwnTemplates(t *testing.T) {
	pub, priv := keys(t)
	out := &log{}
	s := &Shelf{Dir: t.TempDir(), Source: &served{body: signed(t, priv, List{Serial: 1, Templates: map[string]string{"cache": cacheFile}})}, Key: pub,
		Log: slog.New(slog.NewTextHandler(out, nil))}
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	mine := strings.Replace(cacheFile, "cache:1", "mine:1", 1)
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("cache.yaml", mine)
	put("site.yaml", strings.Replace(cacheFile, "template: cache", "template: site", 1))
	put("broken.yaml", "template: broken\nnonsense: 1\n")
	put("large.yaml", strings.Repeat("#", maxOwn+1))
	put("notes.txt", "nothing to do with it")
	for range 2 {
		if f := s.Files(); len(f) != 2 || f["cache"] != mine || f["site"] == "" {
			t.Fatalf("offered: %v", f)
		}
	}
	if n := strings.Count(out.String(), "this file is not used"); n != 2 {
		t.Errorf("told %d times: %s", n, out)
	}
	put("broken.yaml", "template: broken\nother: 1\n")
	if s.Files(); strings.Count(out.String(), "this file is not used") != 3 {
		t.Errorf("a file changed and still broken was not told: %s", out)
	}
}

// Run tries again after a failure, and says it once.
func TestRun(t *testing.T) {
	pub, priv := keys(t)
	src, out := &served{err: errors.New("no internet")}, &log{}
	s := &Shelf{Dir: t.TempDir(), Source: src, Key: pub, Log: slog.New(slog.NewTextHandler(out, nil))}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { s.run(ctx, time.Millisecond); close(ended) }()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("waited for " + what)
			}
		}
	}
	wait("a third try", func() bool { return src.asked.Load() > 2 })
	src.set(signed(t, priv, List{Serial: 1, Templates: map[string]string{"cache": cacheFile}}), nil)
	wait("the list", func() bool { return len(s.Files()) == 1 })
	wait("the log", func() bool { return strings.Contains(out.String(), "up to date again") })
	stop()
	<-ended
	if n := strings.Count(out.String(), "not up to date"); n != 1 {
		t.Errorf("the failure was told %d times: %s", n, out)
	}
}

func TestNewSource(t *testing.T) {
	if s, err := NewSource(" "); s != nil || err != nil {
		t.Errorf("none: %v %v", s, err)
	}
	for _, bad := range []string{"http://example.com/t", "templates", "ftp://example.com"} {
		if _, err := NewSource(bad); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	if s, err := NewSource("https://example.com/t/"); err != nil || s != web("https://example.com/t/"+ListFile) {
		t.Errorf("an address: %v %v", s, err)
	}
	dir := t.TempDir()
	s, err := NewSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(context.Background()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an empty folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ListFile), []byte("a list"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Get(context.Background()); err != nil || string(b) != "a list" {
		t.Errorf("a folder: %q %v", b, err)
	}
}

func TestDownload(t *testing.T) {
	if err := netguard.Configure(netguard.Config{Allow: []string{"127.0.0.1/32"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = netguard.Configure(netguard.Config{}) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			_, _ = w.Write([]byte("a list"))
		case "/huge":
			_, _ = w.Write(make([]byte, maxList+1))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if b, err := web(srv.URL + "/list").Get(ctx); err != nil || string(b) != "a list" {
		t.Errorf("%q %v", b, err)
	}
	for path, want := range map[string]string{"/huge": "too large", "/gone": "404"} {
		if _, err := web(srv.URL + path).Get(ctx); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := web("https://exa mple.com").Get(ctx); err == nil {
		t.Error("an address that is none")
	}
}

func TestDigest(t *testing.T) {
	a := map[string]string{"a": "1", "b": "2"}
	if Digest(a) != Digest(map[string]string{"b": "2", "a": "1"}) || Digest(a) == Digest(map[string]string{"a": "1", "b": "3"}) || Digest(a) == Digest(nil) {
		t.Error("the digest does not tell sets apart")
	}
}
