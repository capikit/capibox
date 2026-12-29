package infra

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/infra/workload"
)

// Templates (template: postgres) fill in what a new container left out:
// its image, port, folders to keep and variables, with a password made for
// it when the template wants one. What they write is stored in the
// container, so nothing about it depends on the template afterwards.

// TemplateFiles answers the templates this server has: each file by its name.
type TemplateFiles func() map[string]string

// TemplateList reads the templates, in the order of their titles.
func (m *Manager) TemplateList() []resource.Template {
	out := []resource.Template{}
	if m.Templates == nil {
		return out
	}
	for _, file := range m.Templates() {
		// One written for a newer version is not offered.
		if t, err := resource.ParseTemplate([]byte(file)); err == nil {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b resource.Template) int { return strings.Compare(a.Title, b.Title) })
	return out
}

func (m *Manager) template(name string) (resource.Template, error) {
	var have []string
	for _, t := range m.TemplateList() {
		if t.Name == name {
			return t, nil
		}
		have = append(have, t.Name)
	}
	if len(have) == 0 {
		return resource.Template{}, domain.Invalid("template", "this server has no templates: they come in a list (templates.source) that was not downloaded yet or is turned off")
	}
	return resource.Template{}, domain.Invalid("template", fmt.Sprintf("there is no template %q; use one of %s", name, strings.Join(have, ", ")))
}

// fill writes in next what its template says, when the container is made or
// what it was given (with) changes. cur is the container as it is, nil for a
// new one. The context it answers lets the container read the secret made
// for it.
func (m *Manager) fill(ctx context.Context, ws string, next *resource.Object, cur *resource.Object, opt Opts) (context.Context, error) {
	if next.Kind != "container" {
		return ctx, nil
	}
	name, _ := next.Spec["template"].(string)
	name = strings.TrimSpace(name)
	with, err := withOf(next.Spec["with"])
	if err != nil {
		return ctx, err
	}
	if name == "" {
		if len(with) > 0 {
			return ctx, domain.Invalid("with", "it answers what a template asks for: write the template too")
		}
		delete(next.Spec, "template")
		delete(next.Spec, "with")
		return ctx, nil
	}
	if cur != nil {
		had, _ := cur.Spec["template"].(string)
		if had != name {
			return ctx, domain.Invalid("template", fmt.Sprintf("container %q exists: a template fills in the fields of a new one; change its fields, or make another", next.Name))
		}
		if was, _ := withOf(cur.Spec["with"]); maps.Equal(was, with) {
			return ctx, nil
		}
	}
	t, err := m.template(name)
	if err != nil {
		return ctx, err
	}
	given := map[string]resource.Reached{}
	for ask, who := range with {
		if given[ask], err = m.reached(ctx, ws, who); err != nil {
			return ctx, domain.Invalid("with", fmt.Sprintf("%s: %v", ask, err))
		}
	}
	filled, err := t.Fill(next.Name, given)
	if err != nil {
		return ctx, domain.Invalid("with", err.Error())
	}
	if next.Spec == nil {
		next.Spec = map[string]any{}
	}
	next.Spec["template"], next.Spec["with"] = name, with
	if len(with) == 0 {
		delete(next.Spec, "with")
	}
	if cur != nil {
		// Only what depends on the containers it was given changes.
		env, _ := next.Spec["env"].(map[string]any)
		from, _ := filled["env"].(map[string]any)
		next.Spec["env"] = resource.Merge(env, from)
		return ctx, nil
	}
	next.Spec = resource.Merge(filled, next.Spec)
	if len(t.Secret) == 0 {
		return ctx, nil
	}
	return m.makeSecret(ctx, ws, *next, t.Secret, opt)
}

