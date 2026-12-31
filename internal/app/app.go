// Package app puts the server together: it wires configuration, storage, the
// container engine, the infrastructure and the HTTP server, and runs them.
package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/capikit/capibox/internal/api"
	"github.com/capikit/capibox/internal/autodeploy"
	"github.com/capikit/capibox/internal/backup"
	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/crypto"
	"github.com/capikit/capibox/internal/dnscert"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/drain"
	"github.com/capikit/capibox/internal/events"
	"github.com/capikit/capibox/internal/firewall"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/infra/supply"
	"github.com/capikit/capibox/internal/jobs"
	"github.com/capikit/capibox/internal/netguard"
	"github.com/capikit/capibox/internal/orchestrator"
	"github.com/capikit/capibox/internal/routing"
	"github.com/capikit/capibox/internal/runconfig"
	"github.com/capikit/capibox/internal/store"
	"github.com/capikit/capibox/internal/templates"
	"github.com/capikit/capibox/internal/ui"
	"github.com/capikit/capibox/internal/update"
)

// Version is set at build time with -ldflags "-X github.com/capikit/capibox/internal/app.Version=...".
var Version = "dev"

// App holds every long-lived component.
type App struct {
	Cfg   *config.Config
	Log   *slog.Logger
	Store *store.Store
	Vault *crypto.Vault
	// Containers, Orchestrator and Jobs are nil when containers are
	// unavailable.
	Containers   container.Engine
	Orchestrator *orchestrator.Orchestrator
	Jobs         *jobs.Runner
	Infra        *infra.Manager
	// Templates are the ready structures containers are made from.
	Templates *templates.Shelf
	Routes    *routing.Router
	// Access writes the access log of the domains.
	Access *routing.AccessLog
	// Events records what happens to each resource.
	Events *events.Recorder
	// Backups makes copies of the whole server, on a schedule or on request.
	Backups *backup.Manager
	// DNSCert keeps the certificate proved through DNS (HTTPS on a private
	// network).
	DNSCert *dnscert.Manager
	// Work counts what a stop waits for.
	Work *drain.Work

	// Ports 443 and 80 opened for the DNS name (see privateListeners): bound,
	// and served once there is a handler.
	privMu        sync.Mutex
	privTried     bool
	privErr       error // why 443 did not open
	privPort      string
	privHTTPS     net.Listener
	privHTTP      net.Listener
	privServers   []*http.Server
	publicHandler http.Handler
}

// NewLogger builds the process logger.
func NewLogger(cfg *config.Config) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

