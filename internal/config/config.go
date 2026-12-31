// Package config loads runtime configuration with viper. Values come from,
// in order of precedence: command-line flags, CAPIBOX_* environment
// variables, a YAML config file (capibox.yaml) and the defaults below.
package config

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// Config holds every runtime setting of the program.
type Config struct {
	Address string
	Port    string
	DataDir string

	DBDriver string // sqlite | postgres | mysql
	DBDSN    string
	// MasterKeyFile names a file with the master key; the key itself is never
	// part of the configuration.
	MasterKeyFile string

	SecureCookies bool
	// SecureCookiesSet: secure_cookies was set in the file or the
	// environment. When it was not, requests for public_host (served over
	// HTTPS) get Secure cookies anyway.
	SecureCookiesSet bool
	LogFormat        string // text | json
	LogLevel         string

	// AccessLogDays is how long the access log is kept.
	AccessLogDays int
	// TCPPorts is the range of server ports containers may publish
	// ("30000-30999"; empty: none) and TCPHost the address they listen on.
	TCPPorts string
	TCPHost  string
	// DrainTimeout is how long a stop waits for job runs, image builds and
	// one-off containers to finish.
	DrainTimeout time.Duration
	DockerHost   string // unix:///var/run/docker.sock or tcp://host:2375
	// ContainerEngine is what runs the containers: auto | builtin | docker | off.
	ContainerEngine string
	// ImageGCHigh and ImageGCLow are the disk use (percent) at which the
	// built-in engine starts and stops removing unused images (0: off);
	// ImageGCInterval is how often it checks.
	ImageGCHigh     int
	ImageGCLow      int
	ImageGCInterval time.Duration
	// DefaultMemoryMB: what a container without a memory limit may use
	// (auto, off or megabytes; container.DefaultMemory).
	DefaultMemoryMB string
	// VolumeUploadMaxMB is the largest file one upload writes into a volume.
	VolumeUploadMaxMB int
	// BuildContextMaxMB caps an uploaded build context, sent and unpacked.
	BuildContextMaxMB int
	AutoMigrate       bool
	// Paused: nothing starts by itself (a copy of a server, opened to look at).
	Paused bool
	// TemplatesSource is where the list of templates is downloaded from (an
	// https address or a folder), and TemplatesPublicKey the key it is signed
	// with when it is not capibox's own.
	TemplatesSource    string
	TemplatesPublicKey string
	// UpdateCheck looks up new releases on GitHub (twice a day).
	UpdateCheck bool
	// UpdateRepository is the GitHub repository releases come from.
	UpdateRepository string
	// UpdatePublicKey is the minisign key another repository signs its
	// releases with; the official one's comes in the binary.
	UpdatePublicKey string
	// UpdateRequestFile, set by the systemd installer, is where the app asks the
	// root updater for a version; without it the app only reports updates.
	UpdateRequestFile string
	// UpdateAPIURL and UpdateDownloadURL point at GitHub by default; a mirror or
	// GitHub Enterprise serving the same paths can stand in.
	UpdateAPIURL      string
	UpdateDownloadURL string
	// UpdateAuto (notify | auto) and UpdateAutoSchedule (a cron line) are the
	// automatic update setting a server starts with; the panel's choice wins.
	UpdateAuto         string
	UpdateAutoSchedule string

	// TLSCertFile and TLSKeyFile make capibox local run HTTPS itself.
	TLSCertFile string
	TLSKeyFile  string

	// HTTPAddr and HTTPSAddr are the public listeners for the domains (:80, :443).
	HTTPAddr  string
	HTTPSAddr string
	// RoutesOwnPort: whether domains also answer on capibox's own port
	// ("auto", "always", "never").
	RoutesOwnPort string
	// PublicHost is capibox's own domain on the public listeners.
	PublicHost string
	// ACMEEnabled requests certificates for domains with tls auto.
	ACMEEnabled   bool
	ACMEEmail     string
	ACMEDirectory string

	// MCPEnabled serves the control MCP endpoint (/api/v1/mcp) for external agents.
	MCPEnabled bool
	// TrustedProxies are the reverse proxies whose X-Forwarded-For counts.
	TrustedProxies []string
	// OutboundAllowPrivate and OutboundAllow open private ranges and chosen
	// addresses to outbound connections (internal/netguard).
	OutboundAllowPrivate bool
	OutboundAllow        []string
	// MCPAllowedOrigins lists browser origins allowed to call /api/v1/mcp.
	MCPAllowedOrigins []string

	// Backups (internal/backup): cron schedule (empty: off), how many to keep,
	// where they go, and whether named volumes are included.
	BackupSchedule string
	// LegalOperator and LegalContact name who runs the server, in its terms
	// of use and privacy notice.
	LegalOperator, LegalContact string
	// CtlFile writes data_dir/ctl.yaml for capibox on the server.
	CtlFile bool
	// ManifestsDir is the folder applied automatically ("" when turned off).
	ManifestsDir  string
	BackupKeep    int
	BackupDir     string
	BackupVolumes bool
	BackupImages  bool

	// File is the config file that was read, if any.
	File string
}

