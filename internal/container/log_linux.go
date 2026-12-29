//go:build linux

package container

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// A container's output is kept in log.jsonl in its directory. Init rotates
// it at a size limit: log.jsonl becomes log.jsonl.1, .1 becomes .2 and so on,
// and the oldest beyond the file limit is removed. Readers that hold the old
// file keep reading it: it is renamed, never truncated.
const (
	logName = "log.jsonl"
	// outputName is the pipe an attached container's output goes through.
	outputName = "output"
	// DefaultLogMaxSize and DefaultLogMaxFiles bound each container's log:
	// at most 3 files of 10 MiB (the current one and two rotated).
	DefaultLogMaxSize  = 10 << 20
	DefaultLogMaxFiles = 3
)

// logWriter appends records to log.jsonl and rotates it. It works on a
// descriptor of the container directory (renameat/openat), so it keeps
// working after init's pivot_root, when the host path is no longer visible.
type logWriter struct {
	mu sync.Mutex
	// dir is the container directory, kept referenced here: an unreachable
	// *os.File is closed by its finalizer.
	dir      *os.File
	f        *os.File
	size     int64
	maxSize  int64
	maxFiles int
}

// openLogWriter opens (appending) the log in dir, opened by the caller.
// Limits of zero or less mean the defaults.
func openLogWriter(dir *os.File, maxSize int64, maxFiles int) (*logWriter, error) {
	if maxSize <= 0 {
		maxSize = DefaultLogMaxSize
	}
	if maxFiles <= 0 {
		maxFiles = DefaultLogMaxFiles
	}
	w := &logWriter{dir: dir, maxSize: maxSize, maxFiles: maxFiles}
	f, err := w.open(unix.O_APPEND)
	if err != nil {
		return nil, err
	}
	w.f = f
	if fi, err := f.Stat(); err == nil {
		w.size = fi.Size()
	}
	return w, nil
}

func (w *logWriter) fd() int { return int(w.dir.Fd()) }

func (w *logWriter) open(flags int) (*os.File, error) {
	fd, err := unix.Openat(w.fd(), logName, flags|unix.O_CREAT|unix.O_WRONLY|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: logName, Err: err}
	}
	return os.NewFile(uintptr(fd), logName), nil
}

// sibling opens, to read, another file of the container's folder.
func (w *logWriter) sibling(name string) (*os.File, error) {
	fd, err := unix.Openat(w.fd(), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}

// openOutput is the writer of an attached container: its records go to
// whoever follows it, through a pipe of its folder, and none is kept. A write
// waits for the reader, and fails when there is none any more.
func openOutput(dir *os.File) (*logWriter, error) {
	fd, err := unix.Openat(int(dir.Fd()), outputName, unix.O_WRONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: outputName, Err: err}
	}
	return &logWriter{dir: dir, f: os.NewFile(uintptr(fd), outputName), maxSize: math.MaxInt64}, nil
}

// write appends one record, rotating first when it would pass the limit.
func (w *logWriter) write(stream, text string, more bool) {
	b, _ := json.Marshal(record(stream, text, more))
	b = append(b, '\n')
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size > 0 && w.size+int64(len(b)) > w.maxSize {
		if err := w.rotate(); err != nil && w.size >= w.maxSize {
			return // could not rotate: keep what is there rather than grow
		}
	}
	n, _ := w.f.Write(b)
	w.size += int64(n)
}

// rotate shifts the rotated files up by one, dropping the oldest, renames
// the current file to .1 and starts a new one.
func (w *logWriter) rotate() error {
	name := func(i int) string { return logName + "." + strconv.Itoa(i) }
	if w.maxFiles > 1 {
		if err := unix.Unlinkat(w.fd(), name(w.maxFiles-1), 0); err != nil && err != unix.ENOENT {
			return err
		}
		for i := w.maxFiles - 1; i > 1; i-- {
			if err := unix.Renameat(w.fd(), name(i-1), w.fd(), name(i)); err != nil && err != unix.ENOENT {
				return err
			}
		}
		if err := unix.Renameat(w.fd(), logName, w.fd(), name(1)); err != nil {
			return err
		}
	} else if err := unix.Unlinkat(w.fd(), logName, 0); err != nil && err != unix.ENOENT {
		return err
	}
	f, err := w.open(unix.O_TRUNC | unix.O_APPEND)
	if err != nil {
		return err
	}
	w.f.Close()
	w.f, w.size = f, 0
	return nil
}

