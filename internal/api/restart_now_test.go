package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// While the server restarts, /health says what it waits for and until when,
// and an administrator can stop that wait.
func TestRestartNow(t *testing.T) {
	f := newServer(t)
	call := func(method, path, token string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	admin := os.Getenv("CAPIBOX_TOKEN")
	if res := call("POST", "/restart/now", admin); res.StatusCode != http.StatusConflict {
		t.Fatalf("not restarting: %d, want 409", res.StatusCode)
	}

	until := time.Now().Add(10 * time.Minute)
	// One thing under way; the server was asked to stop and waits for it.
	done, err := f.api.Work.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	f.api.Work.Drain()
	stopped := make(chan struct{})
	go func() {
		f.api.Work.Wait(f.api.Log, 10*time.Minute, nil)
		close(stopped)
	}()
	for f.api.Work.WaitingUntil().IsZero() {
		time.Sleep(time.Millisecond)
	}
	var h struct {
		Status  string    `json:"status"`
		Running *int      `json:"running"`
		Until   time.Time `json:"until"`
	}
	if err := json.NewDecoder(call("GET", "/health", admin).Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h.Status != "draining" || h.Running == nil || *h.Running != 1 || h.Until.Sub(until).Abs() > 5*time.Second {
		t.Fatalf("health while draining: %+v", h)
	}

	// Only an instance administrator stops the wait.
	u := f.admin
	u.ID, u.Email, u.IsAdmin = "", "member@example.com", false
	if err := f.st.CreateUser(t.Context(), &u); err != nil {
		t.Fatal(err)
	}
	if res := call("POST", "/restart/now", f.key(t, u.ID, "member")); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a member: %d, want 403", res.StatusCode)
	}
	res := call("POST", "/restart/now", admin)
	var cut map[string]int
	if res.StatusCode != http.StatusAccepted || json.NewDecoder(res.Body).Decode(&cut) != nil {
		t.Fatalf("restart now: %d", res.StatusCode)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the wait goes on")
	}
	if cut["cut"] != 1 {
		t.Errorf("answer: %v", cut)
	}
}
