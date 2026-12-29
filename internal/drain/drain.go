// Package drain is how the server stops without cutting work short: it
// counts what is under way (runs of jobs, image builds, containers that run
// once) and waits for it to end, up to a limit, while nothing new starts.
// Containers that are kept running are not work of the server: they go on
// while it is away.
package drain

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/capikit/capibox/internal/domain"
)

// Work counts what is under way. The zero value counts nothing yet; a nil
// *Work lets everything start and counts nothing.
type Work struct {
	mu       sync.Mutex
	busy     int
	draining bool
	until    time.Time
	cut      chan struct{}
}

// Begin counts one more thing under way, until done is called. Once the
// server is stopping it refuses, with domain.ErrUnavailable: what started
// now would be cut.
func (w *Work) Begin() (done func(), err error) {
	if w == nil {
		return func() {}, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.draining {
		return nil, domain.ErrUnavailable
	}
	w.busy++
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			w.busy--
			w.mu.Unlock()
		})
	}, nil
}

// Busy is how much is under way.
func (w *Work) Busy() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.busy
}

// Drain lets nothing else start.
func (w *Work) Drain() {
	w.mu.Lock()
	w.draining = true
	w.mu.Unlock()
}

// Draining reports whether the server is stopping.
func (w *Work) Draining() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.draining
}

// WaitingUntil is when the server stops waiting at the latest (zero: it is
// not waiting).
func (w *Work) WaitingUntil() time.Time {
	if w == nil {
		return time.Time{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.until
}

// StopWaiting cuts the wait short: the server stops now, ending what still
// runs. It reports false when the server is not stopping.
func (w *Work) StopWaiting() bool {
	if !w.Draining() {
		return false
	}
	c := w.told()
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-c:
	default:
		close(c)
	}
	return true
}

// told is closed once somebody asked not to wait.
func (w *Work) told() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cut == nil {
		w.cut = make(chan struct{})
	}
	return w.cut
}

// Wait returns when nothing is under way any more, at the limit, at a second
// signal (again), or when an administrator says not to wait.
func (w *Work) Wait(log *slog.Logger, limit time.Duration, again <-chan os.Signal) {
	if w.Busy() == 0 || limit <= 0 {
		return
	}
	log.Info("stopping: waiting for what is running to finish", "running", w.Busy(), "limit", limit.String())
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	w.mu.Lock()
	w.until = time.Now().Add(limit)
	w.mu.Unlock()
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	told := w.told()
	for {
		why := ""
		select {
		case <-again:
			why = "stopping now: asked again"
		case <-told:
			why = "stopping now: an administrator asked not to wait"
		case <-ctx.Done():
			why = "stopping: the wait reached its limit"
		case <-t.C:
			if w.Busy() == 0 {
				log.Info("stopping: nothing is running any more")
				return
			}
		}
		if why != "" {
			log.Warn(why, "cut", w.Busy())
			return
		}
	}
}
