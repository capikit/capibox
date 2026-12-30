package cli

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/capikit/capibox/internal/build"
	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/infra/resource"
)

// The guide is README.md and the pages of docs/: what people read to use
// capibox. What it says is checked here: every page is in the index, its links
// and pictures exist, its examples would be accepted, its commands and settings
// are there, and it reads as a guide and not as notes on the code. (The names on
// the screen are checked by the panel's tests: guideNames.test.ts.)

const (
	repository = "../.."
	readme     = "README.md"
)

// For those who change the code; every other page is for those who use it.
var codePages = []string{"docs/internals.md", "docs/development.md"}

// guidePages are the README and the pages of docs/, by their path.
func guidePages(t *testing.T) map[string]string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(repository, "docs", "*.md"))
	out := map[string]string{}
	for _, f := range append(files, filepath.Join(repository, readme)) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name, _ := filepath.Rel(repository, f)
		out[filepath.ToSlash(name)] = string(b)
	}
	return out
}

var (
	guideFence   = regexp.MustCompile("(?ms)^( *)```([^\n]*)\n(.*?)^ *```[ ]*$")
	guideCode    = regexp.MustCompile("`([^`\n]+)`")
	guideLink    = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]+)\)`)
	guideHeading = regexp.MustCompile(`(?m)^#{1,6} +(.+?)$`)
	guideEntry   = regexp.MustCompile(`(?m)^(\d+)\. \[([^\]]+)\]\(([^)]+)\): (.+)$`)
	guideSource  = regexp.MustCompile(`\binternal/|\.go\b|\bgoroutine|\bstruct\b`)
	otherNames   = `n8n|zapier|portainer|kubernetes|kubectl|kubelet|k8s|k3s|coolify|dokku|podman|containerd|traefik|caddy|slack|telegram|discord|claude|anthropic|openai|chatgpt|gemini|aws|azure|cloudflare|digitalocean|terraform|ansible`
	codeOthers   = regexp.MustCompile(`(?i)\b(?:` + otherNames + `)\b`)
	guideOthers  = regexp.MustCompile(`(?i)\b(?:` + otherNames + `|docker|compose|cursor)\b`)
	guideEmoji   = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]`)
)

// guideProse is a page without its blocks of code.
func guideProse(text string) string { return guideFence.ReplaceAllString(text, "") }

// The index in the README has every page, by its title, and no other.
func TestGuideIndex(t *testing.T) {
	pages := guidePages(t)
	_, index, ok := strings.Cut(pages[readme], "\n### The guides\n")
	if !ok {
		t.Fatal("README.md has no part called The guides")
	}
	index, _, _ = strings.Cut(index, "\n#") // the other languages have theirs: readme_test.go
	listed := map[string]bool{}
	for i, m := range guideEntry.FindAllStringSubmatch(index, -1) {
		n, title, page, about := m[1], m[2], m[3], m[4]
		if n != fmt.Sprint(i+1) {
			t.Errorf("%s is number %s of the index; it comes %d", page, n, i+1)
		}
		if listed[page] {
			t.Errorf("%s is in the index twice", page)
		}
		listed[page] = true
		first, _, _ := strings.Cut(pages[page], "\n")
		if first != "# "+title {
			t.Errorf("the index calls %s %q, and the page starts with %q", page, title, first)
		}
		if utf8.RuneCountInString(about) > 100 || !strings.HasSuffix(about, ".") {
			t.Errorf("%s: the index says in one short sentence what the page is for", page)
		}
	}
	for page := range pages {
		if page != readme && !listed[page] {
			t.Errorf("%s is not in the index of the README", page)
		}
	}
}

// guideAnchors are the anchors of a page's headings, as GitHub makes them.
func guideAnchors(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range guideHeading.FindAllStringSubmatch(guideProse(text), -1) {
		words := regexp.MustCompile(`[^\p{L}\p{N} _-]`).ReplaceAllString(strings.ToLower(m[1]), "")
		anchor := strings.ReplaceAll(words, " ", "-")
		for n, base := 1, anchor; out[anchor]; n++ {
			anchor = fmt.Sprintf("%s-%d", base, n)
		}
		out[anchor] = true
	}
	for _, m := range regexp.MustCompile(`<a name="([^"]+)"></a>`).FindAllStringSubmatch(text, -1) {
		out[m[1]] = true
	}
	return out
}

