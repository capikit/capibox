package workload

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/runconfig"
)

type secretsKey struct{}

// handOver is what a request may hand to programs: every secret, or some.
type handOver struct {
	all   bool
	names []string
}

// AllowSecrets marks ctx as coming from someone who may manage the
// workspace's secrets. Only they may make a container or job read a
// secret it did not read before: a container someone controls can reveal
// any value it is given, so this is as sensitive as seeing the secret.
// Without the mark (editors) existing references may be kept but none
// added. Configs are not secret.
func AllowSecrets(ctx context.Context) context.Context {
	return context.WithValue(ctx, secretsKey{}, handOver{all: true})
}

// AllowOnly marks ctx as allowed to hand over the secrets named and no other,
// whatever who asks may do: for files that others write, of a repository.
func AllowOnly(ctx context.Context, names []string) context.Context {
	return context.WithValue(ctx, secretsKey{}, handOver{names: append([]string{}, names...)})
}

type ownSecretKey struct{}

// AllowSecret marks ctx as allowed to read one secret: the one just made
// for the container that reads it, whose value nobody had.
func AllowSecret(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ownSecretKey{}, name)
}

// SecretsNeeded is the refusal of a change that makes a container or job
// read secrets it did not read, asked without the permission. It names them,
// so that whoever has the permission can be asked.
type SecretsNeeded struct {
	Secrets []string
	Named   bool // the request names what may be handed over (AllowOnly)
}

func (e *SecretsNeeded) Error() string {
	if e.Named {
		return fmt.Sprintf("it hands the secret %s to a program that did not read it, and the request does not name that secret among those the files may use", strings.Join(e.Secrets, ", "))
	}
	return fmt.Sprintf("reading the secret %s needs the permission to manage secrets (an owner or admin of the workspace)", strings.Join(e.Secrets, ", "))
}

// Unwrap keeps it a validation error for the API and the CLI.
func (e *SecretsNeeded) Unwrap() error { return domain.Invalid("secrets", e.Error()) }

// NeedSecrets refuses to hand over these secrets when ctx may not.
func NeedSecrets(ctx context.Context, names ...string) error {
	may, _ := ctx.Value(secretsKey{}).(handOver)
	if may.all {
		return nil
	}
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(may.names, n) })
	if len(names) == 0 {
		return nil
	}
	return &SecretsNeeded{Secrets: names, Named: may.names != nil}
}

// checkSecrets refuses new references without the permission and checks
// that every reference resolves.
func (m *Desk) checkSecrets(ctx context.Context, ws string, before, after []string, c runconfig.Config) error {
	had := map[string]bool{}
	for _, n := range before {
		had[n] = true
	}
	var added []string
	for _, n := range after {
		if name, ok := strings.CutPrefix(n, "secret/"); ok && !had[n] && name != ctx.Value(ownSecretKey{}) {
			added = append(added, name)
		}
	}
	if err := NeedSecrets(ctx, added...); err != nil {
		return err
	}
	if len(after) == 0 {
		return nil
	}
	if m.refs == nil {
		return domain.Invalid("env", "secrets and configs are unavailable on this server")
	}
	return m.refs.Check(ctx, ws, c)
}

func (m *Desk) checkRegistry(ctx context.Context, ws, image, name string) error {
	return m.refs.CheckRegistry(ctx, ws, image, name)
}
