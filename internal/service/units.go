// Package service installs capibox as a systemd service under one folder,
// /opt/capibox, and manages it (capibox local ...). deploy/install.sh only
// puts the binary on the machine; the binary sets up the service, so the units
// always match it, and a computer that only sends commands to servers gets no
// service.
package service

import (
	"bytes"
	"net"
	"strings"
	"text/template"
)

// Layout is where everything lives. Deleting Prefix (plus the units, the key
// and the user, which uninstall --purge does) removes capibox completely.
type Layout struct {
	Prefix string // /opt/capibox
	User   string // the service's system user
	Units  string // /etc/systemd/system
	Link   string // /usr/local/bin/capibox, the one file outside Prefix on the PATH
}

// Default is where a server is installed.
var Default = Layout{Prefix: "/opt/capibox", User: "capibox", Units: "/etc/systemd/system", Link: "/usr/local/bin/capibox"}

func (l Layout) Bin() string           { return l.Prefix + "/bin/capibox" }
func (l Layout) Config() string        { return l.Prefix + "/config.yaml" }
func (l Layout) EnvFile() string       { return l.Prefix + "/capibox.env" }
func (l Layout) Data() string          { return l.Prefix + "/data" }
func (l Layout) Home() string          { return l.Prefix + "/home" }
func (l Layout) UpdateRequest() string { return l.Data() + "/update/request" }
func (l Layout) Unit() string          { return l.Units + "/capibox.service" }
func (l Layout) UpdatePath() string    { return l.Units + "/capibox-update.path" }
func (l Layout) Socket() string        { return l.Units + "/capibox.socket" }
func (l Layout) UpdateUnit() string    { return l.Units + "/capibox-update.service" }

// Master key locations: encrypted by systemd-creds, or root-only on systemd
// older than 250.
const (
	KeyEncrypted = "/etc/credstore.encrypted/capibox.master_key"
	KeyPlain     = "/etc/credstore/capibox.master_key"
	AppArmor     = "/etc/apparmor.d/opt.capibox.bin.capibox"
)

const capOn = "AmbientCapabilities=CAP_NET_BIND_SERVICE"

type unitData struct {
	Layout
	KeyLine, CapLine string
}

var unitTmpl = template.Must(template.New("unit").Parse(`[Unit]
Description=capibox, the containers of this server
Documentation=https://github.com/capikit/capibox
After=network-online.target capibox.socket
Wants=network-online.target capibox.socket

[Service]
Type=simple
User={{.User}}
Group={{.User}}
WorkingDirectory={{.Prefix}}
Environment=HOME={{.Home}}
Environment=CAPIBOX_MASTER_KEY_FILE=%d/master_key
# Updates approved in the panel are written here and installed by capibox-update.
Environment=CAPIBOX_UPDATE_REQUEST_FILE={{.UpdateRequest}}
# Secrets and overrides (CAPIBOX_*), kept out of config.yaml.
EnvironmentFile=-{{.EnvFile}}
{{.KeyLine}}
ExecStart={{.Bin}} local run --config {{.Config}}
Restart=on-failure
RestartSec=3
# Containers go on running while capibox restarts or is updated, and it takes
# them back when it starts: stopping the service stops only capibox itself.
KillMode=process
# On stop capibox first lets job runs and image builds finish (drain_timeout,
# 10 minutes unless changed); this is the most systemd waits for that.
TimeoutStopSec=900
# Lets capibox enforce container memory, CPU and process limits (cgroup v2).
Delegate=yes
LimitNOFILE=65536
# Only this capability, and only to listen on the public ports for domains; the
# service still runs as {{.User}}.
{{.CapLine}}
# Hardening that leaves containers working without root: they need user
# namespaces and mounts (so no RestrictNamespaces or SystemCallFilter), and the
# setuid helpers newuidmap/newgidmap to give containers their range of users (so
# no NoNewPrivileges).
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
ReadWritePaths={{.Data}} {{.Home}}

[Install]
WantedBy=multi-user.target
`))

var updatePathTmpl = template.Must(template.New("path").Parse(`[Unit]
Description=Install capibox updates approved in the panel

[Path]
PathExists={{.UpdateRequest}}
Unit=capibox-update.service

[Install]
WantedBy=multi-user.target
`))