// OpenStore connects to the database and applies migrations when enabled.
func OpenStore(ctx context.Context, cfg *config.Config, log *slog.Logger, migrate bool) (*store.Store, error) {
	st, err := store.Open(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		return nil, err
	}
	if migrate {
		applied, err := st.Migrate(ctx)
		if err != nil {
			st.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
		if len(applied) > 0 {
			log.Info("migrations applied", "names", applied)
		}
		if newer, err := st.NewerMigrations(ctx); err == nil && len(newer) > 0 {
			log.Warn("a newer release changed this database; what it added is not used by this version. Update again when you can", "migrations", newer)
		}
	}
	return st, nil
}

// New wires the program.
func New(ctx context.Context, cfg *config.Config) (_ *App, err error) {
	log := NewLogger(cfg)
	// Every address somebody else chooses (a list to fetch, a registry, a
	// container to call) is asked for through this policy: loopback, metadata
	// and private ranges are refused unless the configuration opens them.
	if err := netguard.Configure(netguard.Config{AllowPrivate: cfg.OutboundAllowPrivate, Allow: cfg.OutboundAllow, Served: servedPorts(cfg)}); err != nil {
		return nil, err
	}
	st, err := OpenStore(ctx, cfg, log, cfg.AutoMigrate)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			st.Close()
		}
	}()
	a := &App{Cfg: cfg, Log: log, Store: st, Work: &drain.Work{}, Events: events.New(st, log)}
	if a.Vault, err = OpenVault(ctx, cfg, st, log); err != nil {
		return nil, err
	}
	if err := systemWorkspace(ctx, cfg, st, log); err != nil {
		return nil, err
	}
	if a.Containers, err = containerEngine(cfg, log); err != nil {
		return nil, err
	}

	refs := runconfig.New()
	var dialer routing.Dialer = routing.NoServices{}
	if a.Containers != nil {
		a.Orchestrator = orchestrator.New(st, a.Containers, log)
		a.Orchestrator.UseConfig(refs)
		a.Orchestrator.UseEvents(a.Events)
		a.Jobs = jobs.New(st, a.Containers, log)
		a.Jobs.UseConfig(refs)
		a.Jobs.UseEvents(a.Events)
		a.Jobs.UseWork(a.Work)
		dialer = a.Orchestrator
	}
	a.Routes = routing.New(nil, dialer, log)
	a.Routes.UseEvents(a.Events)
	a.Access = routing.NewAccessLog(st, time.Duration(cfg.AccessLogDays)*24*time.Hour)
	a.Routes.UseAccessLog(a.Access)
	// The firewalls: lists fetched through the outbound guard, kept on disk
	// between runs.
	guard := firewall.NewGuard(&firewall.Keeper{Client: netguard.Client(30 * time.Second), Dir: filepath.Join(cfg.DataDir, "firewall"), Log: log})
	a.Routes.UseGuard(guard)
	if a.Templates, err = templateShelf(cfg, log); err != nil {
		return nil, err
	}
	im := &infra.Manager{Store: st, Orch: a.Orchestrator, Jobs: a.Jobs, Routes: a.Routes, Firewall: guard, Vault: a.Vault, Config: refs, Recorder: a.Events,
		Engine: a.Containers, Builder: builderFor(a.Containers, st, refs), Work: a.Work, Templates: a.Templates.Files,
		ImageGC:         supply.ImageGC{HighPercent: cfg.ImageGCHigh, LowPercent: cfg.ImageGCLow, Every: cfg.ImageGCInterval},
		VolumeUploadMax: int64(max(cfg.VolumeUploadMaxMB, 0)) << 20, BuildContextMax: int64(max(cfg.BuildContextMaxMB, 0)) << 20}
	if ports, err := routing.ParseTCPPorts(cfg.TCPPorts); err == nil {
		im.TCPPorts = ports
	}
	a.Infra = im
	a.Routes.SetSource(im.WaysIn())
	// Containers and jobs read secrets, configs and registry logins through
	// the manager.
	refs.Use(im.Workloads(), im.Supply())
	if a.Orchestrator != nil {
		// Domains reach services of one's own (chosen by label) through the
		// manager, and new copies are found by those services' names.
		a.Routes.SetDialer(im.Workloads())
		a.Orchestrator.UseAliases(func(s domain.Service) []string { return im.Workloads().ServiceAliases(context.Background(), s) })
		a.Orchestrator.UseLeaving(a.Routes.Renew)
	}
	if n := builtIn(a.Containers); n != nil {
		n.BeforePull = im.Supply().BeforePull(log)
	}
	if err := st.FailBuildingImages(ctx); err != nil {
		log.Warn("image builds", "error", err)
	}
	a.Backups = a.backups()
	a.DNSCert = a.setupDNSCert(ctx)
	return a, nil
}

// templateShelf holds the templates of containers: the official list, which
// is kept outside the binary, and the server's own files.
func templateShelf(cfg *config.Config, log *slog.Logger) (*templates.Shelf, error) {
	src, err := templates.NewSource(cfg.TemplatesSource)
	if err != nil {
		return nil, err
	}
	key, err := update.Program.PublicKey(cfg.TemplatesPublicKey)
	if err != nil {
		return nil, fmt.Errorf("templates.public_key: %w", err)
	}
	s := &templates.Shelf{Dir: filepath.Join(cfg.DataDir, "templates"), Source: src, Key: key, Log: log}
	s.Load()
	return s, nil
}