// New creates a viper instance with defaults and environment binding.
// Flags are bound to it by the commands; ReadFile adds the config file.
func New() *viper.Viper {
	v := viper.New()
	for _, k := range Keys {
		v.SetDefault(k.Name, k.Default)
	}
	v.SetEnvPrefix("CAPIBOX")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	emptyEnv(v)
	return v
}

// emptyEnv takes the variables that are there with nothing in them, for the
// settings where that means none: viper passes over an empty one.
func emptyEnv(v *viper.Viper) {
	for _, k := range Keys {
		if value, set := os.LookupEnv(EnvName(k.Name)); k.Empty && set && value == "" {
			v.Set(k.Name, "")
		}
	}
}

// ReadFile loads configFile, or the one FindFile finds, and the environment
// file beside it (EnvFileName). A missing file is only an error when it was
// named explicitly.
func ReadFile(v *viper.Viper, configFile string) error {
	if configFile == "" {
		if configFile = FindFile(); configFile == "" {
			return nil
		}
	}
	v.SetConfigFile(configFile)
	if err := v.ReadInConfig(); err != nil {
		return err
	}
	if err := loadEnvFile(v); err != nil {
		return err
	}
	emptyEnv(v)
	return nil
}

// FindFile searches for capibox.yaml in the current directory, the user
// config directory and /etc/capibox, then for config.yaml in the install
// prefix of the binary (/opt/capibox/config.yaml). It gives "" when there
// is none.
func FindFile() string {
	// Look for the file by its full name: viper's own search also accepts a
	// file called just "capibox", which is the binary itself when it is run
	// from its own folder (./capibox server start).
	dirs := []string{"."}
	if dir, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(dir, "capibox"))
	}
	dirs = append(dirs, "/etc/capibox")
	// An installed binary (<prefix>/bin/capibox) finds <prefix>/config.yaml,
	// so admin commands on the server need no --config.
	if exe, err := os.Executable(); err == nil {
		if exe, err = filepath.EvalSymlinks(exe); err == nil && filepath.Base(filepath.Dir(exe)) == "bin" {
			dirs = append(dirs, filepath.Dir(filepath.Dir(exe)))
		}
	}
	for _, d := range dirs {
		for _, name := range []string{"capibox.yaml", "capibox.yml", "config.yaml"} {
			if name == "config.yaml" && d != dirs[len(dirs)-1] {
				continue
			}
			if st, err := os.Stat(filepath.Join(d, name)); err == nil && st.Mode().IsRegular() {
				return filepath.Join(d, name)
			}
		}
	}
	return ""
}

