package drain

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/domain"
)

// What is under way is counted until it ends, once each, and nothing starts
// once the server is stopping.
func TestWorkIsCounted(t *testing.T) {
	w := &Work{}
	one, err := w.Begin()
	if err != nil {
		t.Fatal(err)
	}
	two, _ := w.Begin()
	if w.Busy() != 2 {
		t.Fatalf("busy %d, want 2", w.Busy())
	}
	one()
	one() // said twice, counted once
	if w.Busy() != 1 {
		t.Fatalf("busy %d after one ended, want 1", w.Busy())
	}
	if w.StopWaiting() {
		t.Error("a server that is not stopping has no wait to cut")
	}
	w.Drain()
	if !w.Draining() {
		t.Error("not draining after Drain")
	}
	if _, err := w.Begin(); !errors.Is(err, domain.ErrUnavailable) {
		t.Errorf("work started while stopping: %v", err)
	}
	two()
	if w.Busy() != 0 {
		t.Errorf("busy %d after everything ended", w.Busy())
	}
}

// Parts that were given nothing to count with go on as they are.
func TestNoWork(t *testing.T) {
	var w *Work
	done, err := w.Begin()
	if err != nil {
		t.Fatal(err)
	}
	done()
	if w.Busy() != 0 || w.Draining() || !w.WaitingUntil().IsZero() {
		t.Error("nothing is counted without a Work")
	}
}

// Before it stops, the server waits for what is running: until it is done, a
// second signal, an administrator's "restart now", or the limit.
func TestWait(t *testing.T) {
	never := make(chan os.Signal)
	wait := func(w *Work, limit time.Duration, again <-chan os.Signal) string {
		t.Helper()
		var out bytes.Buffer
		done := make(chan struct{})
		go func() {
			w.Wait(slog.New(slog.NewTextHandler(&out, nil)), limit, again)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the wait did not end")
		}
		return out.String()
	}
	working := func() (*Work, func()) {
		w := &Work{}
		done, _ := w.Begin()
		w.Drain()
		return w, done
	}

	if out := wait(&Work{}, time.Hour, never); out != "" {
		t.Errorf("nothing running: %s", out)
	}
	w, _ := working()
	if out := wait(w, 0, never); out != "" {
		t.Errorf("no wait asked for: %s", out)
	}

	w, done := working()
	time.AfterFunc(50*time.Millisecond, done)
	if out := wait(w, time.Hour, never); !strings.Contains(out, "nothing is running any more") {
		t.Errorf("work that ends: %s", out)
	}

	w, _ = working()
	go func() {
		for w.WaitingUntil().IsZero() {
			time.Sleep(5 * time.Millisecond)
		}
		w.StopWaiting()
		w.StopWaiting() // asked twice
	}()
	if out := wait(w, time.Hour, never); !strings.Contains(out, "asked not to wait") || !strings.Contains(out, "cut=1") {
		t.Errorf("restart now: %s", out)
	}

	w, _ = working()
	again := make(chan os.Signal, 1)
	again <- syscall.SIGTERM
	if out := wait(w, time.Hour, again); !strings.Contains(out, "asked again") {
		t.Errorf("second signal: %s", out)
	}
	w, _ = working()
	if out := wait(w, 50*time.Millisecond, never); !strings.Contains(out, "reached its limit") {
		t.Errorf("limit: %s", out)
	}
}
