// Package api exposes the REST API (/api/v1) and the endpoint for AI agents
// (/api/v1/mcp), which goes through it. Handlers stay thin: they decode input, check
// permissions and delegate to the store and the infrastructure.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/capikit/kit/autoupdate"

	"github.com/capikit/capibox/internal/auth"
	"github.com/capikit/capibox/internal/autodeploy"
	"github.com/capikit/capibox/internal/backup"
	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/dnscert"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/drain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/supply"
	"github.com/capikit/capibox/internal/routing"
	"github.com/capikit/capibox/internal/store"
)

// Deps are the collaborators of the API.
type Deps struct {
	Store         *store.Store
	Log           *slog.Logger
	SecureCookies bool
	// Work is what the server waits for before it stops.
	Work *drain.Work
	// PanelHost says the panel's own domain now ("", or nil: none): the
	// address MCP sign-in names in its metadata (https://PanelHost), which is
	// otherwise the one the agent used.
	PanelHost func() string
	// SecurePanel: requests for PanelHost, served over HTTPS, are treated as
	// such for cookies and HSTS even when secure_cookies is off; set only when
	// secure_cookies was not set explicitly.
	SecurePanel bool
	Version     string
	SPA         http.Handler
	// TrustedProxies are the addresses (or CIDR ranges) of reverse proxies in
	// front of capibox; only they, and this machine itself, are believed
	// when they say who the visitor is (X-Forwarded-For).
	TrustedProxies []string
	// Containers is nil when containers are unavailable.
	Containers container.Engine
	// Infra changes containers, domains, jobs and the rest.
	Infra *infra.Manager
	// ContainerNote explains limits that are not enforced.
	ContainerNote string
	// Paused: nothing starts by itself on this server (paused in its settings).
	Paused bool
	// Closing is closed when the server shuts down, so live event streams end
	// at once instead of holding the shutdown until it times out.
	Closing <-chan struct{}
	// Updates reports new releases and asks for them to be installed.
	Updates *autoupdate.Checker
	// AutoUpdate installs new releases on its own when an administrator
	// chose so (nil: update checks are off).
	AutoUpdate *autoupdate.Auto
	// Backups makes copies of the whole server (nil: not available).
	Backups *backup.Manager
	// HTTPS keeps the certificate proved through DNS (nil: not available).
	HTTPS *dnscert.Manager
	// Manifests applies the manifests folder (nil: turned off).
	Manifests *autodeploy.Watcher
	// MCP serves /api/v1/mcp for external agents; MCPOrigins lists browser origins
	// allowed to call it (agents send none).
	MCP        bool
	MCPOrigins []string
	// LegalOperator and LegalContact say who runs this server, for the
	// terms of use and the privacy notice.
	LegalOperator, LegalContact string
}

// Server holds the HTTP handlers.
type Server struct {
	Deps
	router     http.Handler  // set by Handler; the MCP endpoint calls the API through it
	cliLimiter *rateLimiter  // terminal sign-in requests
	oauthReg   *rateLimiter  // MCP sign-in: client registrations per address
	oauthAuth  *rateLimiter  // MCP sign-in: authorization requests per address
	oauthTok   *rateLimiter  // MCP sign-in: token requests per address
	loginIP    *rateLimiter  // sign-in attempts per address
	loginUser  *rateLimiter  // sign-in attempts per account
	hashing    chan struct{} // password checks running at once
	trusted    []*net.IPNet  // proxies whose X-Forwarded-For is believed
	cli        cliRequests
	oauth      oauthPending
}

// New creates the API server.
func New(d Deps) *Server {
	return &Server{Deps: d, cliLimiter: newRateLimiter(10),
		loginIP: newRateLimiter(20), loginUser: newRateLimiter(10), hashing: make(chan struct{}, 4), trusted: parseProxies(d.TrustedProxies, d.Log),
		cli:      cliRequests{byID: map[string]*cliRequest{}},
		oauthReg: newRateLimiter(10), oauthAuth: newRateLimiter(30), oauthTok: newRateLimiter(60),
		oauth: oauthPending{reqs: map[string]*oauthRequest{}, codes: map[string]*oauthCode{}}}
}

const sessionCookie = routing.SessionCookie

