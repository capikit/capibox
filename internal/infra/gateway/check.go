package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/routing"
)

// Check is what a domain answered to a test request.
type Check struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
	Body   string `json:"body"`
	Note   string `json:"note,omitempty"`
}

// CheckDomain sends a GET for path through the router, as a visitor would,
// and returns the answer.
func (g *Desk) CheckDomain(ctx context.Context, ws, name, path string) (Check, error) {
	row, err := g.records.Row(ctx, ws, "domain", name)
	if err != nil {
		return Check{}, err
	}
	routes, err := routesOf(row)
	if err != nil {
		return Check{}, err
	}
	host, full := name, "/"+strings.TrimPrefix(path, "/")
	if sub, ok := strings.CutPrefix(name, "*."); ok {
		host = "check." + sub // some name it answers for
	}
	// Built from a parsed address: a path that is not one (a space in it)
	// is refused here, where httptest's request would panic.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://domain.invalid"+full, nil)
	if err != nil || strings.ContainsAny(full, " \t\r\n") {
		return Check{}, domain.Invalid("path", "not a path a request can carry")
	}
	var rt domain.Route
	for _, r := range routes {
		if r.Matches(req.URL.Path) && len(r.Path) > len(rt.Path) {
			rt = r
		}
	}
	if rt.Name == "" {
		return Check{URL: "http://" + host + full, Status: http.StatusNotFound, Note: "nothing leads anywhere from this address"}, nil
	}
	c := Check{URL: "http://" + host + full}
	if rt.Redirect != "" {
		c.Status, c.Note = http.StatusPermanentRedirect, "visitors are sent to "+rt.Redirect+full
		return c, nil
	}
	if rt.Panel {
		c.Status, c.Note = http.StatusOK, "capibox's own panel answers at this address"
		return c, nil
	}
	if g.router == nil {
		return c, desk.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req.RequestURI, req.RemoteAddr = req.URL.RequestURI(), "127.0.0.1:0"
	req = routing.Quiet(req.WithContext(ctx))
	req.Host = host
	rec := httptest.NewRecorder()
	g.router.Wrap(http.NotFoundHandler()).ServeHTTP(rec, req)
	body := rec.Body.String()
	if len(body) > 2000 {
		body = body[:2000] + "..."
	}
	c.Status, c.Body = rec.Code, body
	return c, nil
}
