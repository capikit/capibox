package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/jobs"
)

const (
	// runStdinMax caps what a container that runs once is given to read.
	runStdinMax = 8 << 20
	// runBodyMax leaves room for it written as JSON, where a line break takes
	// two bytes and a control character six.
	runBodyMax = 6*runStdinMax + 1<<20
	// runOutputMax caps each of the two outputs of an answer given whole.
	runOutputMax = 16 << 20
)

// runEnd is how a container that ran once ended.
type runEnd struct {
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

// runOutput is a line the program wrote.
type runOutput struct {
	Stream   string `json:"stream"`
	Text     string `json:"text"`
	Encoding string `json:"encoding,omitempty"`
}

// runWhole is the answer with ?wait=1.
type runWhole struct {
	runEnd
	Stdout         string `json:"stdout"`
	StdoutEncoding string `json:"stdoutEncoding,omitempty"`
	Stderr         string `json:"stderr"`
	StderrEncoding string `json:"stderrEncoding,omitempty"`
	Truncated      bool   `json:"truncated"`
}

func endOf(e jobs.Ended, err error) runEnd {
	end := runEnd{ExitCode: e.Code, DurationMs: e.Took.Milliseconds()}
	if err != nil {
		end.Error = err.Error()
	}
	return end
}

// runOnce runs a container to its end, for whoever waits for it, and removes
// it: what it writes comes as it writes it, or whole at the end with ?wait=1.
// It ends with the request.
func (s *Server) runOnce(w http.ResponseWriter, r *http.Request) {
	var spec map[string]any
	if !decodeUpTo(w, r, &spec, runBodyMax) {
		return
	}
	stdin, err := takeInput(spec)
	name, _, nameErr := takeText(spec, "name")
	if err = errors.Join(err, nameErr); err != nil {
		s.fail(w, r, err)
		return
	}
	desk := s.Infra.Workloads()
	j, err := desk.CheckOnce(secretsCtx(r), wsID(r), name, spec, userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	once := jobs.Once{Stdin: stdin}
	run := func() runEnd {
		// Neither its command nor its variables are kept: they may hold
		// passwords.
		s.auditEvent(r, domain.AuditEvent{Action: "infra.run", Target: j.Image, TargetName: j.Image})
		return endOf(desk.RunOnce(r.Context(), j, once))
	}
	if q := r.URL.Query().Get("wait"); q == "1" || q == "true" {
		var out, errs capped
		once.Out = func(l container.LogLine) {
			if l.Stream == "stderr" {
				errs.add(l.Whole())
			} else {
				out.add(l.Whole())
			}
		}
		answerLate(w, func() (any, error) {
			whole := runWhole{runEnd: run()}
			whole.Truncated = out.cut || errs.cut
			whole.Stdout, whole.StdoutEncoding = asText(out.String())
			whole.Stderr, whole.StderrEncoding = asText(errs.String())
			return whole, nil
		}, nil, nil)
		return
	}
	lines := newLineStream(w)
	defer lines.close()
	once.Say = func(text string) { lines.send(map[string]string{"message": text}) }
	once.Out = func(l container.LogLine) {
		o := runOutput{Stream: l.Stream}
		o.Text, o.Encoding = asText(l.Whole())
		lines.send(o)
	}
	lines.send(run())
}

// takeInput takes what the program reads out of what was sent (nil: nothing).
func takeInput(m map[string]any) ([]byte, error) {
	text, given, err := takeText(m, "stdin")
	encoding, _, encErr := takeText(m, "stdinEncoding")
	if err = errors.Join(err, encErr); err != nil || !given {
		return nil, err
	}
	in := []byte(text)
	switch encoding {
	case "":
	case inBase64:
		if in, err = base64.StdEncoding.DecodeString(text); err != nil {
			return nil, domain.Invalid("stdin", "this is not base64: "+err.Error())
		}
	default:
		return nil, domain.Invalid("stdinEncoding", "base64, or nothing for text")
	}
	if len(in) > runStdinMax {
		return nil, domain.Invalid("stdin", "at most 8 MB: put more in a volume")
	}
	return in, nil
}

// inBase64 marks what is not text, and so cannot be written in JSON as it is.
const inBase64 = "base64"

// asText is what a program wrote as it goes in an answer.
func asText(s string) (text, encoding string) {
	if utf8.ValidString(s) {
		return s, ""
	}
	return base64.StdEncoding.EncodeToString([]byte(s)), inBase64
}

// takeText takes a field that is text out of what was sent; given says
// whether it was there.
func takeText(m map[string]any, field string) (text string, given bool, err error) {
	v, ok := m[field]
	delete(m, field)
	if !ok || v == nil {
		return "", false, nil
	}
	if text, ok = v.(string); !ok {
		return "", true, domain.Invalid(field, "expected text")
	}
	return text, true, nil
}

// capped keeps the first runOutputMax bytes of what is added to it.
type capped struct {
	strings.Builder
	cut bool
}

func (c *capped) add(text string) {
	if room := runOutputMax - c.Len(); len(text) > room {
		text, c.cut = wholeText(text[:max(room, 0)]), true
	}
	c.WriteString(text)
}

// wholeText leaves out the beginning of a character at the very end.
func wholeText(s string) string {
	for i := len(s) - 1; i >= 0 && i >= len(s)-utf8.UTFMax; i-- {
		if utf8.RuneStart(s[i]) {
			if !utf8.FullRuneInString(s[i:]) {
				return s[:i]
			}
			break
		}
	}
	return s
}

// lineStream answers with one JSON object per line as things happen. What is
// written goes out within a moment, not one line at a time: a program may
// write thousands at once.
type lineStream struct {
	mu    sync.Mutex
	w     http.ResponseWriter
	enc   *json.Encoder
	dirty bool
	said  time.Time // when something was last written
	stop  chan struct{}
	gone  chan struct{}
}

func newLineStream(w http.ResponseWriter) *lineStream {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	l := &lineStream{w: w, enc: json.NewEncoder(w), dirty: true, said: time.Now(), stop: make(chan struct{}), gone: make(chan struct{})}
	l.enc.SetEscapeHTML(false)
	go func() {
		defer close(l.gone)
		t := time.NewTicker(50 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-l.stop:
				return
			case <-t.C:
				l.flush()
			}
		}
	}()
	return l
}

func (l *lineStream) send(v any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.enc.Encode(v)
	l.dirty, l.said = true, time.Now()
}

func (l *lineStream) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.said) > signOfLife { // a program that says nothing for long
		_, _ = l.w.Write([]byte("\n"))
		l.dirty, l.said = true, time.Now()
	}
	if l.dirty {
		_ = http.NewResponseController(l.w).Flush()
		l.dirty = false
	}
}

// close sends what is left; nothing is written after it.
func (l *lineStream) close() {
	close(l.stop)
	<-l.gone
	l.flush()
}