// VersionHeader carries the server's version on authenticated answers of
// /api/v1 (never on anonymous ones).
const VersionHeader = "X-Capibox-Version"

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxRole
	ctxViaCookie
	ctxAPIKey
	ctxMCP // a request made by the MCP endpoint on behalf of an agent
)

// Handler builds the router.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(s.transportSecurity) // before realIP: it needs the connection's peer
	r.Use(s.realIP)
	r.Use(s.requestLogger)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)

	// MCP sign-in (OAuth 2.1): an agent harness finds out how to sign in,
	// registers itself and gets a key a person allowed (mcp_oauth.go).
	r.Get("/.well-known/oauth-protected-resource", s.protectedResourceMetadata)
	r.Get("/.well-known/oauth-protected-resource/api/v1/mcp", s.protectedResourceMetadata)
	r.Get("/.well-known/oauth-authorization-server", s.authorizationServerMetadata)
	r.HandleFunc("/.well-known/*", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "not found") // not the interface's page
	})
	r.Post("/oauth/register", s.oauthRegister)
	r.Get("/oauth/authorize", s.oauthAuthorize)
	r.Post("/oauth/token", s.oauthToken)

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(middleware.Compress(5, "application/json"))
		r.Get("/health", s.health)
		// Control of capibox for AI agents, authenticated with API keys that
		// have the mcp scope. It answers every method itself: an agent that
		// asks with GET must hear 405, not 401.
		r.HandleFunc("/mcp", s.serveMCP)
		r.Get("/setup", s.setupStatus)
		r.Post("/setup", s.setup)
		r.Post("/auth/login", s.login)
		// An invite link: whoever holds it creates their own account, once.
		r.Get("/invite/{token}", s.openInvite)
		r.Post("/invite/{token}", s.acceptInvite)
		// A terminal asks to sign in; a person authorizes it in the panel.
		r.Post("/cli-auth", s.startCLIAuth)
		r.Post("/cli-auth/poll", s.pollCLIAuth)

		r.Group(func(r chi.Router) {
			r.Use(s.authenticate)
			r.Get("/reference", s.apiReference)
			r.Post("/auth/logout", s.logout)
			r.Get("/auth/me", s.me)
			r.Patch("/auth/me", s.signedIn(s.updateMe))
			r.Get("/api-keys", s.listAPIKeys)
			// A key cannot mint keys, change the password, add users or
			// install updates: those need a person signed in to the panel.
			r.Post("/api-keys", s.signedIn(s.createAPIKey))
			r.Get("/cli-auth/{code}", s.signedIn(s.getCLIAuth))
			r.Post("/cli-auth/{code}", s.signedIn(s.answerCLIAuth))
			r.Get("/oauth/requests/{id}", s.signedIn(s.getOAuthRequest))
			r.Post("/oauth/requests/{id}", s.signedIn(s.answerOAuthRequest))
			r.Delete("/api-keys/{id}", s.signedIn(s.deleteAPIKey))
			r.Get("/users", s.listUsers)
			r.Get("/users/{uid}", s.getUser)
			r.Patch("/users/{uid}", s.personOrOwnKey(s.updateUser))
			r.Post("/users/{uid}/password", s.signedIn(s.setUserPassword))
			r.Post("/users/{uid}/signout", s.personOrOwnKey(s.signOutUser))
			r.Get("/audit", s.serverAudit)
			r.Get("/domains", s.listAllDomains)
			r.Get("/invites", s.listInvites)
			r.Post("/invites", s.signedIn(s.createInvite))
			r.Delete("/invites/{id}", s.deleteInvite)
			r.Get("/update", s.updateStatus)
			r.Post("/update", s.personOrOwnKey(s.requestUpdate))
			r.Get("/update/releases", s.updateReleases)
			r.Get("/update/auto", s.autoUpdateStatus)
			r.Put("/update/auto", s.personOrOwnKey(s.saveAutoUpdate))
			r.Post("/restart/now", s.personOrOwnKey(s.restartNow))
			r.Get("/schedule/next", s.scheduleNext)
			r.Get("/manifests", s.listManifests)
			r.Get("/https", s.getHTTPS)
			r.Put("/https", s.saveHTTPS)
			r.Delete("/https", s.disableHTTPS)
			r.Post("/https/renew", s.renewHTTPS)
			r.Get("/backups", s.listBackups)
			r.Post("/backups", s.createBackup)
			r.Put("/backups/settings", s.saveBackupSettings)
			r.Get("/backups/{name}", s.downloadBackup)
			r.Delete("/backups/{name}", s.deleteBackup)
			r.Post("/users", s.signedIn(s.createUser))
			r.Get("/workspaces", s.listWorkspaces)
			r.Post("/workspaces", s.createWorkspace)
			// Outside the workspace's own routes: instance administrators
			// set quotas of workspaces they are not members of.
			r.Get("/workspaces/{ws}/quota", s.getQuota)
			r.Put("/workspaces/{ws}/quota", s.personOrOwnKey(s.setQuota))

			r.Route("/workspaces/{ws}", func(r chi.Router) {
				r.Use(s.workspace)
				r.Get("/", s.need(domain.ActView, s.getWorkspace))
				r.Patch("/", s.need(domain.ActManageWorkspace, s.renameWorkspace))
				r.Delete("/", s.need(domain.ActManageWorkspace, s.personOrOwnKey(s.deleteWorkspace)))
				r.Post("/owner", s.need(domain.ActManageWorkspace, s.personOrOwnKey(s.passWorkspaceOn)))
				r.Post("/leave", s.need(domain.ActView, s.personOrOwnKey(s.leaveWorkspace)))
				r.Get("/members", s.need(domain.ActView, s.listMembers))
				r.Post("/members", s.need(domain.ActManageMembers, s.addMember))
				r.Patch("/members/{userId}", s.need(domain.ActManageMembers, s.updateMember))
				r.Delete("/members/{userId}", s.need(domain.ActManageMembers, s.removeMember))

				r.Get("/projects", s.need(domain.ActView, s.listProjects))
				r.Post("/projects", s.need(domain.ActEdit, s.createProject))
				r.Route("/projects/{pid}", func(r chi.Router) {
					r.Get("/", s.need(domain.ActView, s.getProject))
					r.Patch("/", s.need(domain.ActEdit, s.updateProject))
					r.Delete("/", s.need(domain.ActEdit, s.deleteProject))
					r.Get("/activity", s.need(domain.ActView, s.projectActivity))
				})

				r.Get("/audit", s.need(domain.ActManageMembers, s.listAudit))
				r.Get("/infra", s.need(domain.ActView, s.infraStatus))
				r.Get("/infra/events", s.need(domain.ActView, s.listInfraEvents))
				r.Get("/infra/usage", s.need(domain.ActView, s.infraUsage))
				r.Get("/infra/summary", s.need(domain.ActView, s.infraSummary))
				r.Get("/infra/kinds", s.need(domain.ActView, s.listKinds))
				r.Post("/infra/apply", s.need(domain.ActEdit, s.applyResources))
				r.Post("/infra/diff", s.need(domain.ActView, s.diffResources))
				r.Get("/infra/export", s.need(domain.ActView, s.exportResources))
				r.Route("/infra/{kind}", func(r chi.Router) {
					r.Get("/", s.need(domain.ActView, s.listResources))
					r.Post("/", s.need(domain.ActEdit, s.createResource))
					r.Post("/actions/{action}", s.need(domain.ActView, s.resourceAction))
					r.Route("/{name}", func(r chi.Router) {
						r.Get("/", s.need(domain.ActView, s.getResource))
						r.Patch("/", s.need(domain.ActEdit, s.editResource))
						r.Delete("/", s.need(domain.ActEdit, s.deleteResource))
						r.Post("/actions/{action}", s.need(domain.ActView, s.resourceAction))
						r.Get("/logs", s.need(domain.ActView, s.followResourceLogs))
						r.Post("/exec", s.need(domain.ActEdit, s.resourceExec))
						r.Get("/exec", s.need(domain.ActEdit, s.resourceExecJoined))
						r.Get("/shell", s.need(domain.ActEdit, s.resourceShell))
						r.Get("/port-forward", s.need(domain.ActEdit, s.resourcePortForward))
					})
				})
				r.Get("/volumes/{vol}/files", s.need(domain.ActView, s.listVolumeFiles))
				r.Delete("/volumes/{vol}/files", s.need(domain.ActEdit, s.deleteVolumePath))
				r.Get("/volumes/{vol}/files/content", s.need(domain.ActView, s.downloadVolumeFile))
				r.Put("/volumes/{vol}/files/content", s.need(domain.ActEdit, s.uploadVolumeFile))
				r.Put("/volumes/{vol}/files/archive", s.need(domain.ActEdit, s.unpackVolume))
				r.Get("/containers", s.need(domain.ActView, s.listContainers))
				r.Route("/containers/{cid}", func(r chi.Router) {
					r.Get("/logs", s.need(domain.ActView, s.containerLogs))
					r.Post("/{action:stop|start}", s.need(domain.ActEdit, s.containerAction))
					r.Post("/exec", s.need(domain.ActEdit, s.execContainer))
					r.Get("/exec", s.need(domain.ActEdit, s.execContainerJoined))
					r.Get("/shell", s.need(domain.ActEdit, s.shellContainer))
					r.Delete("/", s.need(domain.ActEdit, s.deleteContainer))
				})
				r.Post("/images/build", s.need(domain.ActEdit, s.buildUpload))
				r.Post("/run", s.need(domain.ActEdit, s.runOnce))
			})
		})
		// Whoever is not signed in gets the same answer for a route that
		// exists and one that does not, so the answers do not map the API.
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			if !s.knownCaller(r) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
				return
			}
			writeError(w, http.StatusNotFound, "not_found", "unknown API route")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			if !s.knownCaller(r) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
				return
			}
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "this route does not take "+r.Method)
		})
	})

	if s.SPA != nil {
		// Once the first account exists the setup page is not served at
		// all: the server redirects before any form reaches the browser.
		// POST /api/v1/setup refuses on its own too (409).
		r.Get("/setup", s.setupPage)
		r.Get("/setup/", s.setupPage)
		r.NotFound(s.SPA.ServeHTTP)
	}
	s.router = r
	return r
}