func TestGuideLinks(t *testing.T) {
	pages := guidePages(t)
	shown := map[string]bool{}
	for name, text := range pages {
		for _, m := range guideLink.FindAllStringSubmatch(guideProse(text), -1) {
			words, to := strings.TrimSpace(m[2]), m[3]
			if strings.HasPrefix(to, "https://") {
				continue
			}
			file, anchor, _ := strings.Cut(to, "#")
			target := name
			if file != "" {
				target = path.Join(path.Dir(name), file)
			}
			if m[1] == "!" {
				shown[target] = true
				if len(words) < 20 {
					t.Errorf("%s: say in words what the picture %s shows", name, to)
				}
			}
			if _, err := os.Stat(filepath.Join(repository, target)); err != nil {
				t.Errorf("%s: the link %s leads to nothing", name, to)
			} else if anchor != "" && !guideAnchors(pages[target])[anchor] {
				t.Errorf("%s: %s has no heading #%s", name, target, anchor)
			}
		}
	}
	for _, m := range regexp.MustCompile(`<img src="([^"]+)"`).FindAllStringSubmatch(pages[readme], -1) {
		shown[m[1]] = true
	}
	files, _ := os.ReadDir(filepath.Join(repository, "docs", "images"))
	for _, f := range files {
		if !shown["docs/images/"+f.Name()] {
			t.Errorf("no page shows docs/images/%s", f.Name())
		}
	}
}

