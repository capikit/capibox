package api

import (
	"encoding/json"
	"net/http"
	"time"
)

// signOfLife is how often an answer that is still being worked on gives a sign
// of life, so that no proxy on the way takes it for dead.
var signOfLife = 15 * time.Second

// answerLate answers with the JSON that work gives, which may take minutes to
// come. Meanwhile it sends an empty line now and then: JSON allows them before
// a value. An error that comes before the first of them is an ordinary one
// (fail); after it the status is gone, and late says it in the answer itself.
func answerLate(w http.ResponseWriter, work func() (any, error), fail func(error), late func(error) any) {
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := work()
		done <- result{v, err}
	}()
	t := time.NewTicker(signOfLife)
	defer t.Stop()
	begun := false
	for {
		select {
		case r := <-done:
			switch {
			case !begun && r.err != nil:
				fail(r.err)
				return
			case !begun:
				writeJSON(w, http.StatusOK, r.v)
				return
			case r.err != nil:
				r.v = late(r.err)
			}
			_ = json.NewEncoder(w).Encode(r.v)
			return
		case <-t.C:
			if !begun {
				begun = true
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(http.StatusOK)
			}
			_, _ = w.Write([]byte("\n"))
			_ = http.NewResponseController(w).Flush()
		}
	}
}
