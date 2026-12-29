package workload

import (
	"context"
	"fmt"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/resource"
)

// LoginView is how to open what a container runs (a database), with the
// password: what a program that is not a container of the workspace needs.
type LoginView struct {
	Type     string `json:"type"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user,omitempty"`
	Database string `json:"database,omitempty"`
	Password string `json:"password,omitempty"`
}

// login reads how to open a container, its password from the secret that
// keeps it. Only who manages secrets gets here (Action.Secret).
func (m *Desk) login(ctx context.Context, ws string, obj resource.Object) (LoginView, error) {
	r, err := resource.ReachedAs(obj)
	if err != nil {
		return LoginView{}, err
	}
	v := LoginView{Type: r.Type, Host: r.Host, Port: r.Port, User: r.User, Database: r.Database}
	if r.Secret == "" {
		return v, nil
	}
	src, err := m.Source(ctx, ws, "secret", r.Secret)
	if err != nil {
		return LoginView{}, fmt.Errorf("the password of the container %q: %w", obj.Name, err)
	}
	password, ok := src.Data[r.Key]
	if !ok {
		return LoginView{}, fmt.Errorf("%w: the password of the container %q is in the key %q of the secret %q, which is not there", domain.ErrConflict, obj.Name, r.Key, r.Secret)
	}
	v.Password = password
	return v, nil
}
