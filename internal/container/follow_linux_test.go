//go:build linux

package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// pieces keeps what copyLines writes, as the log would.
type pieces []LogLine

func (p *pieces) write(stream, text string, more bool) {
	*p = append(*p, LogLine{Stream: stream, Text: text, Partial: more})
}

// A line of any length comes out as it went in: cut in pieces for the log,
// never in the middle of a character, and put together again.
func TestLongLinesStayWhole(t *testing.T) {
	for name, in := range map[string]string{
		"short lines":        "one\ntwo\n\nfour\n",
		"no end of line":     "one\ntwo",
		"just the limit":     strings.Repeat("a", linePiece) + "\nb\n",
		"one more":           strings.Repeat("a", linePiece+1) + "\nb\n",
		"three pieces":       strings.Repeat("0123456789", 20000) + "\n",
		"wide characters":    strings.Repeat("á€😀", 30000) + "\nend\n",
		"shifted characters": "x" + strings.Repeat("😀", 40000) + "\n",
		"long, not ended":    strings.Repeat("é", linePiece),
	} {
		var got pieces
		copyLines(&got, "stdout", strings.NewReader(in))
		out, _ := splitLogs(got)
		if out != in {
			t.Errorf("%s: %d bytes in, %d out", name, len(in), len(out))
		}
		for _, l := range got {
			if len(l.Text) > linePiece+4 {
				t.Errorf("%s: a piece of %d bytes", name, len(l.Text))
			}
		}
	}
	// What is not text at all is kept as it can be, without waiting for ever
	// for the rest of a character.
	var got pieces
	copyLines(&got, "stdout", bytes.NewReader(bytes.Repeat([]byte{0xff}, 3*linePiece)))
	if n := len(got); n != 3 {
		t.Errorf("%d pieces of bytes that are no text", n)
	}
}

// A program reads what it is given and its end, and what it writes comes as it
// writes it.
func TestStdinAndFollow(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// A long line in, the same line out.
	in := `{"text":"` + strings.Repeat("ação €", 60000) + `"}`
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "copy"}, Stdin: []byte(in)})
	if err != nil || res.ExitCode != 0 || res.Stdout != in || res.Stderr != fmt.Sprintf("%d <nil>\n", len(in)) {
		t.Fatalf("%d in, %d out, %q, %v", len(in), len(res.Stdout), res.Stderr, err)
	}
	// Nothing given: nothing to read. A program that reads none of it ends too.
	if res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "copy"}}); err != nil || res.Stderr != "0 <nil>\n" {
		t.Fatalf("no input: %+v %v", res, err)
	}
	if res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "echo", "hi"}, Stdin: bytes.Repeat([]byte("x"), 1<<20)}); err != nil || res.ExitCode != 0 {
		t.Fatalf("not read: %+v %v", res, err)
	}

	// Followed from its first line, while it runs.
	info, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "15", "7"}, Attached: true})
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan LogLine, 100)
	ended := make(chan error, 1)
	code := 0
	go func() {
		var err error
		code, err = Follow(ctx, n, info.ID, func(l LogLine) { lines <- l })
		ended <- err
	}()
	select {
	case l := <-lines:
		if l.Stream != "stdout" || l.Text == "" {
			t.Errorf("%+v", l)
		}
	case err := <-ended:
		t.Fatalf("ended before it wrote: %v", err)
	}
	if err := n.Stop(ctx, info.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil || code != 7 {
		t.Fatalf("exit code %d, %v", code, err)
	}

	// Whoever watched leaves: the container goes on, and nobody follows it any
	// more.
	info, err = n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "15", "0"}, Attached: true})
	if err != nil {
		t.Fatal(err)
	}
	gone, leave := context.WithCancel(ctx)
	if _, err := Follow(gone, n, info.ID, func(LogLine) { leave() }); !errors.Is(err, context.Canceled) {
		t.Errorf("left: %v", err)
	}
	if i, _ := n.Inspect(ctx, info.ID); !i.Running() {
		t.Error("it stopped with whoever watched")
	}
	if _, err := Follow(ctx, n, info.ID, func(LogLine) {}); err == nil {
		t.Error("followed twice")
	}
	if err := n.Stop(ctx, info.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if code, err := n.Wait(ctx, info.ID); code != 0 || err != nil {
		t.Errorf("it did not end by itself: %d %v", code, err)
	}
	if _, err := Follow(ctx, n, "nope", func(LogLine) {}); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such container: %v", err)
	}
}

// What an attached container writes arrives byte by byte as it was, whatever
// it is and however much, also when who reads is slow: then the program waits.
func TestAttachedOutputIsWhole(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	in := make([]byte, 3<<20)
	rand.NewChaCha8([32]byte{1}).Read(in)
	in = append(in, "a text line\r\nanother\r\r\n\n\x00é"...)
	in = append(in, "é"[0]) // the beginning of a character, and nothing more
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "copy"}, Stdin: in})
	if err != nil || res.Stdout != string(in) {
		t.Fatalf("%d bytes in, %d out, the same: %v, %v", len(in), len(res.Stdout), res.Stdout == string(in), err)
	}

	// 40 MB, more than a log keeps, to who begins to read after a while.
	info, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "flood", "40"}, Attached: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	if i, _ := n.Inspect(ctx, info.ID); !i.Running() {
		t.Fatal("it ended before anybody read what it wrote")
	}
	got, last := 0, ""
	if code, err := Follow(ctx, n, info.ID, func(l LogLine) { got, last = got+len(l.Whole()), l.Text }); code != 0 || err != nil {
		t.Fatalf("%d %v", code, err)
	}
	if got != 40<<20+1 || !strings.HasSuffix(last, "z") {
		t.Errorf("%d bytes of %d, the end %q", got, 40<<20+1, last[max(0, len(last)-3):])
	}

	// One that is not attached has a log, and is not followed.
	info, err = n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "echo", "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Follow(ctx, n, info.ID, func(LogLine) {}); err == nil || !strings.Contains(err.Error(), "its output is in its log") {
		t.Errorf("not attached: %v", err)
	}
	// What kept a container from running at all is said too.
	if res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "echo"}, WorkDir: "/data", User: "nobody-here"}); err == nil && (res.ExitCode == 0 || res.Stderr == "") {
		t.Errorf("a user that is not there: %+v", res)
	}
}

// waited is an engine that only has the lines at the end.
type waited struct {
	Docker
	lines []LogLine
	err   error
}

func (w waited) Wait(context.Context, string) (int, error) { return 3, w.err }

func (w waited) Logs(context.Context, string, int) ([]LogLine, error) { return w.lines, nil }

func TestFollowWithoutLiveLogs(t *testing.T) {
	var got []LogLine
	keep := func(l LogLine) { got = append(got, l) }
	w := waited{lines: []LogLine{{Stream: "stdout", Text: "a"}, {Stream: "stderr", Text: "b"}}}
	if code, err := Follow(t.Context(), w, "x", keep); code != 3 || err != nil || len(got) != 2 {
		t.Errorf("%d %v %+v", code, err, got)
	}
	w.err = ErrNotFound
	if _, err := Follow(t.Context(), w, "x", keep); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if _, err := (Docker{}).Run(t.Context(), Spec{Stdin: []byte("x")}); !errors.Is(err, ErrNoStdin) {
		t.Errorf("docker: %v", err)
	}
}