// Run starts everything and serves until sig ends.
func (a *App) Run(sig context.Context) error {
	// sig ends when the server is asked to stop. Its parts run on a context
	// of their own, so they keep working while it waits for what is under way:
	// containers are looked after, requests are still answered.
	ctx, stopAll := context.WithCancel(context.WithoutCancel(sig))
	defer stopAll()
	defer a.Store.Close()
	spa, err := ui.NewSPA()
	if err != nil {
		return err
	}
	var certs *certReloader
	if a.Cfg.TLSCertFile != "" || a.Cfg.TLSKeyFile != "" {
		if certs, err = newCertReloader(a.Cfg.TLSCertFile, a.Cfg.TLSKeyFile); err != nil {
			return err
		}
	}
	acmeCerts := a.setupRouteTLS(certs)
	if err := a.Routes.Reload(ctx); err != nil {
		a.Log.Warn("domains: load", "error", err)
	}
	a.startParts(ctx)
	a.startBackups(ctx)
	defer a.Backups.Stop()

	closing := make(chan struct{})
	var srv *api.Server
	manifests := a.manifests(func() *api.Server { return srv })
	updates := a.updates(ctx)
	srv = api.New(api.Deps{Store: a.Store, Log: a.Log, SecureCookies: a.Cfg.SecureCookies, Work: a.Work, PanelHost: a.panelHost,
		SecurePanel: securePanel(a.Cfg), Version: Version, SPA: spa, TrustedProxies: a.Cfg.TrustedProxies, Containers: a.Containers, Infra: a.Infra,
		ContainerNote: containerNote(a.Containers), Paused: a.Cfg.Paused, Closing: closing, Updates: updates, AutoUpdate: a.autoUpdates(ctx, updates),
		Backups: a.Backups, HTTPS: a.DNSCert, Manifests: manifests, MCP: a.Cfg.MCPEnabled, MCPOrigins: a.Cfg.MCPAllowedOrigins,
		LegalOperator: a.Cfg.LegalOperator, LegalContact: a.Cfg.LegalContact})
	panel := srv.Handler()
	// The visitor's address (from a trusted proxy's X-Forwarded-For) is
	// known before the domains: their access log and containers see it.
	handler := srv.RealIP(a.Routes.Wrap(panel))
	if manifests != nil && !a.Cfg.Paused {
		go manifests.Run(ctx)
	}
	go a.keepCtlFile(ctx, certs != nil)
	public, err := a.publicServers(handler)
	if err != nil {
		return err
	}
	if acmeCerts != nil {
		go acmeCerts.Run(ctx)
	}
	a.privMu.Lock()
	a.publicHandler = handler
	a.privMu.Unlock()
	a.privateListeners()
	if !a.Cfg.Paused { // the name stays with the server this is a copy of
		go a.DNSCert.Run(ctx)
	}
	own := &http.Server{
		Addr:              net.JoinHostPort(a.Cfg.Address, a.Cfg.Port),
		Handler:           a.httpsRedirect(ownPortHandler(srv.RealIP(panel), handler, routesOnOwnPort(a.Cfg), a.Routes.PanelHost)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	failed, err := a.serveOwnPort(ctx, own, certs)
	if err != nil {
		return err
	}
	select {
	case <-sig.Done():
	case err := <-failed:
		return err
	}

	a.finishWork(ctx)
	stopAll()
	a.Log.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	close(closing)
	a.privMu.Lock()
	public = append(public, a.privServers...)
	a.privMu.Unlock()
	for _, p := range append(public, own) {
		_ = p.Shutdown(shutCtx)
	}
	return nil
}

// startParts starts what works by itself: containers and their schedules, who
// may come in, the ports they publish and the upkeep of images and volumes.
func (a *App) startParts(ctx context.Context) {
	a.Events.Start(ctx)
	go a.Access.Run(ctx)
	if a.Orchestrator != nil {
		a.Orchestrator.Start(ctx)
	}
	if a.Jobs != nil {
		a.Jobs.Start(ctx)
	}
	a.Infra.LoadFirewall(ctx, 5*time.Second, func(err error) {
		a.Log.Error("firewalls: not loaded; every visitor is refused until they are", "error", err)
	})
	go a.Infra.Firewall.Keeper.Run(ctx)
	if ports, err := routing.ParseTCPPorts(a.Cfg.TCPPorts); err != nil {
		a.Log.Warn("containers cannot publish ports", "error", err)
	} else if ports.Min > 0 {
		a.Routes.ServeTCP(ctx, a.Cfg.TCPHost, ports)
	}
	if !a.Cfg.Paused {
		go a.Templates.Run(ctx)
	}
	go a.maintenance(ctx)
	a.Infra.Supply().StartImageGC(ctx, a.Log)
	a.Infra.Supply().StartVolumeLimits(ctx)
}

// serveOwnPort opens capibox's own port. failed says why it stopped being
// served, if it does.
func (a *App) serveOwnPort(ctx context.Context, srv *http.Server, certs *certReloader) (failed <-chan error, err error) {
	ln, err := listen(srv.Addr, a.Log)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", srv.Addr, err)
	}
	refuseInherited(ctx, a.Log)
	scheme := "http://"
	if certs != nil {
		srv.TLSConfig, scheme = certs.config(), "https://"
	} else {
		// Without a certificate of its own the port answers HTTP and HTTPS:
		// the DNS certificate, when there is one, serves the second.
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: a.DNSCert.GetCertificate, NextProtos: []string{"h2", "http/1.1"}}
		ln = newDualListener(ln, srv.TLSConfig)
	}
	stopped := make(chan error, 1)
	go func() {
		a.Log.Info("capibox is running", "url", scheme+srv.Addr, "database", a.Store.Driver(), "config", a.Cfg.File, "version", Version)
		var err error
		if certs != nil {
			err = srv.ServeTLS(ln, "", "")
		} else {
			err = srv.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			stopped <- err
		}
	}()
	return stopped, nil
}

