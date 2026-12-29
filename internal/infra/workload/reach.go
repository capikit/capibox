package workload

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/desk"
)

// Reaching the port of a container from inside capibox: for a request, and
// for a port carried to somebody's computer. When nothing answers, people are
// told what the container is doing, which says more than the connection that
// failed.

// told reports whether an error is of a kind that people are shown. Any other
// is the server's own business: they are told that something went wrong, and
// only the log says what.
func told(err error) bool {
	for _, kind := range []error{domain.ErrInvalid, domain.ErrNotFound, domain.ErrConflict, domain.ErrForbidden, domain.ErrUnavailable, desk.ErrUnavailable} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return false
}

// needsCopy is the answer to who needs a running copy, when there is none.
func (m *Desk) needsCopy(s domain.Service) error {
	if err := m.noneRuns(s); err != nil {
		return err
	}
	return stillStarts(s) // one began meanwhile
}

// noneRuns says why no copy of a container runs and what to do about it. It
// is nil when one does.
func (m *Desk) noneRuns(s domain.Service) error {
	st := m.orch.Status(s)
	for _, r := range st.Replicas {
		if r.State == "running" {
			return nil
		}
	}
	switch is := workloadStatus(s, st); {
	case s.Stopped:
		return fmt.Errorf("%w: container %q is turned off: start it first", domain.ErrConflict, s.Name)
	case s.Replicas == 0:
		return fmt.Errorf("%w: container %q has 0 copies: edit copies to run it", domain.ErrConflict, s.Name)
	case is.Reason == "Completed" || is.Reason == "Ended":
		return fmt.Errorf("%w: container %q ended by itself: restart it to run it again", domain.ErrConflict, s.Name)
	case is.Reason == "Paused":
		return fmt.Errorf("%w: container %q is paused: resume it first", domain.ErrConflict, s.Name)
	case st.LastError != "":
		return fmt.Errorf("%w: container %q does not run: %s", domain.ErrConflict, s.Name, st.LastError)
	}
	return stillStarts(s)
}

func stillStarts(s domain.Service) error {
	return fmt.Errorf("%w: container %q is still starting: try again in a moment", domain.ErrConflict, s.Name)
}

// Dial connects to a port of a container's copies, the way its
// service does (port 0: the first).
func (m *Desk) Dial(ctx context.Context, ws, name string, port int) (net.Conn, error) {
	if m.orch == nil {
		return nil, desk.ErrUnavailable
	}
	s, err := m.orch.Get(ctx, ws, name)
	if err != nil {
		_, spec, ok := m.labelService(ctx, ws, name)
		if !ok {
			return nil, fmt.Errorf("%w: service %q", domain.ErrNotFound, name)
		}
		if port == 0 && len(spec.Ports) > 0 {
			port = spec.Ports[0].Port
		}
		c, err := m.DialService(ctx, ws, name, port)
		if err != nil && !told(err) {
			err = fmt.Errorf("%w: nothing answers at port %d of the containers that service %q reaches", domain.ErrConflict, port, name)
		}
		return c, err
	}
	if port == 0 {
		if len(s.Ports) == 0 {
			return nil, domain.Invalid("port", fmt.Sprintf("%s has no ports; say which one", name))
		}
		port = s.Ports[0].Target
	}
	c, err := m.orch.DialService(ctx, ws, name, port)
	if err == nil || told(err) {
		return c, err
	}
	if none := m.noneRuns(s); none != nil {
		return nil, none
	}
	return nil, deaf(s, m.orch.Status(s), port)
}

// deaf says that a container runs and nothing answers at a port of it, and
// what to do about it.
func deaf(s domain.Service, st domain.ServiceStatus, port int) error {
	var its []string
	for _, p := range s.Ports {
		its = append(its, fmt.Sprint(p.Target))
	}
	next := "capibox container why " + s.Name + " says what it waits for"
	switch {
	case len(its) == 0:
		next = "it has no port of its own"
	case !slices.Contains(its, fmt.Sprint(port)):
		next = "its own port is " + strings.Join(its, ", ")
	case st.Ready == 0 && st.LastError != "": // it is started again and again, or its check fails
		return fmt.Errorf("%w: container %q is not ready: %s", domain.ErrConflict, s.Name, st.LastError)
	}
	return fmt.Errorf("%w: container %q runs, and nothing answers at port %d of it: %s", domain.ErrConflict, s.Name, port, next)
}

// RequestResult is the answer to a request sent from inside.
type RequestResult struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// Truncated: the body was longer than what is shown.
	Truncated bool `json:"truncated,omitempty"`
}

// requestTime is how long a request from inside waits for its answer.
var requestTime = 30 * time.Second

// Request sends an HTTP request to a container's service from inside
// capibox and returns the answer (the first 64 KiB of the body).
func (m *Desk) Request(ctx context.Context, ws, name string, port int, method, path, body string) (RequestResult, error) {
	if method == "" {
		method = http.MethodGet
	}
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return m.Dial(ctx, ws, name, port) },
		DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: requestTime,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), "http://"+name+path, strings.NewReader(body))
	if err != nil {
		return RequestResult{}, domain.Invalid("path", err.Error())
	}
	resp, err := cl.Do(req)
	if err != nil {
		return RequestResult{}, noAnswer(name, err)
	}
	defer resp.Body.Close()
	const max = 64 << 10
	b, _ := io.ReadAll(io.LimitReader(resp.Body, max+1))
	out := RequestResult{Status: resp.StatusCode, Headers: map[string]string{}, Body: string(b)}
	if len(b) > max {
		out.Body, out.Truncated = string(b[:max]), true
	}
	for k, v := range resp.Header {
		out.Headers[k] = strings.Join(v, ", ")
	}
	return out, nil
}

// noAnswer says why a request that was sent came back with nothing.
func noAnswer(name string, err error) error {
	var sent *url.Error
	if errors.As(err, &sent) {
		err = sent.Err // without the address, which is only a name in here
	}
	switch {
	case told(err):
		return err
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return fmt.Errorf("%w: %q did not answer within %s", domain.ErrConflict, name, requestTime)
	case errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET):
		return fmt.Errorf("%w: %q closed the connection without an answer", domain.ErrConflict, name)
	}
	return fmt.Errorf("%w: what answers at this port of %q does not speak HTTP", domain.ErrConflict, name)
}
