package ctl

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/infra/resource"
)

// tab is what the shell is told when Tab is pressed at the end of a line: the
// words to offer, and then the number that says how to go on: 4 is no files,
// 2 no space after the word, 0 files when no word fits.
func tab(t *testing.T, line ...string) string {
	t.Helper()
	out, _, err := run(t, append([]string{"__complete"}, line...)...)
	if err != nil {
		t.Errorf("Tab after %v: %v", line, err)
	}
	return strings.Join(strings.Fields(out), " ")
}

// Every verb that takes the name of something offers the names there are.
func TestTabOffersNames(t *testing.T) {
	const two = `[{"name":"first"},{"name":"second"}]`
	answers := map[string]string{"GET ws/projects": two, "GET ws/containers": two, "GET /workspaces": `[{"id":"` + testWorkspace + `","name":"first"},{"id":"w2","name":"second"}]`}
	groups := map[string]bool{"running": true, "workspace": true, "workspace project": true, "volume file": true}
	for _, kind := range resource.KindNames() {
		answers["GET ws/infra/"+kind], groups[kind] = two, true
	}
	play(t, answers)
	seen := 0
	var walk func(path []string, c *cobra.Command)
	walk = func(path []string, c *cobra.Command) {
		for _, sub := range c.Commands() {
			at := append(path[:len(path):len(path)], sub.Name())
			walk(at, sub)
			takes := strings.Fields(sub.Use + " -")[1]
			if !groups[strings.Join(path, " ")] || !strings.Contains(takes, "NAME") && takes != "VOLUME" {
				continue
			}
			seen++
			want, next := "first second :4", ":4"
			if sub.Name() == "create" && path[0] != "image" {
				want = ":4" // a new name
			}
			if strings.HasSuffix(takes, "...") {
				next = "second :4"
			}
			if got := tab(t, append(at, "")...); got != want {
				t.Errorf("%v: %q, want %q", at, got, want)
			}
			if got := tab(t, append(at, "first", "")...); got != next {
				t.Errorf("%v first: %q, want %q", at, got, next)
			}
		}
	}
	root := &cobra.Command{Use: "capibox"}
	root.AddCommand(Commands(nil)...)
	walk(nil, root)
	if seen < 80 {
		t.Errorf("only %d verbs take a name", seen)
	}

	for _, c := range []struct{ line, want string }{
		{"container logs se", "second :4"},
		{"container logs third", ":4"},
		{"container ls --project fi", "first :4"},
		{"container edit first --project ", "first second :4"},
		{"export container ", "first second :4"},
		{"export domains s", "second :4"},
		{"export container first ", ":4"},
		{"export nothing ", ":4"},
		// A copy has a side here, which the shell completes.
		{"container cp ", "first: second: :2"},
		{"container cp f", "first: :2"},
		{"container cp ./f", ":0"},
		{"container cp first:/etc/hosts ", ":0"},
		{"container cp first:/etc", ":4"},
		{"container cp notes.txt s", "second: :2"},
		{"container cp notes.txt first: ", ":4"},
		{"volume cp notes.txt ", "first: second: :2"},
	} {
		if got := tab(t, strings.Split(c.line, " ")...); got != c.want {
			t.Errorf("Tab after %q: %q, want %q", c.line, got, c.want)
		}
	}
}

// Without an answer Tab offers nothing, soon and without a word: no server,
// one that refuses the login, one that takes too long.
func TestTabWithoutAnAnswer(t *testing.T) {
	old := tabWait
	tabWait = 100 * time.Millisecond
	t.Cleanup(func() { tabWait = old })
	quietly := func(why string) {
		t.Helper()
		start := time.Now()
		for line, want := range map[string]string{"container logs ": ":4", "workspace show ": ":4", "container cp ": ":2", "export container ": ":4"} {
			if got := tab(t, strings.Split(line, " ")...); got != want {
				t.Errorf("%s, after %q: %q, want %q", why, line, got, want)
			}
		}
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: it took %s", why, took)
		}
	}
	scratch(t)
	quietly("no server")
	refused := covServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	quietly("a login that is over")
	refused.Close()
	quietly("a server that is off")
	covServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	quietly("a server that does not answer")
}
