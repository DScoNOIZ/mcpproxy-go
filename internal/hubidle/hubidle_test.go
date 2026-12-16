package hubidle

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsMCPPath(t *testing.T) {
	for _, p := range []string{"/mcp", "/mcp/", "/mcp/all", "/mcp/code", "/mcp/call", "/mcp/p/work", "/mcp/s/github"} {
		assert.True(t, IsMCPPath(p), "%q is MCP traffic", p)
	}
	for _, p := range []string{"/ui/", "/ui/settings", "/api/v1/servers", "/events", "/healthz", "/readyz", "/metrics", "/swagger/index.html", "/v1/tool_code", "/mcpX", ""} {
		assert.False(t, IsMCPPath(p), "%q is not MCP traffic", p)
	}
}

func TestClockCountsOnlyMCPRequests(t *testing.T) {
	start := time.Unix(1_000_000, 0)
	c := NewClock(start)
	timeout := time.Minute

	assert.False(t, c.ShouldExit(start.Add(timeout-time.Second), timeout), "too early")
	assert.True(t, c.ShouldExit(start.Add(timeout), timeout), "one full timeout with no traffic")

	// A non-MCP request leaves the clock alone.
	c.Touch(start)
	assert.True(t, c.ShouldExit(start.Add(2*timeout), timeout), "only /mcp* traffic counts")

	// An MCP request in flight blocks the exit even past the timeout.
	done := c.Begin(start.Add(2 * timeout))
	assert.Equal(t, 1, c.InFlight())
	assert.False(t, c.ShouldExit(start.Add(3*timeout), timeout), "in-flight MCP call blocks the unload")

	// Its end is activity: the window restarts from there.
	done(start.Add(3 * timeout))
	assert.Equal(t, 0, c.InFlight())
	assert.False(t, c.ShouldExit(start.Add(3*timeout+timeout-time.Second), timeout))
	assert.True(t, c.ShouldExit(start.Add(4*timeout), timeout))

	// Done is idempotent: the counter never goes negative.
	done(start.Add(10 * timeout))
	assert.Equal(t, 0, c.InFlight())

	// Explicit 0 / negative timeout is OFF.
	assert.False(t, c.ShouldExit(start.Add(100*timeout), 0))
	assert.False(t, c.ShouldExit(start.Add(100*timeout), -time.Minute))
}

func mustRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	require.NoError(t, err)
	return req
}

func TestMiddlewareFeedsOnlyMCPPaths(t *testing.T) {
	c := NewClock(time.Time{})
	nonMCP := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, 0, c.InFlight(), "a non-MCP request is not counted")
	}))
	mcp := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// While the handler runs the request is in flight.
		assert.Equal(t, 1, c.InFlight())
	}))

	for _, target := range []string{"/ui/", "/api/v1/servers", "/events", "/healthz", "/metrics"} {
		nonMCP.ServeHTTP(httptest.NewRecorder(), mustRequest(t, target))
		assert.True(t, c.LastActivity().IsZero(), "%s must not stamp the clock", target)
		assert.Equal(t, 0, c.InFlight())
	}
	for _, target := range []string{"/mcp", "/mcp/all", "/mcp/p/work"} {
		mcp.ServeHTTP(httptest.NewRecorder(), mustRequest(t, target))
		assert.False(t, c.LastActivity().IsZero(), "%s stamps the clock", target)
		assert.Equal(t, 0, c.InFlight())
	}
}

func TestRunExitsOnceAfterTimeout(t *testing.T) {
	start := time.Unix(2_000_000, 0)
	var current atomic.Int64
	current.Store(start.UnixNano())
	now := func() time.Time { return time.Unix(0, current.Load()) }
	c := NewClock(start)
	var exits atomic.Int32
	stop := make(chan struct{})
	defer close(stop)

	go Run(stop, c, time.Minute, 5*time.Millisecond, now, func() { exits.Add(1) })
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(0), exits.Load(), "no exit before the timeout")

	// An in-flight call past the timeout still blocks the exit.
	done := c.Begin(start.Add(2 * time.Minute))
	current.Store(start.Add(2 * time.Minute).UnixNano())
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(0), exits.Load(), "in-flight call blocks the exit")
	done(start.Add(2 * time.Minute))

	current.Store(start.Add(4 * time.Minute).UnixNano())
	require.Eventually(t, func() bool { return exits.Load() == 1 }, time.Second, 5*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(1), exits.Load(), "exit runs at most once")
}

func TestTick(t *testing.T) {
	assert.Equal(t, 30*time.Second, Tick(time.Hour))
	assert.Equal(t, 15*time.Second, Tick(time.Minute))
	assert.Equal(t, time.Second, Tick(time.Second))
}
