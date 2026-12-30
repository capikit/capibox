package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestReferenceCoversRoutes(t *testing.T) {
	documented := map[string]bool{}
	for _, e := range reference {
		k := e.Method + " " + e.Path
		if documented[k] {
			t.Errorf("documented twice: %s", k)
		}
		documented[k] = true
	}
	routes := map[string]bool{}
	for _, k := range routesOf(New(Deps{}).Handler()) {
		routes[k] = true
		if !documented[k] {
			t.Errorf("route without an entry in reference.go: %s", k)
		}
	}
	for k := range documented {
		if !routes[k] {
			t.Errorf("reference.go documents a route that does not exist: %s", k)
		}
	}
}

func TestReferenceMarkdown(t *testing.T) {
	md := referenceMarkdown(reference)
	if !strings.Contains(md, "## Resources") || !strings.Contains(md, "`/workspaces/{ws}/infra/{kind}`") {
		t.Fatal("markdown should group routes and list paths")
	}
}

// TestReferenceCoversEntryPoints does the same for the routes outside
// /api/v1 (the sign-in of MCP, webhooks).
func TestReferenceCoversEntryPoints(t *testing.T) {
	documented := map[string]bool{}
	for _, e := range entryPoints {
		documented[e.Path] = true
	}
	seen := map[string]bool{}
	_ = chi.Walk(New(Deps{}).Handler().(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/v1/") || route == "/api/v1" {
			return nil
		}
		seen[route] = true
		if !documented[route] {
			t.Errorf("route outside /api/v1 without an entry in entryPoints: %s %s", method, route)
		}
		return nil
	})
	for p := range documented {
		if !seen[p] {
			t.Errorf("entryPoints documents a route that does not exist: %s", p)
		}
	}
}

// routesOf lists the method and path (relative to /api/v1) of every API route.
func routesOf(h http.Handler) []string {
	var out []string
	routes, ok := h.(chi.Routes)
	if !ok {
		return nil
	}
	_ = chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if p, ok := strings.CutPrefix(route, "/api/v1"); ok && method != "HEAD" && method != "OPTIONS" && method != "CONNECT" && method != "TRACE" {
			if p = strings.TrimSuffix(p, "/"); p == "" {
				p = "/"
			}
			// The MCP addresses take POST only, and say so (405) themselves.
			if (p == "/mcp" || strings.HasPrefix(p, "/mcp/")) && method != "POST" {
				return nil
			}
			out = append(out, method+" "+p)
		}
		return nil
	})
	return out
}