// health tells anyone whether the server is up, and nothing else: the
// version, the database and how much is running are for whoever is signed
// in, and for this machine itself (the updater asks here after a restart).
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"status": "ok"}
	draining := s.Work.Draining()
	if draining {
		// About to restart: finishing what runs, starting nothing new.
		out["status"] = "draining"
	}
	if fromThisMachine(r) || s.knownCaller(r) {
		out["version"], out["database"] = s.Version, s.Store.Driver()
		if draining {
			// What the restart waits for, and until when at the latest.
			out["running"] = s.Work.Busy()
			if until := s.Work.WaitingUntil(); !until.IsZero() {
				out["until"] = until.UTC()
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// knownCaller reports whether the request carries a valid session or API
// key, for the few public answers that say more to someone signed in.
func (s *Server) knownCaller(r *http.Request) bool {
	if _, ok := internalFrom(r); ok {
		return true
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		_, _, err := s.Store.APIKeyUser(r.Context(), auth.HashToken(strings.TrimPrefix(h, "Bearer ")))
		return err == nil
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, err := s.Store.SessionUser(r.Context(), auth.HashToken(c.Value))
		return err == nil
	}
	return false
}

// fromThisMachine is a request made on the server itself and not handed on
// by a proxy in front of it.
func fromThisMachine(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Real-IP") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// --- middleware -------------------------------------------------------------

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		// API answers are data, never a page: nothing in them may run or
		// load. The interface's own page sets its policy (internal/ui).
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.Log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "duration", time.Since(start).Round(time.Millisecond))
		}
	})
}

