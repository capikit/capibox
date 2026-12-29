//go:build upstream

// Package upstream only names the runc release this build embeds, in a go.mod
// of its own, where Dependabot sees it and proposes the next one. Nothing here
// is compiled into capibox.
package upstream

import _ "github.com/opencontainers/runc/types"
