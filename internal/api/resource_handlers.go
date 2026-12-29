package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/infra/workload"
	"github.com/capikit/capibox/internal/store"
)

// The infrastructure API: one set of routes for every kind of resource
// (container, service, domain, job, volume, secret, config, network,
// image, build), all through infra.Manager's verbs. The kinds' catalog
// (GET /infra/kinds) says what each kind has.

// resourceKind reads {kind} (a plural or any case is fine).
func (s *Server) resourceKind(w http.ResponseWriter, r *http.Request) (*resource.Kind, bool) {
	k := resource.KindOf(chi.URLParam(r, "kind"))
	if k == nil {
		s.fail(w, r, domain.Invalid("kind", "unknown kind; one of "+strings.Join(resource.KindNames(), ", ")))
		return nil, false
	}
	return k, true
}

// resourceName reads {name}, which may be escaped (an image name has / and :).
func resourceName(r *http.Request) string {
	n := chi.URLParam(r, "name")
	if u, err := url.PathUnescape(n); err == nil {
		return u
	}
	return n
}

// failResource is fail for a request about one resource: the answer names
// what is not there, which may be something inside the resource.
func (s *Server) failResource(w http.ResponseWriter, r *http.Request, kind, name string, err error) {
	if !errors.Is(err, domain.ErrNotFound) || name == "" {
		s.fail(w, r, err)
		return
	}
	msg := fmt.Sprintf("%s %q not found in this workspace", kind, name)
	if _, gone := s.Infra.Get(r.Context(), wsID(r), kind, name); !errors.Is(gone, domain.ErrNotFound) {
		if msg = err.Error(); msg == domain.ErrNotFound.Error() {
			msg += fmt.Sprintf(" in the %s %q", kind, name)
		}
	}
	writeError(w, http.StatusNotFound, "not_found", msg)
}

func roleOf(r *http.Request) domain.Role {
	role, _ := r.Context().Value(ctxRole).(domain.Role)
	return role
}

// readOnlyKey refuses a GET that changes something when a read-only key asks.
func readOnlyKey(w http.ResponseWriter, r *http.Request) bool {
	if key, _ := r.Context().Value(ctxAPIKey).(*store.APIKey); key != nil && key.ReadOnly {
		writeError(w, http.StatusForbidden, "read_only", "this API key is read-only")
		return true
	}
	return false
}

// holdsSecret tells the kinds that keep passwords and keys: only who manages
// those changes them.
func holdsSecret(kind string) bool { return kind == "secret" || kind == "registry" }

// canWrite checks the role for a change to a kind.
func (s *Server) canWrite(w http.ResponseWriter, r *http.Request, kind string) bool {
	need := domain.ActEdit
	if holdsSecret(kind) {
		need = domain.ActManageSecrets
	}
	if !roleOf(r).Can(need) {
		writeError(w, http.StatusForbidden, "forbidden", whoMay[need])
		return false
	}
	return true
}

// canReadSecret lets who manages secrets have a password, and never an agent:
// what it reads goes to whoever runs its model.
func (s *Server) canReadSecret(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case viaMCP(r):
		writeError(w, http.StatusForbidden, "forbidden", "a password is for a person: they see it in capibox or with its commands")
	case !roleOf(r).Can(domain.ActManageSecrets):
		writeError(w, http.StatusForbidden, "forbidden", whoMay[domain.ActManageSecrets])
	default:
		return true
	}
	return false
}

func (s *Server) infraOpts(r *http.Request, dryRun bool) infra.Opts {
	u := userFrom(r)
	return infra.Opts{DryRun: dryRun, UserID: u.ID, Admin: u.IsAdmin}
}

// infraCtx is the request's context with who changes things (revisions)
// and whether it may read secrets.
func infraCtx(r *http.Request) context.Context {
	return revisionCtx(secretsCtx(r), r, "")
}

func dryRunParam(r *http.Request) bool {
	v := r.URL.Query().Get("dryRun")
	return v == "1" || v == "true"
}