// authenticate accepts a session cookie or a Bearer API key. Cookie-based
// mutations must carry the X-Requested-With header, which a cross-site form
// cannot set (CSRF protection on top of SameSite=Lax).
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var user domain.User
		var err error
		viaCookie := false
		var key *store.APIKey
		if c, ok := internalFrom(r); ok {
			user = c.user
		} else if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			var k store.APIKey
			user, k, err = s.Store.APIKeyUser(r.Context(), auth.HashToken(strings.TrimPrefix(h, "Bearer ")))
			key = &k
		} else if c, cerr := r.Cookie(sessionCookie); cerr == nil {
			viaCookie = true
			user, err = s.Store.SessionUser(r.Context(), auth.HashToken(c.Value))
		} else {
			err = domain.ErrUnauthorized
		}
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
			return
		}
		if viaCookie && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Requested-With") != "capibox" {
			writeError(w, http.StatusForbidden, "csrf", "missing X-Requested-With header")
			return
		}
		if key != nil {
			scope := "api"
			if viaMCP(r) {
				scope = "mcp"
			}
			if !key.Allows(scope) {
				writeError(w, http.StatusForbidden, "scope", fmt.Sprintf("this API key cannot be used for %s; create one with that access in Settings > My account > API keys", scopeName(scope)))
				return
			}
			if key.ReadOnly && r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeError(w, http.StatusForbidden, "read_only", "this API key is read-only")
				return
			}
		}
		// Signed-in callers learn the server's version, so capibox can say
		// when it is older; anonymous ones never do.
		if s.Version != "" {
			w.Header().Set(VersionHeader, s.Version)
		}
		ctx := context.WithValue(r.Context(), ctxUser, user)
		ctx = context.WithValue(ctx, ctxViaCookie, viaCookie)
		ctx = context.WithValue(ctx, ctxAPIKey, key)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) workspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, err := s.Store.MemberRole(r.Context(), chi.URLParam(r, "ws"), userFrom(r).ID)
		if err != nil || !keyReaches(r, chi.URLParam(r, "ws")) {
			writeError(w, http.StatusNotFound, "not_found", "workspace not found")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxRole, role)))
	})
}

