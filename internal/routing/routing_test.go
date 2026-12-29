package routing

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/capikit/capibox/internal/domain"
)

type routes []domain.Route

func (r routes) Routes(context.Context, string) ([]domain.Route, error) { return r, nil }

type dialer struct{ addr string }

func (d dialer) DialService(ctx context.Context, _, name string, _ int) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", d.addr)
}

func TestRouter(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "backend "+r.URL.Path+" host="+r.Host)
	}))
	defer backend.Close()
	capibox := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "capibox "+r.URL.Path) })

	rr := New(routes{
		{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80},
		{Name: "api", Host: "shop.example.com", Path: "/api", Service: "api", Port: 80, StripPath: true},
		{Name: "promo", Host: "promo.example.com", Path: "/promo", Service: "landing", Port: 80},
	}, dialer{strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(capibox)
	for _, c := range []struct{ host, path, want string }{
		{"shop.example.com", "/cart", "backend /cart host=shop.example.com"},
		{"shop.example.com:8443", "/api/items", "backend /items host=shop.example.com:8443"},
		{"other.example.com", "/cart", "capibox /cart"},
		{"promo.example.com", "/promo/a", "backend /promo/a host=promo.example.com"},
		{"other.example.com", "/login", "capibox /login"},
		{"other.example.com", "/promotion", "capibox /promotion"},
		{"other.example.com", "/promo/a", "capibox /promo/a"},
	} {
		req := httptest.NewRequest("GET", "http://"+c.host+c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if got := w.Body.String(); got != c.want {
			t.Errorf("%s%s: got %q, want %q", c.host, c.path, got, c.want)
		}
	}
	// The rest of a name whose path is a container's is nobody's: nothing of
	// capibox answers there, neither its pages nor its API.
	for _, path := range []string{"/", "/login", "/api/v1/workspaces", "/_app/x.js", "/promo/../login"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://promo.example.com"+path, nil))
		if strings.HasPrefix(w.Body.String(), "capibox") {
			t.Errorf("%s of a container's domain is answered by capibox: %q", path, w.Body)
		}
	}
}

// copies is a container with several copies: each connection goes to the
// next one, which does with it what it does.
type copies struct {
	mu    sync.Mutex
	do    []func(net.Conn)
	dials int
}

func (c *copies) DialService(context.Context, string, string, int) (net.Conn, error) {
	here, there := net.Pipe()
	c.mu.Lock()
	do := c.do[min(c.dials, len(c.do)-1)]
	c.dials++
	c.mu.Unlock()
	go do(there)
	return here, nil
}

// goesAway reads a request and ends without an answer; halfAnswers after its
// first bytes; answers does it well, and stays for more.
func goesAway(c net.Conn) {
	_, _ = http.ReadRequest(bufio.NewReader(c))
	c.Close()
}

func halfAnswers(c net.Conn) {
	_, _ = http.ReadRequest(bufio.NewReader(c))
	_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-")
	c.Close()
}

func answers(c net.Conn) {
	in := bufio.NewReader(c)
	for {
		req, err := http.ReadRequest(in)
		if err != nil {
			c.Close()
			return
		}
		_, _ = io.Copy(io.Discard, req.Body)
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	}
}

// A copy that went away without a byte of an answer is not the last word when
// asking again changes nothing.
func TestAnotherCopyAnswers(t *testing.T) {
	for _, c := range []struct {
		name, method, body string
		do                 []func(net.Conn)
		code, dials        int
	}{
		{"asked again", "GET", "", []func(net.Conn){goesAway, answers}, 200, 2},
		{"not for ever", "GET", "", []func(net.Conn){goesAway}, 502, 3},
		{"what may change something is asked once", "POST", "", []func(net.Conn){goesAway, answers}, 502, 1},
		{"so is what carries something", "GET", "x", []func(net.Conn){goesAway, answers}, 502, 1},
		{"and what began to be answered", "GET", "", []func(net.Conn){halfAnswers, answers}, 502, 1},
	} {
		d := &copies{do: c.do}
		rr := New(routes{{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80}}, d, slog.New(slog.DiscardHandler))
		if err := rr.Reload(context.Background()); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		rr.Wrap(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(c.method, "http://shop.example.com/", strings.NewReader(c.body)))
		if w.Code != c.code || d.dials != c.dials {
			t.Errorf("%s: %d after %d connections, want %d after %d", c.name, w.Code, d.dials, c.code, c.dials)
		}
		// Whoever visits reads what is wrong and who can see why.
		if says := w.Body.String(); c.code == 502 && !strings.HasPrefix(says, "The program behind this address is not answering. Its owner can see why") {
			t.Errorf("%s: the page says %q", c.name, says)
		}
	}
}

// When a copy is about to stop, its idle connections close at once, a request
// under way gets to end on its own, and the next one makes a new connection.
func TestRenew(t *testing.T) {
	arrived, goOn := make(chan bool), make(chan bool)
	closed := make(chan string, 4)
	stays := func(name string, slow bool) func(net.Conn) {
		return func(c net.Conn) {
			in := bufio.NewReader(c)
			for {
				if _, err := http.ReadRequest(in); err != nil {
					closed <- name
					return
				}
				if slow {
					arrived <- true
					<-goOn
				}
				_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: "+strconv.Itoa(len(name))+"\r\n\r\n"+name)
			}
		}
	}
	d := &copies{do: []func(net.Conn){stays("idle", false), stays("slow", true), stays("new", false)}}
	rr := New(routes{{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80, WorkspaceID: "ws"}}, d, slog.New(slog.DiscardHandler))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(http.NotFoundHandler())
	ask := func() string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://shop.example.com/", nil))
		return w.Body.String()
	}
	if got := ask() + " " + ask(); got != "idle idle" || d.dials != 1 {
		t.Fatalf("a connection serves many requests: %q on %d", got, d.dials)
	}
	rr.Renew("ws")
	if got := <-closed; got != "idle" {
		t.Fatalf("closed %q", got)
	}
	slow := make(chan string)
	go func() { slow <- ask() }()
	<-arrived
	rr.Renew("another workspace")
	rr.Renew("ws")
	if got := ask(); got != "new" {
		t.Errorf("after it: %q", got)
	}
	goOn <- true
	if got := <-slow; got != "slow" {
		t.Errorf("the request under way: %q", got)
	}
	if got := <-closed; got != "slow" {
		t.Errorf("its connection closes with it: %q", got)
	}
}
