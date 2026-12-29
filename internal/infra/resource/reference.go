package resource

import (
	"fmt"
	"strings"
)

// Reference is how a file of resources is written, made from the catalog: what
// `capibox explain` and the MCP explain tool show.
func Reference() string {
	var b strings.Builder
	b.WriteString(`FILES

Every resource is a small YAML document: kind, name, an optional project and
labels, then its fields. Several resources go in one file separated by ---.

  kind: container
  name: api
  image: ghcr.io/me/api:1.2
  port: 8080
  copies: 2
  env:
    LOG_LEVEL: info
    DB_PASSWORD: {secret: db, key: password}
  volumes: [/var/lib/app]        # a volume of its own, or name:/path[:ro]
  ---
  kind: domain
  name: api.example.com
  to: api

  capibox apply -f api.yaml    create or update (fields left out keep their value)
  capibox diff -f api.yaml     what apply would change, changing nothing
  capibox export               everything, as one file (secrets without values)

The same verbs work for every kind: capibox KIND list|show|create|edit|delete.
Changing the copies or the image is changing that field (capibox container
edit api --copies 3); there is no other command for it, so apply never undoes
an edit. Other containers reach one at NAME:PORT; a domain leads people to
one from outside, and publish: 30432:5432 opens a port of the server for
programs that are not a browser. Secrets, configs, networks and volumes given
by name are created first: using one that does not exist is an error. A file
with metadata.name and spec: is read too.
`)
	for _, k := range Kinds() {
		b.WriteString("\n" + KindReference(k))
	}
	return b.String()
}

// Verbs are what can be done with the resources of a kind.
func (k Kind) Verbs() []string {
	verbs := []string{"list", "show"}
	for _, v := range []struct {
		ok   bool
		name string
	}{{k.Create, "create"}, {k.Edit, "edit"}, {k.Delete, "delete"}} {
		if v.ok {
			verbs = append(verbs, v.name)
		}
	}
	return verbs
}

// KindReference is the reference of one kind: what it is for, its verbs,
// fields and actions.
func KindReference(k Kind) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (kind: %s)\n  %s\n", strings.ToUpper(k.Title), k.Name, k.Help)
	fmt.Fprintf(&b, "  verbs: %s\n", strings.Join(k.Verbs(), ", "))
	for _, f := range k.Fields {
		fmt.Fprintf(&b, "  %-15s %s%s\n", f.Name+":", fieldType(f), " "+f.Help)
		for _, key := range f.Keys {
			fmt.Fprintf(&b, "    %-13s %s%s\n", key.Name+":", fieldType(key), " "+key.Help)
		}
	}
	if len(k.Actions) > 0 {
		b.WriteString("  actions:\n")
	}
	for _, a := range k.Actions {
		of := ""
		if a.Scope == ScopeKind {
			of = " (of all of them: without a name)"
		}
		fmt.Fprintf(&b, "    %-13s %s%s\n", a.Name, a.Help, of)
		for _, f := range a.Args {
			fmt.Fprintf(&b, "      %-11s %s %s\n", f.Name+":", fieldType(f), f.Help)
		}
	}
	return b.String()
}

// fieldType is how the reference names a field's type.
func fieldType(f Field) string {
	t := f.Type
	if len(f.Enum) > 0 {
		t = strings.Join(f.Enum, "|")
	}
	if f.Required {
		t += ", required"
	}
	return "(" + t + ")"
}
