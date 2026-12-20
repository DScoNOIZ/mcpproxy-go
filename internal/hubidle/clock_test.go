package hubidle

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestIsMCPPath pins the activity matcher: only /mcp* counts. The Web UI, the
// REST API, the SSE stream, health probes and metrics must never keep the hub
// alive.
func TestIsMCPPath(t *testing.T) {
	for _, p := range []string{"/mcp", "/mcp/", "/mcp/all", "/mcp/code", "/mcp/call", "/mcp/p/opencode", "/mcp/s/foo"} {
		if !IsMCPPath(p) {
			t.Errorf("IsMCPPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"/", "/ui", "/ui/", "/api/v1/servers", "/events", "/healthz", "/readyz", "/metrics", "/mcpfoo", ""} {
		if IsMCPPath(p) {
			t.Errorf("IsMCPPath(%q) = true, want false", p)
		}
	}
}

func TestClockMiddlewareCountsOnlyMCP(t *testing.T) {
	clock := NewClock(time.Now())
	var inFlightMCP, inFlightUI int
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsMCPPath(r.URL.Path) {
			inFlightMCP = clock.InFlight()
		} else {
			inFlightUI = clock.InFlight()
		}
	})
	handler := clock.Middleware(next)

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp/call", nil))
	if inFlightMCP != 1 {
		t.Errorf("in-flight during /mcp call = %d, want 1", inFlightMCP)
	}
	if got := clock.InFlight(); got != 0 {
		t.Errorf("in-flight after /mcp call = %d, want 0", got)
	}

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ui/", nil))
	if inFlightUI != 0 {
		t.Errorf("in-flight during /ui = %d, want 0 (UI is not hub activity)", inFlightUI)
	}
}

// TestClockShouldExit covers the pure decision: timeout > 0, no in-flight call,
// and enough elapsed time.
func TestClockShouldExit(t *testing.T) {
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := NewClock(start)

	if got := clock.IdleFor(start.Add(time.Minute)); got != time.Minute {
		t.Fatalf("IdleFor = %s, want 1m", got)
	}

	done := clock.Begin(start.Add(2 * time.Minute))
	if got := clock.InFlight(); got != 1 {
		t.Fatalf("InFlight = %d, want 1", got)
	}
	if got := clock.IdleFor(start.Add(time.Hour)); got != 58*time.Minute {
		t.Errorf("IdleFor with in-flight = %s, want 58m", got)
	}
	done(start.Add(3 * time.Minute))
	if got := clock.InFlight(); got != 0 {
		t.Errorf("InFlight after done = %d, want 0", got)
	}
	if got := clock.LastActivity(); !got.Equal(start.Add(3 * time.Minute)) {
		t.Errorf("LastActivity = %s, want %s", got, start.Add(3*time.Minute))
	}
}

func TestTick(t *testing.T) {
	cases := []struct {
		timeout time.Duration
		want    time.Duration
	}{
		{time.Minute, 15 * time.Second}, // a quarter of the timeout
		{time.Hour, 30 * time.Second},   // capped at 30s
		{4 * time.Second, time.Second},  // floor of 1s
		{4 * time.Hour, 30 * time.Second},
	}
	for _, tc := range cases {
		if got := Tick(tc.timeout); got != tc.want {
			t.Errorf("Tick(%s) = %s, want %s", tc.timeout, got, tc.want)
		}
	}
}