func (s *Server) auditOutcome(r *http.Request, o infra.Outcome, via string) {
	if o.DryRun || o.Kind == "" || o.Action == infra.ActUnchanged {
		return
	}
	details := map[string]any{"via": via}
	if len(o.Changes) > 0 {
		fields := make([]string, 0, len(o.Changes))
		for _, c := range o.Changes {
			fields = append(fields, c.Field)
		}
		details["fields"] = fields
	}
	project := s.projectID(r, o.Project)
	s.auditEvent(r, domain.AuditEvent{Action: "infra." + o.Kind + "." + o.Action, Target: o.Name, TargetName: o.Name, ProjectID: project, Details: details})
	if o.MadeSecret != "" {
		s.auditEvent(r, domain.AuditEvent{Action: "infra.secret." + infra.ActCreated, Target: o.MadeSecret, TargetName: o.MadeSecret, ProjectID: project,
			Details: map[string]any{"via": via, "for": o.Kind + "/" + o.Name}})
	}
}

// projectID finds a project by its name or id ("" when there is none).
func (s *Server) projectID(r *http.Request, project string) string {
	if project == "" {
		return ""
	}
	id, _ := s.Infra.ProjectRef(r.Context(), wsID(r), project)
	return id
}

// auditAction records what was done to a resource, in the project it is in.
// what is the part of it that was touched (a file), if not all of it.
func (s *Server) auditAction(r *http.Request, kind, name, action, what string, details map[string]any) {
	ev := domain.AuditEvent{Action: "infra." + kind + "." + action, Target: name, TargetName: name + what, Details: details}
	if s.Infra != nil {
		if o, err := s.Infra.Get(r.Context(), wsID(r), kind, name); err == nil {
			ev.ProjectID = s.projectID(r, o.Project)
		}
	}
	s.auditEvent(r, ev)
}

func (s *Server) listKinds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, resource.Kinds())
}

