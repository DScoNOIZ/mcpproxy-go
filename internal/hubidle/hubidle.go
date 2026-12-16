// Package hubidle decides when the whole mcpproxy hub may unload itself.
//
// Only MCP protocol traffic counts as activity: /mcp and everything below it
// (the routing-mode, profile and single-server mounts). The Web UI, the REST
// API, the SSE /events stream, health probes, metrics and swagger do not keep
// the hub alive - a browser left open on the dashboard must not pin a process
// nobody is calling.
//
// Clock is pure state: the HTTP middleware stamps it from the request paths
// and Run turns it into a decision. Time, ticker and the exit action are all
// injected, so the policy is unit-testable without a server or a real sleep.
package hubidle

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// mcpRoot is the one path family that counts as hub activity.
const mcpRoot = "/mcp"

// IsMCPPath reports whether p is an MCP protocol path: /mcp itself or
// anything below it (/mcp/, /mcp/all, /mcp/code, /mcp/call, /mcp/p/<slug>,
// /mcp/s/<server>). Query strings are not part of URL.Path, so they never
// change the answer.
func IsMCPPath(p string) bool {
	return p == mcpRoot || strings.HasPrefix(p, mcpRoot+"/")
}

// Clock is the hub's activity clock: the last MCP activity stamp and the
// number of MCP requests currently in flight.
type Clock struct {
	mu       sync.Mutex
	last     time.Time
	inFlight int
}

// NewClock returns a clock whose activity starts at now: a freshly started
// hub gets the full timeout before it may unload.
func NewClock(now time.Time) *Clock {
	return &Clock{last: now}
}

// Touch records activity at now. A nil clock is inert.
func (c *Clock) Touch(now time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if now.After(c.last) {
		c.last = now
	}
	c.mu.Unlock()
}

// Begin records the start of one MCP request at now and returns its Done
// function, which records the end at the time it is given. While a request is
// in flight the hub is never unloaded (ShouldExit refuses), so a long tool
// call is never cut by the idle unload. Done is idempotent.
func (c *Clock) Begin(now time.Time) (done func(now time.Time)) {
	if c == nil {
		return func(time.Time) {}
	}
	c.Touch(now)
	c.mu.Lock()
	c.inFlight++
	c.mu.Unlock()
	var once sync.Once
	return func(end time.Time) {
		once.Do(func() {
			c.mu.Lock()
			c.inFlight--
			c.mu.Unlock()
			c.Touch(end)
		})
	}
}

// InFlight is the number of MCP requests currently running.
func (c *Clock) InFlight() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inFlight
}

// LastActivity is the newest MCP activity stamp.
func (c *Clock) LastActivity() time.Time {
	if c == nil {
		return time.Time{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// ShouldExit reports whether the hub may unload at now: a positive timeout
// elapsed since the last MCP activity and no MCP request is in flight.
func (c *Clock) ShouldExit(now time.Time, timeout time.Duration) bool {
	if c == nil || timeout <= 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inFlight > 0 {
		return false
	}
	return now.Sub(c.last) >= timeout
}

// Middleware feeds the clock from the /mcp* request paths. Everything else
// passes through untouched.
func (c *Clock) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c == nil || !IsMCPPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		done := c.Begin(time.Now())
		defer func() { done(time.Now()) }()
		next.ServeHTTP(w, r)
	})
}

// Tick is the evaluation period for a timeout: 30s, a quarter of the timeout
// when that is shorter, never below 1s.
func Tick(timeout time.Duration) time.Duration {
	tick := 30 * time.Second
	if quarter := timeout / 4; quarter < tick {
		tick = quarter
	}
	if tick < time.Second {
		tick = time.Second
	}
	return tick
}

// Run evaluates the clock every tick until stop closes or the hub exits. It
// calls exit at most once, after logging is the caller's job. timeout <= 0
// disables it. now and exit are injected for tests.
func Run(stop <-chan struct{}, clock *Clock, timeout, tick time.Duration, now func() time.Time, exit func()) {
	if timeout <= 0 || tick <= 0 {
		return
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if clock.ShouldExit(now(), timeout) {
				exit()
				return
			}
		}
	}
}