// makeSecret makes the secret a template wants, with values nobody has to
// choose. One that is there already is used as it is, when it has the keys:
// the files of a database deleted before still open with it.
func (m *Manager) makeSecret(ctx context.Context, ws string, c resource.Object, keys []string, opt Opts) (context.Context, error) {
	cur, err := m.Get(ctx, ws, "secret", c.Name)
	if err == nil {
		have, _ := details(cur)["keys"].([]string)
		for _, k := range keys {
			if !slices.Contains(have, k) {
				return ctx, fmt.Errorf("%w: the template keeps its %s in the secret %q, which exists without it: add it (capibox secret edit %s --generate %s), or give the container another name",
					domain.ErrConflict, k, c.Name, c.Name, k)
			}
		}
		return ctx, nil // reading one that was there follows the usual rule
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return ctx, err
	}
	var generate []any
	for _, k := range keys {
		generate = append(generate, k)
	}
	s := resource.Object{Kind: "secret", Name: c.Name, Project: c.Project, Spec: map[string]any{"generate": generate}}
	if opt.DryRun {
		if _, ok := desk.PlanFrom(ctx); !ok {
			ctx, _ = desk.WithPlan(ctx)
		}
	}
	if _, err := m.Create(ctx, ws, s, opt); err != nil {
		return ctx, err
	}
	if p, ok := desk.PlanFrom(ctx); ok && opt.DryRun {
		p.Add(s)
	}
	return workload.AllowSecret(ctx, c.Name), nil
}

// portOfImage takes the port the image declares for a new container that
// says none: it is what others reach it at. One with a command of its own
// may run something else, and is left as written.
func (m *Manager) portOfImage(ctx context.Context, ws string, o *resource.Object) {
	for _, f := range []string{"port", "command", "entrypoint"} {
		if v, ok := o.Spec[f]; ok && v != nil {
			return
		}
	}
	image, _ := o.Spec["image"].(string)
	registry, _ := o.Spec["registry"].(string)
	if p := m.Supply().DeclaredPort(ctx, ws, image, registry); p != 0 {
		o.Spec["port"] = p
	}
}

func details(o resource.Object) map[string]any {
	if o.Status == nil {
		return nil
	}
	d, _ := o.Status.Details.(map[string]any)
	return d
}

// withOf reads what a template was given, whatever shape it arrived in.
func withOf(v any) (map[string]string, error) {
	out := map[string]string{}
	switch v := v.(type) {
	case nil:
	case map[string]string:
		maps.Copy(out, v)
	case map[string]any:
		for k, x := range v {
			s, ok := x.(string)
			if !ok {
				return nil, domain.Invalid("with", fmt.Sprintf("%s: write the name of a container", k))
			}
			out[k] = s
		}
	default:
		return nil, domain.Invalid("with", "write {what it asks for: the name of a container}")
	}
	for k, s := range out {
		out[k] = strings.TrimPrefix(strings.TrimSpace(s), "container/")
	}
	return out, nil
}

// reached is how a container is opened by another.
func (m *Manager) reached(ctx context.Context, ws, name string) (resource.Reached, error) {
	o, ok := desk.Planned(ctx, "container", name)
	if !ok {
		var err error
		if o, err = m.Get(ctx, ws, "container", name); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return resource.Reached{}, fmt.Errorf("there is no container %q", name)
			}
			return resource.Reached{}, err
		}
	}
	return resource.ReachedAs(o)
}

// what a template filled in, for the outcome of making the container: the
// image first, since it is what will run.
func filledIn(o resource.Object) (name string, parts []desk.Filled) {
	name, _ = o.Spec["template"].(string)
	var cs resource.ContainerSpec
	if name == "" || resource.DecodeSpec(o, &cs) != nil {
		return "", nil
	}
	parts = []desk.Filled{{What: "image", Value: cs.Image}}
	for _, p := range cs.Port {
		parts = append(parts, desk.Filled{What: "port", Value: strconv.Itoa(p.Port)})
	}
	for _, v := range cs.Volumes {
		at := v.Path
		if v.Volume != "" {
			at = v.Volume + ":" + v.Path
		}
		parts = append(parts, desk.Filled{What: "volume", Value: at})
	}
	if cs.Login != nil && cs.Login.Secret != "" {
		parts = append(parts, desk.Filled{What: "secret", Value: fmt.Sprintf("%s (%s)", cs.Login.Secret, cs.Login.Key)})
	}
	return name, parts
}