func (s *Server) listResources(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok {
		return
	}
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !all && project == "" {
		project = infra.NoProject
	}
	list, err := s.Infra.List(r.Context(), wsID(r), k.Name, project)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

func (s *Server) getResource(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok {
		return
	}
	o, err := s.Infra.Get(r.Context(), wsID(r), k.Name, resourceName(r))
	if err != nil {
		s.failResource(w, r, k.Name, resourceName(r), err)
		return
	}
	if r.URL.Query().Get("format") == "yaml" {
		b, err := resource.EncodeYAML(o.Clean())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(b)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// readObject reads an object from the body: JSON, or YAML text in
// {"yaml": "..."}.
func readObject(w http.ResponseWriter, r *http.Request, kind string) (resource.Object, bool) {
	var raw json.RawMessage
	if !decode(w, r, &raw) {
		return resource.Object{}, false
	}
	var wrapped struct {
		YAML *string `json:"yaml"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && wrapped.YAML != nil {
		objs, err := resource.DecodeAs([]byte(*wrapped.YAML), kind)
		if err != nil || len(objs) != 1 {
			if err == nil {
				err = domain.Invalid("yaml", "write one resource")
			}
			writeError(w, http.StatusBadRequest, "invalid", err.Error())
			return resource.Object{}, false
		}
		return objs[0], true
	}
	var o resource.Object
	if err := json.Unmarshal(raw, &o); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
		return resource.Object{}, false
	}
	return o, true
}

func (s *Server) createResource(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok || !s.canWrite(w, r, k.Name) {
		return
	}
	o, ok := readObject(w, r, k.Name)
	if !ok {
		return
	}
	if ok := resource.KindOf(o.Kind); o.Kind != "" && (ok == nil || ok.Name != k.Name) {
		s.fail(w, r, domain.Invalid("kind", fmt.Sprintf("the body is a %s, the address a %s", o.Kind, k.Name)))
		return
	}
	o.Kind = k.Name
	out, err := s.Infra.Create(infraCtx(r), wsID(r), o, s.infraOpts(r, dryRunParam(r)))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditOutcome(r, out, "api")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) editResource(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok || !s.canWrite(w, r, k.Name) {
		return
	}
	o, ok := readObject(w, r, k.Name)
	if !ok {
		return
	}
	out, err := s.Infra.Edit(infraCtx(r), wsID(r), k.Name, resourceName(r), o, s.infraOpts(r, dryRunParam(r)))
	if err != nil {
		s.failResource(w, r, k.Name, resourceName(r), err)
		return
	}
	s.auditOutcome(r, out, "api")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteResource(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok || !s.canWrite(w, r, k.Name) {
		return
	}
	out, err := s.Infra.Delete(infraCtx(r), wsID(r), k.Name, resourceName(r), s.infraOpts(r, dryRunParam(r)))
	if err != nil {
		s.failResource(w, r, k.Name, resourceName(r), err)
		return
	}
	s.auditOutcome(r, out, "api")
	writeJSON(w, http.StatusOK, out)
}

// resourceAction runs an action that answers in JSON. Actions that change
// something need edit rights; the body is {"args": {...}}.
func (s *Server) resourceAction(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok {
		return
	}
	name := resourceName(r)
	a, found := k.Action(chi.URLParam(r, "action"))
	if !found {
		_, err := s.Infra.Act(r.Context(), wsID(r), k.Name, name, chi.URLParam(r, "action"), nil, infra.Opts{})
		s.fail(w, r, err)
		return
	}
	if a.Mode != resource.ModeCall && a.Mode != resource.ModeStream {
		s.fail(w, r, domain.Invalid("action", a.Name+" opens a connection: use GET .../"+a.Name+" over a WebSocket (capibox does it)"))
		return
	}
	if (a.Scope == resource.ScopeKind) != (name == "") {
		s.fail(w, r, domain.Invalid("action", map[bool]string{true: a.Name + " is done to the kind, with no name", false: a.Name + " needs a name"}[a.Scope == resource.ScopeKind]))
		return
	}
	if a.Write && !s.canWrite(w, r, k.Name) || a.Secret && !s.canReadSecret(w, r) {
		return
	}
	var body struct {
		Args   map[string]any `json:"args"`
		DryRun bool           `json:"dryRun"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	act := func() (any, error) {
		return s.Infra.Act(infraCtx(r), wsID(r), k.Name, name, a.Name, body.Args, s.infraOpts(r, body.DryRun || dryRunParam(r)))
	}
	if a.Name == "wait" {
		answerLate(w, act, func(err error) { s.failResource(w, r, k.Name, name, err) },
			func(err error) any { return infra.Waited{Problem: err.Error()} })
		return
	}
	out, err := act()
	if err != nil {
		s.failResource(w, r, k.Name, name, err)
		return
	}
	if a.Secret || a.Write && !body.DryRun && !dryRunParam(r) {
		s.auditAction(r, k.Name, cmp.Or(name, k.Name), a.Name, "", map[string]any{"args": auditArgs(body.Args)})
	}
	writeJSON(w, http.StatusOK, out)
}

// auditArgs keeps what an action was asked, without file contents or
// request bodies.
func auditArgs(args map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range args {
		switch k {
		case "content", "body", "stdin":
			out[k] = fmt.Sprintf("(%d bytes)", len(fmt.Sprint(v)))
		default:
			out[k] = v
		}
	}
	return out
}

// followResourceLogs answers the last lines of a container's copies or of a
// job's run (?tail=N, ?copy=NAME, ?run=ID) and with ?follow=1 goes on with
// those that come, until the client leaves or the run ends.
func (s *Server) followResourceLogs(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok {
		return
	}
	follow := s.Infra.Workloads().FollowLogs
	switch k.Name {
	case "container":
	case "job":
		follow = s.Infra.Workloads().FollowRun
	default:
		s.fail(w, r, domain.Invalid("kind", "logs to follow come from containers and jobs"))
		return
	}
	q := r.URL.Query()
	v := workload.LogView{Which: cmp.Or(q.Get("copy"), q.Get("run")), Follow: q.Get("follow") == "1" || q.Get("follow") == "true", JSON: q.Get("format") == "json"}
	if v.Tail, _ = strconv.Atoi(q.Get("tail")); v.Tail <= 0 || v.Tail > 5000 {
		v.Tail = 200
	}
	ctx := r.Context()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if v.JSON {
		w.Header().Set("Content-Type", "application/x-ndjson")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)
	begun := false // the answer went out: too late for one that says it failed
	flush := func() {
		begun = true
		if fl != nil {
			fl.Flush()
		}
	}
	err := follow(ctx, wsID(r), resourceName(r), v, w, flush)
	switch {
	case err == nil || ctx.Err() != nil:
	case !begun:
		s.failResource(w, r, k.Name, resourceName(r), err)
	default:
		fmt.Fprintf(w, "error: %s\n", err)
	}
}

// resourceExec runs a command in a copy of a container and
// streams its output as JSON lines; the body is as for containers.
func (s *Server) resourceExec(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok || !s.canWrite(w, r, k.Name) {
		return
	}
	id, err := s.Infra.Workloads().CopyContainer(r.Context(), wsID(r), resourceName(r), r.URL.Query().Get("copy"))
	if err != nil {
		s.failResource(w, r, k.Name, resourceName(r), err)
		return
	}
	s.execInto(w, r, id, k.Name, resourceName(r))
}

// resourceShell opens a terminal in a copy (WebSocket; see join).
func (s *Server) resourceShell(w http.ResponseWriter, r *http.Request) { s.joinResource(w, r, true) }

// resourceExecJoined runs a command in a copy (WebSocket; see join).
func (s *Server) resourceExecJoined(w http.ResponseWriter, r *http.Request) {
	s.joinResource(w, r, false)
}

func (s *Server) joinResource(w http.ResponseWriter, r *http.Request, tty bool) {
	k, ok := s.resourceKind(w, r)
	if !ok || readOnlyKey(w, r) || !s.canWrite(w, r, k.Name) {
		return
	}
	id, err := s.Infra.Workloads().CopyContainer(r.Context(), wsID(r), resourceName(r), r.URL.Query().Get("copy"))
	if err != nil {
		s.failResource(w, r, k.Name, resourceName(r), err)
		return
	}
	s.join(w, r, id, k.Name, resourceName(r), tty)
}

// portForwardIdle closes a tunnel nothing went through for this long.
const portForwardIdle = 30 * time.Minute

// resourcePortForward is one TCP connection to a port of a
// container or service, carried over a WebSocket as binary messages
// (?port=8080). capibox opens one per connection it accepts on this machine.
func (s *Server) resourcePortForward(w http.ResponseWriter, r *http.Request) {
	k, ok := s.resourceKind(w, r)
	if !ok || readOnlyKey(w, r) || !s.canWrite(w, r, k.Name) {
		return
	}
	switch k.Name {
	case "container", "service":
	default:
		s.fail(w, r, domain.Invalid("kind", "port-forward reaches containers and services"))
		return
	}
	port, _ := strconv.Atoi(r.URL.Query().Get("port"))
	if port < 1 || port > 65535 {
		s.fail(w, r, domain.Invalid("port", "give the port to reach (?port=8080)"))
		return
	}
	name := resourceName(r)
	target, err := s.Infra.Workloads().Dial(r.Context(), wsID(r), name, port)
	if err != nil {
		s.failResource(w, r, k.Name, name, err)
		return
	}
	defer target.Close()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	s.auditAction(r, k.Name, resourceName(r), "port-forward", "", map[string]any{"port": port})
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	idle := time.AfterFunc(portForwardIdle, cancel)
	defer idle.Stop()
	go keepAlive(ctx, conn, cancel)
	go func() {
		defer cancel()
		_, _ = io.Copy(wsWriter{ctx: ctx, conn: conn}, idleReader{target, idle})
	}()
	go func() {
		defer cancel()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			idle.Reset(portForwardIdle)
			if _, err := target.Write(data); err != nil {
				return
			}
		}
	}()
	<-ctx.Done()
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// idleReader pushes the idle timer back on every read.
type idleReader struct {
	r    io.Reader
	idle *time.Timer
}

func (i idleReader) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)
	if n > 0 {
		i.idle.Reset(portForwardIdle)
	}
	return n, err
}

// applyBody is what apply and diff read: objects, or YAML text (several
// documents).
type applyBody struct {
	YAML    string            `json:"yaml"`
	Objects []resource.Object `json:"objects"`
	DryRun  bool              `json:"dryRun"`
	// Secrets, when it is there, names the only secrets that the documents may
	// change or hand to programs that did not read them: for files that others
	// write, applied with a key that may do more than they may.
	Secrets *[]string `json:"secrets"`
}

// readApply reads the resources, how they are applied and the context to do
// it in; false when it answered the request already.
func (s *Server) readApply(w http.ResponseWriter, r *http.Request) (context.Context, []resource.Object, infra.Opts, bool) {
	var body applyBody
	var none infra.Opts
	if !decode(w, r, &body) {
		return nil, nil, none, false
	}
	objs := body.Objects
	if body.YAML != "" {
		more, err := resource.Decode([]byte(body.YAML))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid", err.Error())
			return nil, nil, none, false
		}
		objs = append(objs, more...)
	}
	if len(objs) == 0 {
		s.fail(w, r, domain.Invalid("yaml", "nothing to apply"))
		return nil, nil, none, false
	}
	if len(objs) > 500 {
		s.fail(w, r, domain.Invalid("yaml", "at most 500 resources at once"))
		return nil, nil, none, false
	}
	ctx := infraCtx(r)
	may := roleOf(r).Can(domain.ActManageSecrets)
	for _, o := range objs {
		k := resource.KindOf(o.Kind)
		if k == nil || !holdsSecret(k.Name) {
			continue
		}
		name, why := k.CleanName(o.Name), whoMay[domain.ActManageSecrets]
		if may && body.Secrets != nil {
			why = "the request does not name it among the secrets that the files may use"
		}
		if !may || body.Secrets != nil && !slices.Contains(*body.Secrets, name) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": "forbidden", "message": why, "resource": k.Name + "/" + name}})
			return nil, nil, none, false
		}
	}
	if may && body.Secrets != nil {
		ctx = infra.AllowOnly(ctx, *body.Secrets)
	}
	return ctx, objs, s.infraOpts(r, body.DryRun || dryRunParam(r)), true
}

