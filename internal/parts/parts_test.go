// Package parts keeps the four parts of the infrastructure apart: each does
// one job and reaches the others only as allowed here, directly or through
// any other package.
package parts

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The packages of capibox are under root. What the tools of the family share is
// a library of its own: "capikit/containers" is github.com/capikit/containers.
const (
	root    = "github.com/capikit/capibox/internal/"
	library = "github.com/"
)

// path is the import path of a package named in parts.
func path(pkg string) string {
	if strings.HasPrefix(pkg, "capikit/") {
		return library + pkg
	}
	return root + pkg
}

var parts = []struct {
	name     string
	packages []string
	mayUse   []string
}{
	{"engine (runs containers)", []string{"container", "oci", "runc", "capikit/containers", "build", "runconfig", "infra/supply"}, nil},
	{"manager (keeps them running)", []string{"orchestrator", "jobs", "imagepull", "infra/workload"}, []string{"engine (runs containers)"}},
	{"gateway (receives visitors)", []string{"routing", "dnscert", "infra/gateway"}, nil},
	{"access (who may come in)", []string{"firewall", "capikit/auth", "infra/access"}, nil},
}

func TestPartsStayApart(t *testing.T) {
	owner := map[string]string{}
	for _, p := range parts {
		for _, pkg := range p.packages {
			owner[pkg] = p.name
		}
	}
	for _, p := range parts {
		for _, pkg := range p.packages {
			out, err := exec.Command("go", "list", "-deps", path(pkg)).Output()
			if err != nil {
				t.Fatalf("%s: %v", pkg, err)
			}
			for _, imp := range strings.Fields(string(out)) {
				name, ours := strings.CutPrefix(imp, root)
				if !ours {
					name = strings.TrimPrefix(imp, library)
				}
				o := owner[name]
				if o == "" && ours {
					top, _, _ := strings.Cut(name, "/")
					o = owner[top]
				}
				if o != "" && o != p.name && !slices.Contains(p.mayUse, o) {
					t.Errorf("%s: %s reaches %s, which belongs to %s", p.name, pkg, name, o)
				}
			}
		}
	}
}
