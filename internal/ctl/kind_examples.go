package ctl

import (
	"strings"

	"github.com/capikit/capibox/internal/infra/resource"
)

// sample is how the commands of a kind are written in the examples of their
// help. A test holds every example to the commands and flags there are.
type sample struct {
	name string // one of the kind
	set  string // what follows --set: a field of the kind, with a path when it has any
	// What follows the verb, one example each.
	create, edit []string
	actions      map[string][]string
}

var samples = map[string]sample{
	"container": {
		name: "api", set: "health.readiness.path=/ready",
		create: []string{
			"site --image nginx:1.27-alpine --port 80",
			"api --image ghcr.io/me/api:1.2 --port 8080 --copies 3",
			"db --image postgres:17 --port 5432 --env POSTGRES_PASSWORD=secret:db/password --volumes /var/lib/postgresql/data",
			"shop-db --template postgres",
			"api -f api.yaml",
		},
		edit: []string{"api --copies 5", "api --image ghcr.io/me/api:1.3", "api --env LOG_LEVEL=debug", "api   # in your editor"},
		actions: map[string][]string{
			"restart":   {"api", "api worker"},
			"stop":      {"api", "api worker"},
			"start":     {"api", "api worker"},
			"pause":     {"api", "api --copy api-1a2b"},
			"resume":    {"api", "api --copy api-1a2b"},
			"signal":    {"api --signal HUP"},
			"request":   {"api --path /health", `api --method POST --path /orders --body '{"item": "coffee"}'`},
			"templates": {""},
			"visits":    {"db --since 1h"},
			"rollback":  {"api", "api --revision 3"},
			"wait":      {"api", "api --timeout-sec 60"},
		},
	},
	"service": {
		name: "web", set: "match.app=web",
		create:  []string{"web --match app=web --ports 80"},
		edit:    []string{"web --match app=web --match tier=front"},
		actions: map[string][]string{"request": {"web --path /health"}},
	},
	"domain": {
		name: "shop.example.com", set: "to=shop",
		create: []string{
			"shop.example.com --to site",
			"example.com --to /=site --to /api=api",
			`api.example.com --to '{"api": 90, "api-next": 10}'`,
			"admin.example.com --to admin --allow office",
			"www.example.com --redirect example.com",
		},
		edit: []string{"shop.example.com --to shop", "shop.example.com --allow office"},
		actions: map[string][]string{
			"check": {"shop.example.com", "shop.example.com --path /orders"},
			"logs":  {"shop.example.com --since 1h --status 5xx"},
			"usage": {"", "--since 7d"},
		},
	},
	"job": {
		name: "backup", set: "env.REGION=south",
		create: []string{"backup --image alpine:3 --command sh,-c,'tar czf /backup/data.tgz /data' --volumes data:/data,backup:/backup --schedule '0 3 * * *'"},
		edit:   []string{"backup --schedule '30 2 * * *'", "backup --paused"},
		actions: map[string][]string{
			"run":  {"backup", "backup --env REGION=north"},
			"wait": {"backup", "backup --run 01h2x --timeout-sec 3600"},
			"stop": {"backup", "backup --run 01h2x"},
		},
	},
	"volume": {
		name: "pgdata", set: "sizeMb=2048",
		create: []string{"pgdata --size-mb 2048"},
		edit:   []string{"pgdata --size-mb 4096"},
	},
	"secret": {
		name: "db", set: "data.PASSWORD=...",
		create: []string{"db --data user=app --generate password", `mail --data password="$(cat mail-password.txt)"`},
		edit:   []string{"db --data user=shop"},
	},
	"config": {
		name: "nginx", set: "data.LANG=en",
		create: []string{`nginx --data nginx.conf="$(cat nginx.conf)"`},
		edit:   []string{`nginx --data nginx.conf="$(cat nginx.conf)"`},
	},
	"network": {name: "backend", create: []string{"backend"}},
	"addresses": {
		name: "office", set: "refreshMin=30",
		create: []string{"office --cidrs 203.0.113.7 --hostnames home.example.org"},
		edit:   []string{"office --cidrs 203.0.113.7,203.0.113.64/28"},
	},
	"firewall": {
		name: "staff", set: "mode=observe",
		create: []string{"staff --domains admin.example.com --allow office --mode observe"},
		edit:   []string{"staff --mode enforce"},
	},
	"image": {
		name: "nginx:1.27-alpine", set: "registry=ghcr",
		create:  []string{"nginx:1.27-alpine", "ghcr.io/me/api:1.2 --registry ghcr"},
		actions: map[string][]string{"tag": {"local/api:latest --as local/api:stable"}, "prune": {"", "--all"}},
	},
	"registry": {
		name: "ghcr", set: "username=deploy",
		create: []string{"ghcr --server ghcr.io --username me   # asks for the password", "ghcr --server ghcr.io --username me --password-stdin < token.txt"},
		edit:   []string{"ghcr --username deploy   # asks for the password", "ghcr --password-stdin < token.txt"},
	},
	"build": {
		name: "api", set: "args.VERSION=2",
		create: []string{`api --dockerfile "$(cat Dockerfile)"`},
		edit:   []string{"api --args VERSION=2"},
	},
}

// exampleOf writes the examples of a verb of a kind; with none of its own, the
// verb and a name.
func exampleOf(k resource.Kind, verb string, lines []string) string {
	if len(lines) == 0 {
		lines = []string{samples[k.Name].name}
	}
	var out []string
	for _, l := range lines {
		out = append(out, strings.TrimRight("  "+resource.Command(k.Name)+" "+verb+" "+l, " "))
	}
	return strings.Join(out, "\n")
}
