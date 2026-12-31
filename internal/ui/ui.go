// Package ui serves the SvelteKit single-page app embedded in the binary.
package ui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

//go:embed all:web/build
var webBuildFS embed.FS

// SPA serves static assets and falls back to index.html for client routes.
type SPA struct {
	// The build, whose text files are kept compressed (cmd/pack of capikit/release):
	// app.js is there as app.js.gz, and is sent as it is to browsers, which
	// all take gzip.
	staticFS fs.FS
	built    time.Time
	// csp is the Content-Security-Policy of the interface's page.
	csp string
}

var inlineScriptRE = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// pagePolicy builds the Content-Security-Policy of the interface: scripts
// only from this server, plus the one inline script of the build (by its
// hash). A javascript: link or injected markup then cannot run anything,
// whatever slipped past the checks on what members save, and the page asks
// nothing of any other server.
func pagePolicy(index []byte) string {
	scripts := "script-src 'self'"
	for _, m := range inlineScriptRE.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return strings.Join([]string{
		"default-src 'self'", scripts, "style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob:", "font-src 'self' data:",
		"connect-src 'self'", "worker-src 'self' blob:", "object-src 'none'",
		"base-uri 'self'", "form-action 'self'", "frame-ancestors 'none'",
	}, "; ")
}

func init() {
	// Not in Go's table; browsers expect this type for the manifest of an
	// interface that is kept on the home screen.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// NewSPA loads the embedded build.
func NewSPA() (*SPA, error) {
	staticFS, err := fs.Sub(webBuildFS, "web/build")
	if err != nil {
		return nil, fmt.Errorf("load embedded frontend: %w", err)
	}
	return newSPA(staticFS)
}

func newSPA(files fs.FS) (*SPA, error) {
	s := &SPA{staticFS: files, built: time.Now()}
	if f, packed := s.open("index.html"); f != nil {
		defer f.Close()
		index, err := content(f, packed)
		if err != nil {
			return nil, fmt.Errorf("read the embedded page: %w", err)
		}
		s.csp = pagePolicy(index)
	}
	return s, nil
}

// open finds a file of the build and tells whether it is kept compressed;
// nil when there is none.
func (s *SPA) open(name string) (f fs.File, packed bool) {
	for _, n := range []string{name + ".gz", name} {
		f, err := s.staticFS.Open(n)
		if err != nil {
			continue
		}
		if st, err := f.Stat(); err == nil && !st.IsDir() {
			return f, n != name
		}
		f.Close()
	}
	return nil, false
}

// content is a file as it was before it was compressed.
func content(f io.Reader, packed bool) ([]byte, error) {
	if packed {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		f = zr
	}
	return io.ReadAll(f)
}

// ServeHTTP implements http.Handler.
func (s *SPA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	upath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if upath == "" {
		upath = "index.html"
	}
	f, packed := s.open(upath)
	if f == nil {
		// A missing build asset (a page open from an older build asking for a
		// chunk that no longer exists) must be a 404, not index.html: the app
		// then notices and reloads itself instead of failing on bad JavaScript.
		if strings.HasPrefix(upath, "_app/") {
			http.NotFound(w, r)
			return
		}
		if f, packed = s.open("index.html"); f == nil {
			http.Error(w, "The web interface was not built into this binary. Run `make build`.", http.StatusServiceUnavailable)
			return
		}
		upath = "index.html"
	}
	defer f.Close()
	if upath == "index.html" {
		s.policy(w)
	}
	if strings.HasPrefix(upath, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		// index.html and version.json change with every build.
		w.Header().Set("Cache-Control", "no-cache")
	}
	s.serve(w, r, upath, f, packed)
}

func (s *SPA) policy(w http.ResponseWriter) {
	if s.csp != "" {
		w.Header().Set("Content-Security-Policy", s.csp)
	}
}

// serve sends a file of the build: a compressed one as it is when the browser
// accepts gzip, opened for the few clients that do not.
func (s *SPA) serve(w http.ResponseWriter, r *http.Request, name string, f fs.File, packed bool) {
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if packed {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	body, seeks := f.(io.ReadSeeker) // embedded files do
	if packed && seeks && acceptsGzip(r) && r.Header.Get("Range") == "" {
		w.Header().Set("Content-Encoding", "gzip")
	} else if packed || !seeks {
		raw, err := content(f, packed)
		if err != nil {
			http.Error(w, "could not read the file", http.StatusInternalServerError)
			return
		}
		body = bytes.NewReader(raw)
	}
	http.ServeContent(w, r, name, s.built, body)
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		enc, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(enc), "gzip") && strings.ReplaceAll(q, " ", "") != "q=0" {
			return true
		}
	}
	return false
}