// BindServeFlags registers the flags of the serve command and binds them.
func BindServeFlags(v *viper.Viper, fs *pflag.FlagSet) {
	fs.String("address", "127.0.0.1", "address to listen on")
	fs.String("port", "7171", "port to listen on")
	fs.String("data-dir", "", "directory for the SQLite database and files (default: /opt/capibox/data for root, ~/.capibox/data for anyone else)")
	fs.Bool("paused", false, "start nothing by itself (containers, scheduled jobs, automatic backups and updates): to look at a copy of a server")
	fs.String("container-engine", "auto", "engine that runs the containers: auto (built-in when the kernel allows it), builtin, docker or off")
	fs.String("http-addr", "", "public HTTP listener for the domains, e.g. :80")
	fs.String("https-addr", "", "public HTTPS listener for the domains, e.g. :443")
	fs.String("master-key-file", "", "file holding the master key (default: $CAPIBOX_MASTER_KEY or $CAPIBOX_MASTER_KEY_FILE)")
	_ = v.BindPFlag("address", fs.Lookup("address"))
	_ = v.BindPFlag("port", fs.Lookup("port"))
	_ = v.BindPFlag("data_dir", fs.Lookup("data-dir"))
	_ = v.BindPFlag("paused", fs.Lookup("paused"))
	_ = v.BindPFlag("master_key_file", fs.Lookup("master-key-file"))
	_ = v.BindPFlag("container_engine", fs.Lookup("container-engine"))
	_ = v.BindPFlag("http_addr", fs.Lookup("http-addr"))
	_ = v.BindPFlag("https_addr", fs.Lookup("https-addr"))
}

// BindDBFlags registers database flags shared by every command.
func BindDBFlags(v *viper.Viper, fs *pflag.FlagSet) {
	fs.String("db-driver", "sqlite", "database driver: sqlite, postgres or mysql")
	fs.String("db-dsn", "", "database connection string (default: SQLite file in the data dir)")
	_ = v.BindPFlag("db.driver", fs.Lookup("db-driver"))
	_ = v.BindPFlag("db.dsn", fs.Lookup("db-dsn"))
}