func (w *logWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Close()
}

// openLogFiles opens a container's log files, oldest first. The current
// file is opened first and then .1, .2...: if init rotates meanwhile, a name
// may point at a file already open, which is skipped (same inode).
func openLogFiles(dir string) ([]*os.File, error) {
	var files []*os.File
	var infos []os.FileInfo
	for i := 0; ; i++ {
		p := filepath.Join(dir, logName)
		if i > 0 {
			p += "." + strconv.Itoa(i)
		}
		f, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			if i == 0 {
				continue // rotating right now, or nothing written yet
			}
			break
		}
		if err != nil {
			for _, f := range files {
				f.Close()
			}
			return nil, err
		}
		fi, err := f.Stat()
		dup := err != nil
		for _, o := range infos {
			if !dup && os.SameFile(o, fi) {
				dup = true
			}
		}
		if dup {
			f.Close()
			continue
		}
		files, infos = append(files, f), append(infos, fi)
	}
	for i, j := 0, len(files)-1; i < j; i, j = i+1, j-1 {
		files[i], files[j] = files[j], files[i]
	}
	return files, nil
}

// readLogs returns the last tail lines of a container's log (all with 0),
// across rotated files, oldest first. Files are read newest first and
// reading stops once tail lines were found.
func readLogs(dir string, tail int) ([]LogLine, error) {
	files, err := openLogFiles(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	out := []LogLine{}
	for i := len(files) - 1; i >= 0; i-- {
		lines, err := decodeLog(files[i], tail)
		if err != nil {
			return nil, err
		}
		out = append(lines, out...)
		if tail > 0 && len(out) >= tail {
			return out[len(out)-tail:], nil
		}
	}
	return out, nil
}

// decodeLog reads the records of one file, keeping the last tail (0: all).
func decodeLog(r io.Reader, tail int) ([]LogLine, error) {
	var out []LogLine
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if l, ok := lineOf(sc.Bytes()); ok {
			out = append(out, l)
			if tail > 0 && len(out) > 2*tail {
				out = append([]LogLine(nil), out[len(out)-tail:]...)
			}
		}
	}
	if tail > 0 && len(out) > tail {
		out = out[len(out)-tail:]
	}
	return out, sc.Err()
}

// record is a line as it is written down. What is not text goes as bytes:
// JSON would change them.
func record(stream, text string, more bool) logRecord {
	r := logRecord{T: time.Now().UTC(), S: stream, P: more}
	if utf8.ValidString(text) {
		r.M = text
	} else {
		r.B = []byte(text)
	}
	return r
}

// lineOf reads a record.
func lineOf(raw []byte) (LogLine, bool) {
	var r logRecord
	if json.Unmarshal(raw, &r) != nil {
		return LogLine{}, false
	}
	l := LogLine{Time: r.T, Stream: r.S, Text: r.M, Partial: r.P}
	if r.B != nil {
		l.Text = string(r.B)
	}
	if !l.Partial {
		l.Text, l.cr = strings.CutSuffix(l.Text, "\r")
	}
	return l, true
}

// output is the pipe of an attached container, as the engine holds it. The
// writing end stays open until the container ended: a pipe nobody writes to
// reads as finished, which it would be before init opened it.
type output struct{ r, w *os.File }

func newOutput(dir string) (*output, error) {
	p := filepath.Join(dir, outputName)
	_ = os.Remove(p)
	if err := unix.Mkfifo(p, 0o600); err != nil {
		return nil, fmt.Errorf("output of the container: %w", err)
	}
	r, err := os.OpenFile(p, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	w, err := os.OpenFile(p, os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		r.Close()
		return nil, err
	}
	return &output{r: r, w: w}, nil
}

func (o *output) Close() error { return errors.Join(o.r.Close(), o.w.Close()) }

// follow hands over each line until the container ended (done) and all of them
// went. A program that writes faster than each takes it waits.
func (o *output) follow(ctx context.Context, done <-chan struct{}, each func(LogLine)) error {
	defer o.Close()
	go func() {
		select {
		case <-done:
			o.w.Close()
		case <-ctx.Done():
			o.Close()
		}
	}()
	rd := bufio.NewReaderSize(o.r, linePiece)
	for {
		raw, err := rd.ReadBytes('\n')
		if l, ok := lineOf(raw); ok {
			each(l)
		}
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, io.EOF):
			return nil
		default:
			return fmt.Errorf("output of the container: %w", err)
		}
	}
}
