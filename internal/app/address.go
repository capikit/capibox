package app

import "net/netip"

// panelHost is the panel's own domain now: the one that leads to it in the
// system workspace, or public_host. Empty without one.
func (a *App) panelHost() string { return a.Routes.PanelDomain() }

// onlyHere reports whether an address listened on is open to this machine
// alone.
func onlyHere(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && ip.IsLoopback())
}