// Load builds the Config from a viper instance.
func Load(v *viper.Viper) *Config {
	cfg := &Config{
		Address:              v.GetString("address"),
		TemplatesSource:      v.GetString("templates.source"),
		TemplatesPublicKey:   v.GetString("templates.public_key"),
		UpdateCheck:          v.GetBool("update.check"),
		UpdateRepository:     v.GetString("update.repository"),
		UpdatePublicKey:      v.GetString("update.public_key"),
		UpdateRequestFile:    v.GetString("update.request_file"),
		UpdateAPIURL:         strings.TrimRight(v.GetString("update.api_url"), "/"),
		UpdateDownloadURL:    strings.TrimRight(v.GetString("update.download_url"), "/"),
		UpdateAuto:           v.GetString("update.auto"),
		UpdateAutoSchedule:   v.GetString("update.auto_schedule"),
		Port:                 v.GetString("port"),
		DataDir:              strings.TrimSpace(v.GetString("data_dir")),
		MasterKeyFile:        v.GetString("master_key_file"),
		DBDriver:             strings.ToLower(v.GetString("db.driver")),
		DBDSN:                v.GetString("db.dsn"),
		SecureCookies:        v.GetBool("secure_cookies"),
		LogFormat:            v.GetString("log.format"),
		LogLevel:             v.GetString("log.level"),
		AccessLogDays:        v.GetInt("routes.access_log_days"),
		TCPPorts:             v.GetString("routes.tcp_ports"),
		TCPHost:              v.GetString("routes.tcp_host"),
		DrainTimeout:         v.GetDuration("drain_timeout"),
		DockerHost:           v.GetString("docker_host"),
		ContainerEngine:      v.GetString("container_engine"),
		ImageGCHigh:          v.GetInt("containers.image_gc_high"),
		ImageGCLow:           v.GetInt("containers.image_gc_low"),
		ImageGCInterval:      v.GetDuration("containers.image_gc_interval"),
		DefaultMemoryMB:      v.GetString("containers.default_memory_mb"),
		VolumeUploadMaxMB:    v.GetInt("containers.volume_upload_max_mb"),
		AutoMigrate:          v.GetBool("auto_migrate"),
		Paused:               v.GetBool("paused"),
		File:                 v.ConfigFileUsed(),
		TLSCertFile:          v.GetString("tls.cert_file"),
		TLSKeyFile:           v.GetString("tls.key_file"),
		HTTPAddr:             strings.TrimSpace(v.GetString("http_addr")),
		RoutesOwnPort:        strings.TrimSpace(v.GetString("routes.own_port")),
		HTTPSAddr:            strings.TrimSpace(v.GetString("https_addr")),
		PublicHost:           strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v.GetString("public_host"))), "."),
		ACMEEnabled:          v.GetBool("acme.enabled"),
		ACMEEmail:            strings.TrimSpace(v.GetString("acme.email")),
		ACMEDirectory:        strings.TrimSpace(v.GetString("acme.directory")),
		MCPEnabled:           v.GetBool("mcp.enabled"),
		TrustedProxies:       list(v.GetStringSlice("trusted_proxies")),
		MCPAllowedOrigins:    list(v.GetStringSlice("mcp.allowed_origins")),
		OutboundAllowPrivate: v.GetBool("outbound.allow_private"),
		OutboundAllow:        list(v.GetStringSlice("outbound.allow")),
		BackupSchedule:       strings.TrimSpace(v.GetString("backup.schedule")),
		ManifestsDir:         strings.TrimSpace(v.GetString("manifests.dir")),
		CtlFile:              v.GetBool("ctl_file"),
		LegalOperator:        strings.TrimSpace(v.GetString("legal.operator")),
		LegalContact:         strings.TrimSpace(v.GetString("legal.contact")),
		BackupKeep:           v.GetInt("backup.keep"),
		BackupDir:            strings.TrimSpace(v.GetString("backup.dir")),
		BackupVolumes:        v.GetBool("backup.volumes"),
		BackupImages:         v.GetBool("backup.images"),
		BuildContextMaxMB:    v.GetInt("containers.build_context_max_mb"),
	}
	if cfg.DataDir == "" {
		cfg.DataDir = defaultDataDir(os.Geteuid(), os.UserHomeDir)
	}
	cfg.DataDir = absolute(cfg.DataDir)
	switch strings.ToLower(cfg.ManifestsDir) {
	case "":
		cfg.ManifestsDir = filepath.Join(cfg.DataDir, "manifests")
	case "off", "false", "none", "-":
		cfg.ManifestsDir = ""
	default:
		cfg.ManifestsDir = absolute(cfg.ManifestsDir)
	}
	if cfg.BackupDir == "" {
		cfg.BackupDir = filepath.Join(cfg.DataDir, "backups")
	}
	cfg.BackupDir = absolute(cfg.BackupDir)
	if cfg.BackupKeep <= 0 {
		cfg.BackupKeep = 7
	}
	_, inEnv := os.LookupEnv("CAPIBOX_SECURE_COOKIES")
	cfg.SecureCookiesSet = v.InConfig("secure_cookies") || inEnv
	if cfg.TLSCertFile != "" {
		cfg.SecureCookies = true
	}
	// Automatic HTTPS needs public listeners: the standard ports unless set.
	if cfg.ACMEEnabled && cfg.HTTPAddr == "" && cfg.HTTPSAddr == "" {
		cfg.HTTPAddr, cfg.HTTPSAddr = ":80", ":443"
	}
	// The low threshold sits below the high one (else every check would
	// remove one image and stop).
	if cfg.ImageGCHigh > 100 {
		cfg.ImageGCHigh = 100
	}
	if cfg.ImageGCHigh > 0 && (cfg.ImageGCLow <= 0 || cfg.ImageGCLow >= cfg.ImageGCHigh) {
		cfg.ImageGCLow = max(cfg.ImageGCHigh-5, 1)
	}
	if cfg.AccessLogDays <= 0 {
		cfg.AccessLogDays = 14
	}
	if cfg.DBDSN == "" && cfg.DBDriver == "sqlite" {
		cfg.DBDSN = "file:" + filepath.Join(cfg.DataDir, "capibox.db") +
			"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)"
	}
	return cfg
}

// list accepts a YAML list or a comma-separated environment value.
func list(in []string) []string {
	var out []string
	for _, s := range in {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// absolute writes a folder from the root of the disk. What unpacks an image, or
// runs in another place, does not start from the folder that the server did.
func absolute(dir string) string {
	if full, err := filepath.Abs(dir); err == nil {
		return full
	}
	return dir
}

// defaultDataDir is where a server keeps its data when data_dir is not set:
// /opt/capibox/data for root (where capibox local install puts everything),
// ~/.capibox/data for anyone else (beside ~/.capibox/bin, where
// install.sh puts capibox).
func defaultDataDir(euid int, home func() (string, error)) string {
	if euid == 0 {
		return "/opt/capibox/data"
	}
	h, err := home()
	if err != nil || h == "" {
		return "data"
	}
	return filepath.Join(h, ".capibox", "data")
}
