package ctl

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/capikit/capibox/internal/domain"
)

// actionLine is an action's answer in one line, "" when it has more to say.
func actionLine(action string, out any) string {
	m, _ := out.(map[string]any)
	if what := map[string]string{"start": "turned on", "stop": "turned off"}[action]; what != "" && m["dryRun"] != true && m["name"] != nil {
		if m["action"] == "unchanged" {
			what = "already " + what
		}
		return fmt.Sprintf("%v/%v %s", m["kind"], m["name"], what)
	}
	if msg, ok := m["message"].(string); ok && len(m) == 1 {
		return msg
	}
	return ""
}

// printAction shows an action's answer: plain text for output and messages, a
// table for what is a list, YAML for the rest.
func printAction(action string, out any, output string) error {
	if output == "" {
		switch action {
		case "why":
			return shown(out, func(w whyAnswer) { fmt.Print(w.text()) })
		case "events":
			return shown(out, printEvents)
		case "runs":
			return shown(out, printRuns)
		case "revisions":
			return shown(out, printVersions)
		case "files":
			return shown(out, printFiles)
		}
		if m, ok := out.(map[string]any); ok {
			if text, ok := m["output"].(string); ok && len(m) <= 3 {
				fmt.Print(text)
				if text != "" && !strings.HasSuffix(text, "\n") {
					fmt.Println()
				}
				return nil
			}
			if line := actionLine(action, out); line != "" {
				fmt.Println(line)
				return nil
			}
			if body, ok := m["body"].(string); ok && (action == "request" || action == "check") {
				if u, ok := m["url"].(string); ok {
					fmt.Printf("GET %s\n", u)
				}
				if n, ok := m["note"].(string); ok && n != "" {
					fmt.Println(n)
				}
				fmt.Printf("HTTP %v\n", m["status"])
				fmt.Println(body)
				return nil
			}
			if content, ok := m["content"].(string); ok && action == "read" {
				fmt.Print(content)
				return nil
			}
		}
		if list, ok := out.([]any); ok && (action == "logs" || action == "visits" || action == "usage") && accessShaped(list) {
			printAccess(action, list)
			return nil
		}
		if list, ok := out.([]any); ok && action == "templates" {
			printTemplates(list)
			return nil
		}
		output = "yaml"
	}
	return render(output, out, nil)
}

// shown reads an action's answer as what it is, and prints it.
func shown[T any](answer any, print func(T)) error {
	var v T
	b, err := json.Marshal(answer)
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		return fmt.Errorf("unexpected answer from the server: %w", err)
	}
	print(v)
	return nil
}

// printRuns shows the runs of a job, the last one first.
func printRuns(list []domain.JobRun) {
	if len(list) == 0 {
		fmt.Println("it has not run yet")
		return
	}
	t := newTable()
	t.head("RUN", "STATE", "EXIT", "STARTED", "TOOK", "BY", "NOTE")
	for _, r := range list {
		exit, took, note := "-", "-", r.Error
		if r.FinishedAt != nil {
			took = lasted(r.FinishedAt.Sub(r.StartedAt))
			if r.ExitCode >= 0 {
				exit = strconv.Itoa(r.ExitCode)
			}
		}
		if r.Attempts > 1 {
			note = strings.TrimSuffix(fmt.Sprintf("try %d of %d: %s", r.Attempt, r.Attempts, note), ": ")
		}
		t.row(r.ID, r.Status, exit, ago(r.StartedAt), took, r.Trigger, dash(note))
	}
	t.flush()
}

// version is what a container was at some moment, as the action "revisions"
// lists them.
type version struct {
	Number       int       `json:"number"`
	Current      bool      `json:"current"`
	State        string    `json:"state"`
	CreatedAt    time.Time `json:"createdAt"`
	By           string    `json:"by"`
	Changes      []string  `json:"changes"`
	RestoredFrom int       `json:"restoredFrom"`
	Reason       string    `json:"reason"`
}

