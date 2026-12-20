package hubidle

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestListenerStaysUpAcrossEmberAndReignite is the end-to-end shape of the
// ember model over a real TCP listener and a real Serve loop: a request is
// served, the hub unloads, the listener still answers a health probe, and the
// next request reignites the backend and is served normally.
func TestListenerStaysUpAcrossEmberAndReignite(t *testing.T) {
	backend := &fakeBackend{}
	now := time.Now()
	clock := NewClock(now)
	c := NewController(Options{
		Clock:    clock,
		Backend:  backend,
		Timeout:  func() time.Duration { return time.Minute },
		Now:      func() time.Time { return now },
		DeepExit: func() bool { return false },
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "mcp-ok")
	})
	mux.HandleFunc("/ui/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ui-ok")
	})
	srv := httptest.NewServer(c.Handler(clock.Middleware(mux)))
	defer srv.Close()

	get := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v (the listener must stay up)", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	// One MCP call keeps the hub active.
	if code, body := get("/mcp"); code != http.StatusOK || body != "mcp-ok" {
		t.Fatalf("first /mcp = %d %q", code, body)
	}

	// The idle timeout expires (the clock was touched by the call above).
	c.Evaluate(clock.LastActivity().Add(2 * time.Minute))
	if got := c.State(); got != StateEmber {
		t.Fatalf("state = %s, want ember", got)
	}
	if unloads, _ := backend.counts(); unloads != 1 {
		t.Fatalf("unloads = %d, want 1", unloads)
	}

	// The listener is untouched: health probes answer while unloaded.
	if code, _ := get("/healthz"); code != http.StatusOK {
		t.Fatalf("healthz while ember = %d, want 200", code)
	}
	if _, reignites := backend.counts(); reignites != 0 {
		t.Fatalf("health probe reignited the hub")
	}

	// The next real request reignites and is served.
	if code, body := get("/ui/"); code != http.StatusOK || !strings.Contains(body, "ui-ok") {
		t.Fatalf("/ui after ember = %d %q", code, body)
	}
	if _, reignites := backend.counts(); reignites != 1 {
		t.Fatalf("reignites = %d, want 1", reignites)
	}
	if got := c.State(); got != StateActive {
		t.Fatalf("state after reignite = %s, want active", got)
	}
}
