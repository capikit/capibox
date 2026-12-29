package infra

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra/desk"
	"github.com/capikit/capibox/internal/infra/resource"
)

// Waited is how waiting for a container, a run of a job or a build ended.
type Waited struct {
	Works   bool   `json:"works"`
	State   string `json:"state,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Problem is why it does not work, with the last lines its program
	// wrote, or that the time ended before it settled.
	Problem string `json:"problem,omitempty"`
	// Run is the run of a job that ended, or goes on.
	Run *domain.JobRun `json:"run,omitempty"`
	// Build is how the last build of an image went.
	Build *Built `json:"build,omitempty"`
}

// Built is how a build went.
type Built struct {
	Image   string `json:"image"` // what containers and jobs write: local/shop:latest
	Status  string `json:"status"`
	ImageID string `json:"imageId,omitempty"`
	Cached  int    `json:"cached,omitempty"`
	Steps   int    `json:"steps,omitempty"`
	Error   string `json:"error,omitempty"`
	Output  string `json:"output,omitempty"` // the end of what it wrote
}

const (
	waitTime    = 10 * time.Minute // when nobody says how long
	waitTimeMax = 24 * time.Hour
)

const tooLate = "it did not end in the time there was"

// wait is the action wait: of a container it ends when it settles (Settle),
// of a job when its run ends, of a build when it is built; or when the time
// does.
func (m *Manager) wait(ctx context.Context, ws, kind, name string, args map[string]any) (Waited, error) {
	long := waitTime
	if sec := desk.ArgInt(args, "timeoutSec"); sec > 0 {
		long = min(time.Duration(sec)*time.Second, waitTimeMax)
	}
	short, cancel := context.WithTimeout(ctx, long)
	defer cancel()
	how := m.waitContainer
	switch kind {
	case "job":
		how = m.waitJob
	case "build":
		how = m.waitBuild
	}
	w, err := how(short, ws, name, desk.ArgString(args, "run"))
	if ctx.Err() != nil {
		return Waited{}, ctx.Err() // nobody waits any more
	}
	if err != nil && w.State == "" { // it was not even read
		return Waited{}, err
	}
	return w, nil
}

func (m *Manager) waitContainer(ctx context.Context, ws, name, _ string) (Waited, error) {
	o, err := m.Settle(ctx, ws, name)
	if o.Status == nil {
		if err == nil {
			err = domain.ErrNotFound
		}
		return Waited{}, err
	}
	w := Waited{Works: err == nil && o.Status.State != resource.StateStopped,
		State: o.Status.State, Reason: o.Status.Reason, Message: o.Status.Message, Summary: o.Status.Summary}
	switch {
	case err != nil:
		w.Problem = err.Error()
	case !w.Works:
		w.Problem = fmt.Sprintf("container %q is turned off", name)
	}
	return w, nil
}

func (m *Manager) waitJob(ctx context.Context, ws, name, id string) (Waited, error) {
	run, err := m.Workloads().WaitRun(ctx, ws, name, id)
	if run.ID == "" {
		return Waited{}, err
	}
	w := Waited{Works: run.Status == "success", State: resource.StateReady, Summary: "ended well", Run: &run}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		w.State, w.Summary, w.Problem = resource.StateProgressing, "still running", tooLate
	case err != nil:
		return Waited{}, err
	case !w.Works:
		w.State, w.Summary, w.Problem = resource.StateFailed, "failed", run.Error
	}
	return w, nil
}

func (m *Manager) waitBuild(ctx context.Context, ws, name, _ string) (Waited, error) {
	b, err := m.Supply().WaitBuild(ctx, ws, name)
	if b.Name == "" {
		return Waited{}, err
	}
	w := Waited{Works: b.Status == "ready", State: resource.StateReady, Summary: "built",
		Build: &Built{Image: b.Tag(), Status: b.Status, ImageID: b.ImageID, Cached: b.Cached, Steps: b.Steps, Error: b.Error, Output: b.Log}}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		w.State, w.Summary, w.Problem = resource.StateProgressing, "still building", tooLate
	case err != nil:
		return Waited{}, err
	case b.Status == "new":
		w.State, w.Summary, w.Problem = resource.StateIdle, "never built", fmt.Sprintf("build %q was never started", name)
	case !w.Works:
		w.State, w.Summary, w.Problem = resource.StateFailed, "failed", b.Error
	}
	return w, nil
}