// eachSource goes through the files that people write in the repository, by
// their path in it; the pages of docs/ are for guidePages.
func eachSource(t *testing.T, visit func(name, text string)) {
	t.Helper()
	skip := []string{".git", ".claude", "docs", "node_modules", ".svelte-kit", "build", "dist", "test-results", "playwright-report"}
	err := filepath.WalkDir(repository, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if slices.Contains(skip, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains([]string{".go", ".md", ".ts", ".js", ".mjs", ".svelte", ".html", ".yml", ".yaml", ".sh", ""}, filepath.Ext(p)) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || !utf8.Valid(b) {
			return err
		}
		name, _ := filepath.Rel(repository, p)
		visit(filepath.ToSlash(name), string(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// What the rest of the repository says about a page of docs/ is true too: the
// page is there, and so is its heading.
func TestLinksToTheGuide(t *testing.T) {
	pages := guidePages(t)
	named := regexp.MustCompile(`(\S*?)\b(docs/[\w./-]*\w(?:#[\w-]+)?)`)
	seen := 0
	eachSource(t, func(name, text string) {
		if name == readme || strings.HasSuffix(name, "_test.go") {
			return
		}
		for i, line := range strings.Split(text, "\n") {
			for _, m := range named.FindAllStringSubmatch(line, -1) {
				if strings.Contains(m[1], "://") && !strings.Contains(m[1], "capikit/capibox/") {
					continue // the docs of somebody else
				}
				seen++
				file, anchor, _ := strings.Cut(m[2], "#")
				if _, err := os.Stat(filepath.Join(repository, file)); err != nil {
					t.Errorf("%s:%d: there is no %s", name, i+1, file)
				} else if anchor != "" && !guideAnchors(pages[file])[anchor] {
					t.Errorf("%s:%d: %s has no heading #%s", name, i+1, file, anchor)
				}
			}
		}
	})
	if seen == 0 {
		t.Error("nothing names a page of docs/: is the search broken?")
	}
}

// The code says an idea by itself, not by the product that has it too. Only
// this file has the names, to look for them, and the name of an image may have
// its maker's (maker/image).
func TestCodeNamesNoOtherProduct(t *testing.T) {
	seen := 0
	eachSource(t, func(name, text string) {
		if !strings.HasPrefix(name, "internal/") || name == "internal/cli/guide_test.go" {
			return
		}
		seen++
		for i, line := range strings.Split(text, "\n") {
			for _, at := range codeOthers.FindAllStringIndex(line, -1) {
				if !strings.HasPrefix(line[at[1]:], "/") {
					t.Errorf("%s:%d: say it without the name %s", name, i+1, line[at[0]:at[1]])
				}
			}
		}
	})
	if seen == 0 {
		t.Error("no code was read: is the search broken?")
	}
}

// Every example can be used as it is: a YAML file is one that capibox apply,
// the settings or an image build takes, and a command is there with its flags.
func TestGuideExamples(t *testing.T) {
	kinds := map[string]bool{}
	for name, text := range guidePages(t) {
		for _, m := range guideFence.FindAllStringSubmatch(text, -1) {
			what, body := m[2], regexp.MustCompile(`(?m)^`+m[1]).ReplaceAllString(m[3], "")
			first, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
			var problems []string
			switch what {
			case "":
				problems = []string{"say what the block is after its ``` (yaml, bash, json, text…)"}
			case "yaml":
				problems = guideYAML(body, kinds)
			case "json":
				if !json.Valid([]byte(body)) {
					problems = []string{"this is not JSON"}
				}
			case "bash":
				for _, line := range strings.Split(strings.ReplaceAll(body, "\\\n", " "), "\n") {
					if problem := guideCommand(line); problem != "" {
						problems = append(problems, line+": "+problem)
					}
				}
			}
			for _, p := range problems {
				t.Errorf("%s: the block that starts with %q: %s", name, first, p)
			}
		}
		for _, m := range guideCode.FindAllStringSubmatch(guideProse(text), -1) {
			if problem := guideCommand(m[1]); problem != "" {
				t.Errorf("%s: `%s`: %s", name, m[1], problem)
			}
		}
	}
	for _, k := range resource.Kinds() {
		if !kinds[k.Name] {
			t.Errorf("no page has an example of a file with kind: %s", k.Name)
		}
	}
}

// guideYAML says what is wrong with an example of YAML: a file for capibox
// apply (its kinds are noted), a template, settings of the server, or a piece
// of one kind. A workflow of GitHub, which says where it goes in its first line,
// only has to be YAML.
func guideYAML(body string, kinds map[string]bool) (out []string) {
	var top map[string]any
	if err := yaml.NewDecoder(strings.NewReader(body)).Decode(&top); err != nil {
		return []string{err.Error()}
	}
	if strings.HasPrefix(body, "# .github/") {
		return nil
	}
	if _, ok := top["template"]; ok && top["title"] != nil {
		if _, err := resource.ParseTemplate([]byte(body)); err != nil {
			return []string{err.Error()}
		}
		return nil
	}
	if _, ok := top["kind"]; !ok {
		return guidePiece(body, top)
	}
	objs, err := resource.Decode([]byte(body))
	if err != nil {
		return []string{err.Error()}
	}
	for _, o := range objs {
		k := resource.KindOf(o.Kind)
		if k == nil {
			out = append(out, "no kind "+o.Kind)
			continue
		}
		kinds[k.Name] = true
		valid := resource.ValidName
		switch {
		case k.ImageNames:
			valid = resource.ValidImageName
		case k.DomainNames:
			valid = resource.ValidDomainName
		}
		for _, err := range []error{valid(o.Name), resource.ValidLabels(o.Labels), resource.DecodeSpec(o, k.NewSpec())} {
			if err != nil {
				out = append(out, o.Ref()+": "+err.Error())
			}
		}
		for _, f := range k.Fields {
			// A template fills in the image and the rest.
			if f.Required && o.Spec[f.Name] == nil && o.Spec["template"] == nil {
				out = append(out, o.Ref()+": lacks "+f.Name)
			}
		}
		if recipe, ok := o.Spec["recipe"].(string); ok {
			if _, _, err := build.ParseRecipe([]byte(recipe)); err != nil {
				out = append(out, o.Ref()+": "+err.Error())
			}
		}
	}
	return out
}

// guidePiece checks YAML with no kind: settings of the server, a recipe, or
// some fields of one kind.
func guidePiece(body string, top map[string]any) (out []string) {
	settings := config.Validate([]byte(body))
	if len(settings) == 0 {
		return nil
	}
	if _, _, err := build.ParseRecipe([]byte(body)); err == nil {
		return nil
	}
	for _, k := range resource.Kinds() {
		if resource.DecodeSpec(resource.Object{Kind: k.Name, Spec: top}, k.NewSpec()) == nil {
			return nil
		}
	}
	for _, p := range settings {
		out = append(out, "neither fields of one kind nor settings: "+p.String())
	}
	return out
}

// shellWords cuts a line as a shell does: quotes hold words together, and |,
// &&, ;, > and $( end a command.
func shellWords(line string) (commands [][]string) {
	var words []string
	var word strings.Builder
	quote, in := rune(0), false
	end := func() {
		if in {
			words = append(words, word.String())
		}
		word.Reset()
		in = false
	}
	next := func() {
		end()
		if len(words) > 0 {
			commands = append(commands, words)
		}
		words = nil
	}
	for i, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == '#' && !in && (i == 0 || line[i-1] == ' '):
			next()
			return commands
		case strings.ContainsRune("|&;<>()", r):
			next()
		case r == ' ':
			end()
		default:
			word.WriteRune(r)
			in = true
		}
	}
	next()
	return commands
}

// guideCommand says what is wrong with a line that calls capibox: no such
// command, a flag it does not have, or too few or too many words after it.
func guideCommand(line string) string {
	for _, words := range shellWords(line) {
		for len(words) > 0 && (words[0] == "sudo" || regexp.MustCompile(`^[A-Z_]+=`).MatchString(words[0])) {
			words = words[1:]
		}
		if len(words) < 2 || path.Base(words[0]) != "capibox" {
			continue
		}
		root := newRoot()
		root.InitDefaultHelpCmd()
		root.InitDefaultCompletionCmd()
		found, rest, err := root.Find(words[1:])
		if err != nil {
			return err.Error()
		}
		if found == root && !strings.HasPrefix(words[1], "-") {
			return "no such command"
		}
		found.InitDefaultHelpFlag()
		if err := found.ParseFlags(rest); err != nil {
			return err.Error()
		}
		// `capibox container create` in a sentence is the name of a command; with
		// something after it, it is a whole one.
		if args := found.Flags().Args(); len(args) > 0 || strings.Contains(line, " -") {
			if help, _ := found.Flags().GetBool("help"); help {
				continue
			}
			if found.HasAvailableSubCommands() && !found.Runnable() {
				return "no command " + strings.Join(args, " ") + " in " + found.CommandPath()
			}
			if err := found.ValidateArgs(args); err != nil {
				return err.Error()
			}
		}
	}
	return ""
}

func TestGuideCommand(t *testing.T) {
	for line, want := range map[string]string{
		"capibox container list": "",
		"capibox container create site --image nginx:1.27-alpine --port 80": "",
		"sudo capibox local restart --now":                                  "",
		"CAPIBOX_TOKEN=x ~/.capibox/bin/capibox status":                     "",
		"source <(capibox completion zsh)":                                  "",
		"capibox run alpine:3 -- sh -c 'echo --x | wc'":                     "",
		"capibox export container | capibox apply -f -":                     "",
		"ls -l | capibox container shwo site":                               "shwo",
		"capibox workflow list":                                             "workflow",
		"capibox container show site --imagem x":                            "--imagem",
		"capibox events --limit many":                                       "many",
		"capibox domain show":                                               "",
		"capibox domain show a.example.com b.example.com":                   "words",
	} {
		if got := guideCommand(line); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

// The settings and variables a page names exist, under that name.
func TestGuideSettings(t *testing.T) {
	sections, variables := map[string]bool{}, map[string]bool{}
	for _, k := range config.Keys {
		if section, _, ok := strings.Cut(k.Name, "."); ok {
			sections[section] = true
		}
		variables[config.EnvName(k.Name)] = true
	}
	for _, v := range []string{"CONFIG", "CTL_CONFIG", "MASTER_KEY", "NEW_MASTER_KEY", "NEW_MASTER_KEY_FILE", "NEW_PASSWORD", "SERVER", "TEST_REQUIRE", "TOKEN", "WORKSPACE"} {
		variables["CAPIBOX_"+v] = true
	}
	dotted, variable := regexp.MustCompile(`^([a-z]+)\.[a-z_]+$`), regexp.MustCompile(`\bCAPIBOX_[A-Z_]+[A-Z]\b`)
	for name, text := range guidePages(t) {
		for _, m := range guideCode.FindAllStringSubmatch(guideProse(text), -1) {
			if s := dotted.FindStringSubmatch(m[1]); s != nil && sections[s[1]] {
				if _, ok := config.KeyByName(m[1]); !ok {
					t.Errorf("%s: there is no setting %s", name, m[1])
				}
			}
		}
		for _, v := range variable.FindAllString(text, -1) {
			if !variables[v] {
				t.Errorf("%s: there is no variable %s", name, v)
			}
		}
	}
	page := guidePages(t)["docs/settings.md"]
	for _, m := range regexp.MustCompile("(?m)^\\| `([^`]+)`").FindAllStringSubmatch(page, -1) {
		if _, ok := config.KeyByName(m[1]); !ok && !variables[m[1]] {
			t.Errorf("docs/settings.md: there is no setting %s", m[1])
		}
	}
}

// The pages are read by people who are doing something: a line that says what
// the page is for, short paragraphs under headings, nothing about the code nor
// about other products.
func TestGuideReads(t *testing.T) {
	pages := guidePages(t)
	total := 0
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		text := pages[name]
		lines, most := strings.Count(text, "\n"), 250
		if slices.Contains(codePages, name) {
			most = 400
		}
		if name == readme {
			most = 700 // the same thing in three languages
		}
		if name != readme {
			total += lines
		}
		if lines > most {
			t.Errorf("%s: %d lines (%d at most: split it, or leave out what few need)", name, lines, most)
		}
		prose := guideProse(text)
		opening := strings.SplitN(strings.TrimSpace(prose), "\n", 4)
		if name == readme {
			opening = strings.SplitN(prose[strings.Index(prose, "# capibox\n"):], "\n", 4) // after the mascot
		}
		if len(opening) < 4 || opening[1] != "" || opening[2] == "" || strings.ContainsAny(opening[2][:1], "#>-|!1") {
			t.Errorf("%s: after the title comes a line that says what the page is for", name)
		}
		if strings.Count(prose, "\n# ") > 0 && name != readme {
			t.Errorf("%s: only the title is a #", name)
		}
		for _, par := range strings.Split(prose, "\n\n") {
			par = regexp.MustCompile(`(?m)^\[!\[.*$`).ReplaceAllString(par, "") // the marks under the title
			if n := utf8.RuneCountInString(par); n > 520 && !regexp.MustCompile(`^\s*(?:\||-|\d+\.) ?`).MatchString(par) {
				t.Errorf("%s: a paragraph of %d characters (520 at most): %.60s…", name, n, strings.TrimSpace(par))
			}
		}
		for _, item := range regexp.MustCompile(`(?m)^\s*(?:-|\d+\.) .+$`).FindAllString(prose, -1) {
			if n := utf8.RuneCountInString(item); n > 420 {
				t.Errorf("%s: an item of %d characters (420 at most): %.60s…", name, n, strings.TrimSpace(item))
			}
		}
		if w := guideSource.FindString(prose); w != "" && !slices.Contains(codePages, name) {
			t.Errorf("%s: %q: the page is for people who use capibox, and this is about its code", name, w)
		}
		if w := guideOthers.FindString(prose); w != "" {
			t.Errorf("%s: %q: say what it does, without the names of other products", name, w)
		}
		if w := guideEmoji.FindString(text); w != "" {
			t.Errorf("%s: no emoji (%s)", name, w)
		}
	}
	if total > 2500 {
		t.Errorf("docs/ has %d lines; 2500 at most", total)
	}
}
