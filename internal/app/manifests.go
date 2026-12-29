package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/capikit/capibox/internal/api"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/resource"
	"github.com/capikit/capibox/internal/store"
)

// applyManifest applies the resources of a file of the manifests folder in a
// workspace, through the server's own API and as the workspace's owner, the
// way capibox apply does it.
func applyManifest(ctx context.Context, st *store.Store, srv *api.Server, ws domain.Workspace, objs []resource.Object) ([]string, error) {
	owner, err := ownerOf(ctx, st, ws.ID)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"objects": objs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://capibox/api/v1/workspaces/"+ws.ID+"/infra/apply", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.InProcess(owner, "manifests").RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Results []infra.Outcome `json:"results"`
		Error   *struct {
			Message  string `json:"message"`
			Resource string `json:"resource"`
		} `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("the server answered %s: %w", res.Status, err)
	}
	var said []string
	for _, o := range out.Results {
		said = append(said, o.Message)
	}
	switch {
	case out.Error != nil && out.Error.Resource != "":
		return said, fmt.Errorf("%s: %s", out.Error.Resource, out.Error.Message)
	case out.Error != nil:
		return said, errors.New(out.Error.Message)
	}
	return said, nil
}

func ownerOf(ctx context.Context, st *store.Store, ws string) (domain.User, error) {
	members, err := st.ListMembers(ctx, ws)
	if err != nil {
		return domain.User{}, err
	}
	for _, m := range members {
		if m.Role == domain.RoleOwner {
			return st.UserByID(ctx, m.UserID)
		}
	}
	return domain.User{}, errors.New("the workspace has no owner to act as")
}