// whoMay says who can do what a role does not allow.
var whoMay = map[domain.Action]string{
	domain.ActEdit:            "your role in this workspace only looks; an editor, an admin or the owner can do this",
	domain.ActManageSecrets:   "only an admin or the owner of the workspace can do this",
	domain.ActManageMembers:   "only an admin or the owner of the workspace can do this",
	domain.ActManageWorkspace: "only the owner of the workspace can do this",
}

func (s *Server) need(a domain.Action, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role, _ := r.Context().Value(ctxRole).(domain.Role)
		if !role.Can(a) {
			writeError(w, http.StatusForbidden, "forbidden", whoMay[a])
			return
		}
		h(w, r)
	}
}

// signedIn allows a request only from a person signed in to the panel, not
// from an API key.
func (s *Server) signedIn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if via, _ := r.Context().Value(ctxViaCookie).(bool); !via {
			writeError(w, http.StatusForbidden, "signed_in_only", "this needs a person signed in to the panel; API keys cannot do it")
			return
		}
		h(w, r)
	}
}

// personOrOwnKey allows a person signed in to the panel, and also an API key
// of the REST API (capibox) that may change things: never a read-only key
// and never an agent working through MCP.
func (s *Server) personOrOwnKey(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if via, _ := r.Context().Value(ctxViaCookie).(bool); via {
			h(w, r)
			return
		}
		key, _ := r.Context().Value(ctxAPIKey).(*store.APIKey)
		if key == nil || key.ReadOnly || !key.Allows("api") || viaMCP(r) {
			writeError(w, http.StatusForbidden, "signed_in_only", "this needs a person signed in to the panel, or an API key of capibox that is not read-only")
			return
		}
		h(w, r)
	}
}

// keyReaches reports whether the request's API key (if any) may reach the
// workspace: a key bound to one workspace (MCP sign-in) reaches only that.
func keyReaches(r *http.Request, ws string) bool {
	key, _ := r.Context().Value(ctxAPIKey).(*store.APIKey)
	return key == nil || key.WorkspaceID == "" || key.WorkspaceID == ws
}

func viaMCP(r *http.Request) bool { v, _ := r.Context().Value(ctxMCP).(bool); return v }

func scopeName(scope string) string {
	if scope == "mcp" {
		return "MCP (AI agents)"
	}
	return "the REST API and capibox"
}

func userFrom(r *http.Request) domain.User {
	u, _ := r.Context().Value(ctxUser).(domain.User)
	return u
}

func wsID(r *http.Request) string { return chi.URLParam(r, "ws") }

// auditEvent records an event of the workspace in the address, unless it
// names another.
func (s *Server) auditEvent(r *http.Request, ev domain.AuditEvent) {
	if ev.WorkspaceID == "" {
		ev.WorkspaceID = wsID(r)
	}
	s.auditServer(r, ev)
}

// auditServer fills who, from where and through what, then stores the event.
// One of no workspace is the server's own: accounts, sign-ins, a workspace
// that was deleted.
func (s *Server) auditServer(r *http.Request, ev domain.AuditEvent) {
	if ev.UserID == "" {
		ev.UserID = userFrom(r).ID
	}
	ev.IP = clientIP(r)
	// A caller with neither session nor key (MCP sign-in's token endpoint)
	// says itself how the change came.
	if ev.Via == "" {
		ev.Via = "ui"
		if c, ok := internalFrom(r); ok {
			ev.Via = c.via
		} else if viaMCP(r) {
			ev.Via = "mcp"
			if ev.Actor == "" {
				ev.Actor = domain.ActorAgent
			}
		} else if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			ev.Via = "api-key"
		}
	}
	if err := s.Store.Audit(r.Context(), ev); err != nil {
		s.Log.Warn("audit failed", "error", err)
	}
}

