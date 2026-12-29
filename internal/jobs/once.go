package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/events"
)

// RoleOnce marks the containers that run once.
const RoleOnce = "run"

// Once is what whoever runs a container once gives it and hears of it.
type Once struct {
	// Stdin is what its program reads (nil: nothing).
	Stdin []byte
	// Say tells what happens before the program runs: its image coming.
	Say func(string)
	// Out takes what it writes, as it writes it.
	Out func(container.LogLine)
}

// Ended is how a container that ran once ended.
type Ended struct {
	// Code is its exit code, -1 when it did not run to its end.
	Code int
	// Took is how long it ran.
	Took time.Duration
}

// ErrTookTooLong is a container that ran until its time limit.
var ErrTookTooLong = errors.New("time limit")

// Once runs a container to its end for whoever waits for it, and removes it. j
// is a job that is not kept: no run of it is recorded and it is not tried
// again. The container ends with ctx, with its time to stop.
func (r *Runner) Once(ctx context.Context, j domain.Job, o Once) (Ended, error) {
	not := Ended{Code: -1}
	done, err := r.work.Begin()
	if err != nil {
		return not, err
	}
	defer done()
	release, err := r.admit(ctx, j, RoleOnce+"/"+randomEnd())
	if err != nil {
		return not, err
	}
	defer release()
	limit := time.Duration(j.TimeoutSec) * time.Second
	timed, cancel := context.WithTimeoutCause(ctx, limit, ErrTookTooLong)
	defer cancel()
	// Why it did not get to its end, when that was not its own doing.
	cut := func(err error) error {
		if context.Cause(timed) == ErrTookTooLong {
			return fmt.Errorf("stopped at its %w of %s", ErrTookTooLong, limit)
		}
		return err
	}
	if err := r.pull(timed, j, teller{o.Say}); err != nil {
		return not, cut(err)
	}
	spec, err := r.spec(timed, j, nil)
	if err != nil {
		return not, cut(err)
	}
	spec.Labels[container.LabelRole], spec.Stdin, spec.Attached = RoleOnce, o.Stdin, true
	start := time.Now()
	info, err := r.eng.Run(timed, spec)
	if err != nil {
		return not, cut(fmt.Errorf("start: %w", err))
	}
	defer r.eng.Remove(context.WithoutCancel(ctx), info.ID, true)
	code, err := container.Follow(timed, r.eng, info.ID, o.Out)
	if timed.Err() != nil {
		_ = r.eng.Stop(context.WithoutCancel(ctx), info.ID, -1)
	}
	if err != nil {
		return Ended{Code: -1, Took: time.Since(start)}, cut(err)
	}
	if code != 0 {
		if why := r.cause(spec, info.ID); why != "" {
			err = errors.New(why)
		}
	}
	return Ended{Code: code, Took: time.Since(start)}, err
}

// teller says to whoever waits what would go to the event history. What goes
// wrong comes back as the error.
type teller struct{ say func(string) }

func (t teller) Normal(_ events.Object, _, format string, args ...any) {
	if t.say != nil {
		t.say(fmt.Sprintf(format, args...))
	}
}

func (t teller) Warning(events.Object, string, string, ...any) {}