// printVersions shows the versions of a container, the last one first, with *
// on the one it is.
func printVersions(list []version) {
	t := newTable()
	t.head("", "VERSION", "STATE", "MADE", "BY", "WHAT CHANGED")
	for _, v := range list {
		what := strings.Join(v.Changes, ", ")
		if v.RestoredFrom > 0 {
			what = fmt.Sprintf("back to version %d", v.RestoredFrom)
		}
		if v.Reason != "" && !slices.Contains(v.Changes, v.Reason) {
			what = strings.TrimPrefix(what+": "+v.Reason, ": ")
		}
		t.row(map[bool]string{true: "*"}[v.Current], strconv.Itoa(v.Number), v.State, ago(v.CreatedAt), dash(v.By), dash(what))
	}
	t.flush()
}

// fileEntry is a file or a folder of a volume.
type fileEntry struct {
	Name    string    `json:"name"`
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// printFiles shows what is in a folder of a volume.
func printFiles(list []fileEntry) {
	if len(list) == 0 {
		fmt.Println("nothing in it")
		return
	}
	t := newTable()
	t.head("NAME", "SIZE", "CHANGED")
	for _, f := range list {
		name, size := f.Name, sizeText(f.Size)
		if f.Dir {
			name, size = f.Name+"/", "-"
		}
		t.row(name, size, ago(f.ModTime))
	}
	t.flush()
}

// printTemplates shows the ready structures: what each is, and what it asks
// for.
func printTemplates(list []any) {
	if len(list) == 0 {
		fmt.Println("this server has no templates: their list was not downloaded yet, or is turned off")
		return
	}
	t := newTable()
	t.head("TEMPLATE", "WHAT IT IS", "ASKS FOR")
	for _, x := range list {
		m, _ := x.(map[string]any)
		with, _ := m["with"].(map[string]any)
		var asks []string
		for _, name := range slices.Sorted(maps.Keys(with)) {
			ask, _ := with[name].(map[string]any)
			asks = append(asks, fmt.Sprintf("--with %s=NAME: %v", name, ask["help"]))
		}
		t.row(fmt.Sprint(m["template"]), fmt.Sprint(m["help"]), dash(strings.Join(asks, "; ")))
	}
	t.flush()
	fmt.Println("\nUse one with: capibox container create NAME --template TEMPLATE (--dry-run shows what it would write)")
}

// accessShaped reports whether a list is an access log or the usage of the domains.
func accessShaped(list []any) bool {
	if len(list) == 0 {
		return true
	}
	m, ok := list[0].(map[string]any)
	if !ok {
		return false
	}
	_, req := m["requests"]
	_, status := m["status"]
	_, path := m["path"]
	return req || (status && path)
}

// printAccess shows the requests that came in one per line, the way a web server
// logs them, or each domain's usage as a table.
func printAccess(action string, list []any) {
	if len(list) == 0 {
		if action == "usage" {
			fmt.Println("no requests in that time")
		} else {
			fmt.Println("nobody yet")
		}
		return
	}
	num := func(v any) int64 {
		f, _ := v.(float64)
		return int64(f)
	}
	str := func(v any) string { s, _ := v.(string); return s }
	if action == "usage" {
		t := newTable()
		t.head("DOMAIN", "REQUESTS", "5XX", "4XX", "SENT", "AVG", "MAX", "LAST")
		for _, x := range list {
			m, _ := x.(map[string]any)
			t.row(str(m["route"]), fmt.Sprint(num(m["requests"])), fmt.Sprint(num(m["errors"])), fmt.Sprint(num(m["clientErrors"])),
				sizeText(num(m["bytes"])), fmt.Sprintf("%dms", num(m["avgMs"])), fmt.Sprintf("%dms", num(m["maxMs"])), shortTime(str(m["last"])))
		}
		t.flush()
		return
	}
	for _, x := range list {
		m, _ := x.(map[string]any)
		line := fmt.Sprintf("%s %s %s %s%s %d %s %dms", shortTime(str(m["at"])), str(m["ip"]), str(m["method"]), str(m["host"]), str(m["path"]),
			num(m["status"]), strings.ReplaceAll(sizeText(num(m["bytes"])), " ", ""), num(m["durationMs"]))
		if s := str(m["service"]); s != "" {
			line += " → " + s
		}
		fmt.Println(line)
	}
}

// shortTime is an RFC 3339 time in this machine's zone, to the second.
func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04:05")
}
