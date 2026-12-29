package templates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aead.dev/minisign"

	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/netguard"
)

// Source is where the list comes from.
type Source interface {
	Get(ctx context.Context) ([]byte, error)
}

// NewSource reads templates.source: an https address, a folder of this
// machine, or nothing (only the server's own templates).
func NewSource(where string) (Source, error) {
	where = strings.TrimSpace(where)
	switch {
	case where == "":
		return nil, nil
	case strings.HasPrefix(where, "https://"):
		return web(strings.TrimRight(where, "/") + "/" + ListFile), nil
	case filepath.IsAbs(where):
		return folder(where), nil
	}
	return nil, fmt.Errorf("templates.source: %q is neither an https address nor the full path of a folder", where)
}

// web downloads the list, through the outbound guard.
type web string

func (s web) Get(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, string(s), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "capibox")
	resp, err := netguard.Client(0).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", s, resp.Status)
	}
	return limited(resp.Body)
}

// folder is a folder with the same file, for a server without internet.
type folder string

func (s folder) Get(context.Context) ([]byte, error) {
	f, err := os.OpenInRoot(string(s), ListFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return limited(f)
}

func limited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxList+1))
	if err == nil && len(b) > maxList {
		err = errors.New("the list of templates is too large")
	}
	return b, err
}

const (
	// every is how often the list is looked up.
	every = 12 * time.Hour
	// maxOwn is the largest file of the server's own that is read.
	maxOwn = 256 << 10
)

// Shelf is the templates of a server.
type Shelf struct {
	// Dir holds the server's own templates (*.yaml, one in each file) and the
	// list as it was last downloaded.
	Dir string
	// Source is where the official list comes from; nil: nowhere.
	Source Source
	// Key is the one the list must be signed with.
	Key minisign.PublicKey
	Log *slog.Logger

	mu   sync.Mutex
	list List
	told map[string]string // the broken files already told in the log, as they were
}

func (s *Shelf) path() string { return filepath.Join(s.Dir, ListFile) }

// Files answers the templates by their names, for infra.Manager.
func (s *Shelf) Files() map[string]string {
	own := s.own()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := maps.Clone(s.list.Templates)
	if out == nil {
		out = map[string]string{}
	}
	maps.Copy(out, own)
	return out
}

// own reads the server's own templates. One that cannot be used is told in
// the log once, and again when the file changes.
func (s *Shelf) own() map[string]string {
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.yaml"))
	out := map[string]string{}
	for _, f := range files {
		b, err := readOwn(f)
		if err != nil {
			s.tell(f, err.Error(), err)
			continue
		}
		t, err := resource.ParseTemplate(b)
		if err != nil {
			s.tell(f, string(b), err)
			continue
		}
		out[t.Name] = string(b)
	}
	return out
}

func readOwn(file string) ([]byte, error) {
	if info, err := os.Stat(file); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() || info.Size() > maxOwn {
		return nil, fmt.Errorf("not a file of up to %d KB", maxOwn>>10)
	}
	return os.ReadFile(file)
}

func (s *Shelf) tell(file, now string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if was, ok := s.told[file]; ok && was == now {
		return
	}
	if s.told == nil {
		s.told = map[string]string{}
	}
	s.told[file] = now
	s.Log.Warn("templates: this file is not used", "file", file, "error", err)
}

// Load takes the official list kept from the last time the server ran.
func (s *Shelf) Load() {
	if s.Source == nil {
		return
	}
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var l List
	if err == nil {
		l, err = Open(s.Key, b)
	}
	if err != nil {
		s.Log.Warn("templates: the list kept here was not used", "error", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = l
}

// Sync downloads the official list and starts using it when it is newer. What
// is here goes on being offered whatever happens.
func (s *Shelf) Sync(ctx context.Context) error {
	if s.Source == nil {
		return nil
	}
	b, err := s.Source.Get(ctx)
	if err != nil {
		return fmt.Errorf("the list of templates could not be downloaded: %w", err)
	}
	l, err := Open(s.Key, b)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case l.Serial < s.list.Serial:
		return fmt.Errorf("the list of templates served now (%d) is older than the one here (%d); it was not used", l.Serial, s.list.Serial)
	case l.Serial == s.list.Serial:
		return nil
	}
	s.list = l
	// Kept for a start without the internet.
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	tmp := s.path() + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

// Run keeps the list up to date until ctx ends: twice a day, and soon after a
// failure, more and more apart while it lasts.
func (s *Shelf) Run(ctx context.Context) { s.run(ctx, time.Minute) }

func (s *Shelf) run(ctx context.Context, first time.Duration) {
	if s.Source == nil {
		return
	}
	retry, failing := first, false
	for {
		wait := every
		if err := s.Sync(ctx); err != nil {
			if !failing { // said once, not at every try
				s.Log.Warn("templates: not up to date; trying again later", "error", err)
			}
			wait, retry, failing = retry, min(retry*2, every), true
		} else {
			if failing {
				s.Log.Info("templates: up to date again")
			}
			retry, failing = first, false
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
