package ctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/capikit/capibox/internal/infra"
)

// waitFor waits for a container, a run of a job or a build (capibox container
// wait api) and says how it ended; one that did not go well is the command's
// error. The answer may take long to come.
func (c *Client) waitFor(ctx context.Context, kind, name string, args map[string]any, output string) error {
	body, err := json.Marshal(map[string]any{"args": args})
	if err != nil {
		return err
	}
	resp, err := c.Stream(ctx, "POST", c.resourcePath(kind, name, "actions", "wait"), bytes.NewReader(body), "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var w infra.Waited
	if err := json.NewDecoder(resp.Body).Decode(&w); err != nil {
		return fmt.Errorf("the server stopped answering while it waited: %w", err)
	}
	if output != "" {
		if err := render(output, w, nil); err != nil {
			return err
		}
		if !w.Works {
			exit(1)
		}
		return nil
	}
	what := kind + "/" + name
	switch {
	case !w.Works && w.Run != nil && strings.TrimSpace(w.Run.Output) != "":
		return fmt.Errorf("%s: %s\n%s", what, w.Problem, strings.TrimSpace(w.Run.Output))
	case !w.Works && kind != "container":
		return fmt.Errorf("%s: %s", what, w.Problem)
	case !w.Works:
		return errors.New(w.Problem)
	case w.Run != nil:
		what += " " + w.Summary + " (run " + w.Run.ID + ")"
	case w.Build != nil:
		what += " " + w.Summary + ": " + w.Build.Image
	default:
		what += " works: " + w.Summary
	}
	fmt.Println(what)
	return nil
}