// The service user cannot replace its own binary: the server writes the
// approved version to UpdateRequest, and this root unit installs it.
var updateUnitTmpl = template.Must(template.New("update").Parse(`[Unit]
Description=Install the capibox update approved in the panel
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart={{.Bin}} local recover --config {{.Config}} --request {{.UpdateRequest}} --restart capibox.service
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
`))

var appArmorTmpl = template.Must(template.New("apparmor").Parse(`# Lets capibox's built-in container engine create user namespaces.
abi <abi/4.0>,
include <tunables/global>

profile capibox {{.Bin}} flags=(unconfined) {
  userns,
  include if exists <local/capibox>
}
`))

// tryOutTmpl is the profile of a program somebody installed for themselves
// ("capibox local run"): AllowContainers.
var tryOutTmpl = template.Must(template.New("tryout").Parse(`# Lets capibox's built-in container engine create user namespaces.
# Written by "capibox local allow-containers"; "--remove" takes it out.
abi <abi/4.0>,
include <tunables/global>

profile "{{.Name}}" "{{.Bin}}" flags=(unconfined) {
  userns,
}
`))

func render(t *template.Template, d any) []byte {
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		panic(err) // the templates are fixed; a failure is a bug
	}
	return b.Bytes()
}

// Unit renders capibox.service. encrypted says where the master key is;
// publicPorts grants binding :80/:443.
func (l Layout) UnitFile(encrypted, publicPorts bool) []byte {
	d := unitData{Layout: l, KeyLine: "LoadCredential=master_key:" + KeyPlain,
		CapLine: "# " + capOn + "   (capibox local install --public-ports to listen on :80/:443)"}
	if encrypted {
		d.KeyLine = "LoadCredentialEncrypted=master_key:" + KeyEncrypted
	}
	if publicPorts {
		d.CapLine = capOn
	}
	return render(unitTmpl, d)
}

// The ports belong to this unit, not to the service: while capibox
// restarts (an update) they stay open, and whoever connects in those
// seconds waits for the new process instead of being refused.
var socketTmpl = template.Must(template.New("socket").Parse(`[Unit]
Description=capibox ports, kept open across restarts

[Socket]
{{range .Listen}}ListenStream={{.}}
{{end}}Backlog=4096
NoDelay=yes

[Install]
WantedBy=sockets.target
`))

// SocketFile renders capibox.socket for the addresses capibox
// listens on ("host:port" or ":port").
func (l Layout) SocketFile(addrs []string) []byte {
	var listen []string
	for _, a := range addrs {
		host, port, err := net.SplitHostPort(a)
		if err != nil || port == "" {
			continue
		}
		switch {
		case host == "":
			listen = append(listen, port)
		case strings.Contains(host, ":"):
			listen = append(listen, "["+host+"]:"+port)
		default:
			listen = append(listen, host+":"+port)
		}
	}
	return render(socketTmpl, struct{ Listen []string }{listen})
}

func (l Layout) UpdatePathFile() []byte { return render(updatePathTmpl, l) }
func (l Layout) UpdateUnitFile() []byte { return render(updateUnitTmpl, l) }
func (l Layout) AppArmorFile() []byte   { return render(appArmorTmpl, l) }

// HasPublicPorts reports whether an installed unit already grants the
// capability, so later installs keep it without --public-ports.
func HasPublicPorts(unit []byte) bool {
	for _, line := range bytes.Split(unit, []byte("\n")) {
		if string(bytes.TrimSpace(line)) == capOn {
			return true
		}
	}
	return false
}

// EnvTemplate is written once to capibox.env.
const EnvTemplate = `# Secrets for capibox, read by the systemd service. One VARIABLE=value per line.
# Any setting of config.yaml works here as CAPIBOX_ + the key in upper case with
# "." as "_", and wins over the file. After editing: sudo capibox local restart
#
# CAPIBOX_DB_DSN=postgres://capibox:password@db.example.com:5432/capibox
#
# The master key is not set here: it is kept encrypted by systemd-creds.
`