// finishWork is the first part of stopping: nothing new starts, and the server
// waits for the runs of jobs, the image builds and the containers that run
// once, up to drain_timeout, while it goes on answering. A restart or an
// update then cuts nothing short that could finish in that time. A second
// signal, or an administrator's "restart now" (POST /restart/now), ends the
// wait at once. Kept containers are not touched: they run while it is away.
func (a *App) finishWork(ctx context.Context) {
	if a.Jobs != nil {
		a.Jobs.Leaving(ctx) // schedules wait for the server to be back
		defer a.Jobs.Leaving(ctx)
	}
	a.Work.Drain()
	again := make(chan os.Signal, 1)
	signal.Notify(again, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(again)
	a.Work.Wait(a.Log, a.Cfg.DrainTimeout, again)
}

func (a *App) maintenance(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_ = a.Store.PurgeExpiredSessions(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// manifests watches the folder of files that are applied when they change;
// nil when it is turned off. srv is the API they go through, once it is there.
func (a *App) manifests(srv func() *api.Server) *autodeploy.Watcher {
	if a.Cfg.ManifestsDir == "" {
		return nil
	}
	return &autodeploy.Watcher{Dir: a.Cfg.ManifestsDir, Log: a.Log, Workspaces: a.Store.AllWorkspaces,
		Apply: func(ctx context.Context, ws domain.Workspace, objs []resource.Object) ([]string, error) {
			return applyManifest(ctx, a.Store, srv(), ws, objs)
		}}
}

// backupSetting is the instance setting holding the backup schedule and
// retention chosen in the panel.
const backupSetting = "backup"

// startBackups makes them on the schedule. What an administrator chose in the
// panel wins over the configuration file, which only gives the values a new
// server starts with.
func (a *App) startBackups(ctx context.Context) {
	schedule := a.Cfg.BackupSchedule
	if raw, err := a.Store.Setting(ctx, backupSetting); err == nil {
		var set backup.Settings
		if json.Unmarshal([]byte(raw), &set) == nil && set.Validate() == nil {
			schedule, a.Backups.Keep, a.Backups.KeepDays = set.Schedule, set.Keep, set.KeepDays
		}
	}
	a.Backups.Persist = func(ctx context.Context, set backup.Settings) error {
		raw, err := json.Marshal(set)
		if err != nil {
			return err
		}
		return a.Store.SetSetting(ctx, backupSetting, string(raw))
	}
	if err := a.Backups.Start(schedule); err != nil {
		a.Log.Warn("backups are not scheduled", "error", err)
	}
}
