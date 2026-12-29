package runconfig

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
)

// fakeLogins holds registry logins by workspace.
type fakeLogins map[string][]Registry

func (f fakeLogins) Registries(_ context.Context, ws string) ([]Registry, error) { return f[ws], nil }

const secret = "s3cr3t-value"

// fakeSources holds secrets and configs by workspace and "kind/name".
type fakeSources map[string]map[string]Source

func (f fakeSources) Source(_ context.Context, ws, kind, name string) (Source, error) {
	if s, ok := f[ws][kind+"/"+name]; ok {
		return s, nil
	}
	return Source{}, domain.ErrNotFound
}

func setup() (*Resolver, fakeLogins) {
	logins := fakeLogins{}
	r := New()
	r.Use(fakeSources{"ws": {"secret/main-db": {Data: map[string]string{"password": secret, "port": "5432"}, Version: 1}}}, logins)
	return r, logins
}

func TestApplyResolvesIntoACopy(t *testing.T) {
	r, _ := setup()
	ctx := context.Background()
	env := map[string]string{"MODE": "prod"}
	cfg := Config{
		SecretEnv: map[string]domain.SecretRef{"DB_PASSWORD": {Secret: "main-db", Key: "password"}, "DB_PORT": {Secret: "main-db", Key: "port"}},
		Files: []domain.ConfigFile{
			{Path: "/etc/app.conf", Content: "level=info"},
			{Path: "/run/secrets/db", Secret: "main-db", Key: "password"},
		},
	}
	s := container.Spec{Env: env}
	if err := Apply(ctx, r, "ws", cfg, &s); err != nil {
		t.Fatal(err)
	}
	if s.Env["DB_PASSWORD"] != secret || s.Env["DB_PORT"] != "5432" || s.Env["MODE"] != "prod" {
		t.Fatalf("env: %v", s.Env)
	}
	if _, leaked := env["DB_PASSWORD"]; leaked {
		t.Fatal("the caller's env map must never receive a secret value")
	}
	if string(s.Files["/run/secrets/db"]) != secret || s.FileModes["/run/secrets/db"] != 0o400 ||
		string(s.Files["/etc/app.conf"]) != "level=info" || s.FileModes["/etc/app.conf"] != 0o644 {
		t.Fatalf("files: %v %v", s.Files, s.FileModes)
	}
	// The spec as JSON (what engines persist and show) has no file contents.
	raw, _ := json.Marshal(s)
	if strings.Contains(string(raw), "level=info") {
		t.Fatalf("file contents in the spec's JSON: %s", raw)
	}
}

func TestErrorsNameNoValues(t *testing.T) {
	r, _ := setup()
	ctx := context.Background()
	for _, cfg := range []Config{
		{SecretEnv: map[string]domain.SecretRef{"X": {Secret: "main-db", Key: "nope"}}},
		{SecretEnv: map[string]domain.SecretRef{"X": {Secret: "missing", Key: "password"}}},
	} {
		err := r.Check(ctx, "ws", cfg)
		if err == nil {
			t.Fatalf("%+v should fail", cfg)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error reveals a value: %v", err)
		}
		if err := Apply(ctx, r, "ws", cfg, &container.Spec{}); err == nil {
			t.Fatal("apply should fail too")
		}
	}
	// Another workspace cannot read it.
	if err := r.Check(ctx, "other", Config{SecretEnv: map[string]domain.SecretRef{"X": {Secret: "main-db", Key: "password"}}}); err == nil {
		t.Fatal("a secret of another workspace was resolved")
	}
	// Without a resolver only plain files work.
	if err := Apply(ctx, nil, "ws", Config{Files: []domain.ConfigFile{{Path: "/a", Content: "x"}}}, &container.Spec{}); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, nil, "ws", Config{SecretEnv: map[string]domain.SecretRef{"X": {Secret: "main-db", Key: "password"}}}, &container.Spec{}); err == nil {
		t.Fatal("a nil resolver resolved a secret")
	}
}

func TestDigestFollowsVersionsNotValues(t *testing.T) {
	r, _ := setup()
	src := r.src.(fakeSources)
	ctx := context.Background()
	cfg := Config{SecretEnv: map[string]domain.SecretRef{"P": {Secret: "main-db", Key: "password"}}}
	d1, err := r.Digest(ctx, "ws", cfg)
	if err != nil || d1 == "" {
		t.Fatalf("digest: %q %v", d1, err)
	}
	if d, _ := r.Digest(ctx, "ws", cfg); d != d1 {
		t.Fatal("digest is not stable")
	}
	src["ws"]["secret/main-db"] = Source{Data: map[string]string{"password": "new"}, Version: 2}
	d2, _ := r.Digest(ctx, "ws", cfg)
	if d2 == d1 {
		t.Fatal("editing the secret must change the digest")
	}
	if strings.Contains(d2, "new") {
		t.Fatal("the digest holds a value")
	}
	if d, _ := r.Digest(ctx, "ws", Config{}); d != "" {
		t.Fatal("no configuration, no digest")
	}
	if _, err := r.Digest(ctx, "ws", Config{SecretEnv: map[string]domain.SecretRef{"P": {Secret: "gone", Key: "k"}}}); err == nil || !strings.Contains(err.Error(), `no secret named "gone"`) {
		t.Fatalf("missing secret: %v", err)
	}
	if _, err := New().Digest(ctx, "ws", cfg); err == nil {
		t.Fatal("a resolver without sources resolved a secret")
	}
}