func (s *Server) applyResources(w http.ResponseWriter, r *http.Request) {
	ctx, objs, opt, ok := s.readApply(w, r)
	if !ok {
		return
	}
	out, err := s.Infra.Apply(ctx, wsID(r), objs, opt)
	for _, o := range out {
		s.auditOutcome(r, o, "file")
	}
	if err != nil {
		writeJSON(w, statusOf(err), map[string]any{"results": nonNil(out), "error": errorBody(err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": nonNil(out)})
}

func (s *Server) diffResources(w http.ResponseWriter, r *http.Request) {
	ctx, objs, opt, ok := s.readApply(w, r)
	if !ok {
		return
	}
	opt.DryRun = true
	out, err := s.Infra.Apply(ctx, wsID(r), objs, opt)
	if err != nil {
		writeJSON(w, statusOf(err), map[string]any{"results": nonNil(out), "error": errorBody(err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": nonNil(out)})
}

func (s *Server) exportResources(w http.ResponseWriter, r *http.Request) {
	kind, name := r.URL.Query().Get("kind"), r.URL.Query().Get("name")
	data, err := s.Infra.Export(r.Context(), wsID(r), kind, name)
	if err != nil {
		if k := resource.KindOf(kind); k != nil {
			kind = k.Name
		}
		s.failResource(w, r, kind, name, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(data)
}

// statusOf is the HTTP status s.fail would answer for err.
func statusOf(err error) int {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve), errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, domain.ErrUnavailable), errors.Is(err, infra.ErrUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized
	}
	return http.StatusInternalServerError
}

// errorBody is an error as the API shows it; unknown errors say nothing
// of the server. Of several resources applied together, it says which one.
func errorBody(err error) map[string]any {
	var re *infra.ResourceError
	if errors.As(err, &re) {
		body := errorBody(re.Err)
		body["resource"] = re.Resource
		return body
	}
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		return map[string]any{"code": "invalid", "message": err.Error(), "field": ve.Field}
	case statusOf(err) == http.StatusNotFound:
		return map[string]any{"code": "not_found", "message": err.Error()}
	case statusOf(err) == http.StatusInternalServerError:
		return map[string]any{"code": "internal", "message": "something went wrong; check the server logs"}
	case errors.Is(err, infra.ErrUnavailable):
		return map[string]any{"code": "unavailable", "message": err.Error()}
	case statusOf(err) == http.StatusForbidden:
		return map[string]any{"code": "forbidden", "message": "not allowed"}
	case statusOf(err) == http.StatusUnauthorized:
		return map[string]any{"code": "unauthorized", "message": "sign in to continue"}
	}
	return map[string]any{"code": map[int]string{400: "invalid", 409: "conflict", 503: "restarting"}[statusOf(err)], "message": inWords(err)}
}