// parseProxies reads trusted_proxies: addresses or CIDR ranges.
func parseProxies(list []string, log *slog.Logger) []*net.IPNet {
	var out []*net.IPNet
	for _, v := range list {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if ip := net.ParseIP(v); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			v = fmt.Sprintf("%s/%d", ip, bits)
		}
		_, n, err := net.ParseCIDR(v)
		if err != nil {
			if log != nil {
				log.Warn("trusted_proxies: not an address or a CIDR range", "value", v)
			}
			continue
		}
		out = append(out, n)
	}
	return out
}

// trustedPeer reports whether ip is a reverse proxy listed in
// trusted_proxies. Loopback is not trusted on its own: any program on this
// machine could then forge X-Forwarded-For and dodge the per-address rate
// limits. A proxy on this machine is listed like any other (127.0.0.1, ::1).
func (s *Server) trustedPeer(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	for _, n := range s.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// realIP sets the visitor's address from X-Forwarded-For, but only when the
// connection comes from a trusted proxy: anyone can send that header, and
// believing it would let them dodge the rate limits and forge the address
// in the audit log. The address used is the last one a trusted proxy did
// not add.
func (s *Server) realIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, err := net.SplitHostPort(r.RemoteAddr)
		if domain.Peer(r.Context()) == "" {
			// Kept for the firewalls (through: the proxy in front).
			r = r.WithContext(domain.WithPeer(r.Context(), r.RemoteAddr))
		}
		if _, internal := internalFrom(r); err == nil && !internal && s.trustedPeer(net.ParseIP(host)) {
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				parts := strings.Split(xff, ",")
				for i := len(parts) - 1; i >= 0; i-- {
					ip := net.ParseIP(strings.TrimSpace(parts[i]))
					if ip == nil {
						break
					}
					r.RemoteAddr = net.JoinHostPort(ip.String(), port)
					if !s.trustedPeer(ip) {
						break
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RealIP is realIP for handlers in front of the API's (the domains).
func (s *Server) RealIP(next http.Handler) http.Handler { return s.realIP(next) }

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host
}

// --- JSON helpers -----------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg}})
}

// inWords is an error as people read it. Its kind is the code of the answer,
// so the message does not begin by saying it again.
func inWords(err error) string {
	return kindsOfError.Replace(err.Error())
}

var kindsOfError = strings.NewReplacer(domain.ErrConflict.Error()+": ", "", domain.ErrInvalid.Error()+": ", "")

// fail maps domain errors to HTTP responses.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "invalid", "message": ve.Error(), "field": ve.Field}})
	case errors.Is(err, domain.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid", inWords(err))
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", inWords(err))
	case errors.Is(err, domain.ErrUnavailable):
		w.Header().Set("Retry-After", "30")
		writeError(w, http.StatusServiceUnavailable, "restarting", err.Error())
	case errors.Is(err, infra.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error())
	case errors.Is(err, supply.ErrVolumeFilesUnsupported):
		writeError(w, http.StatusNotImplemented, "unsupported", err.Error())
	case errors.Is(err, domain.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "not allowed")
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
	default:
		s.Log.Error("request failed", "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "something went wrong; check the server logs")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeUpTo(w, r, v, 10<<20)
}

// decodeUpTo is decode for a body of up to limit bytes.
func decodeUpTo(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if r.Header.Get("Authorization") == "" && !jsonBody(r) {
		// Without a key the caller may be a browser, and a page of another
		// site can post a form (text/plain, urlencoded) or a typeless body
		// with the visitor's cookies: on /auth/login that signs them in to
		// the attacker's account (login CSRF). Only JSON is read, which a
		// cross-site page cannot send without the browser asking first.
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send the body as JSON (Content-Type: application/json)")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("the body is larger than %d MB", limit>>20))
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// jsonBody reports whether the request says its body is JSON
// (application/json, with or without parameters such as charset).
func jsonBody(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}
