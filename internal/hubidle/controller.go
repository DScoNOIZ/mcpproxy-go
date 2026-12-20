package hubidle

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

// State is the hub's ember lifecycle state.
type State int32

const (
	// StateActive is the normal serving state: every handler and the full
	// runtime are available.
	StateActive State = iota
	// StateUnloading is the short transition where new heavy work is held
	// back while the backend releases its resources.
	StateUnloading
	// StateEmber is the unloaded state: the listener and minimal handler keep
	// serving, the runtime is released, and the first incoming request
	// reignites it.
	StateEmber
	// StateReigniting is the transition back to active, deduplicated so a
	// burst of requests performs exactly one reignite.
	StateReigniting
)

func (s State) String() string {
	switch s {
	case StateActive:
		return "active"
	case StateUnloading:
		return "unloading"
	case StateEmber:
		return "ember"
	case StateReigniting:
		return "reigniting"
	default:
		return fmt.Sprintf("state(%d)", int32(s))
	}
}

// Backend is the heavy state the hub releases while idle and rebuilds on the
// next request. Unload must be safe to call more than once and must not
// destroy anything Reignite cannot rebuild; Reignite must be idempotent.
type Backend interface {
	Unload(ctx context.Context) error
	Reignite(ctx context.Context) error
}

// Options configures a Controller. Only Backend is required; the rest has
// production defaults.
type Options struct {
	Clock   *Clock
	Backend Backend
	Logger  *zap.Logger

	// Timeout is read on every evaluation, so a hot-reloaded config takes
	// effect without restarting the loop. <= 0 disables unloading.
	Timeout func() time.Duration
	// DeepExit reports whether the optional deep mode is configured: after a
	// successful unload the hub exits instead of staying in ember state.
	DeepExit func() bool
	// Exit performs the deep-mode exit (graceful shutdown of the serve
	// command). Nil falls back to logging that the exit action is missing.
	Exit func()

	// Now is the clock; defaults to time.Now.
	Now func() time.Time

	// UnloadTimeout bounds the in-flight drain plus the backend unload.
	// ReigniteTimeout bounds one backend reignite. Zero means the defaults.
	UnloadTimeout   time.Duration
	ReigniteTimeout time.Duration
}

const (
	defaultUnloadTimeout   = 30 * time.Second
	defaultReigniteTimeout = 2 * time.Minute
)

// Controller owns the ember state machine. The zero value is not usable: use
// NewController.
type Controller struct {
	clock   *Clock
	backend Backend
	logger  *zap.Logger
	timeout func() time.Duration
	deep    func() bool
	exit    func()
	now     func() time.Time

	unloadTimeout   time.Duration
	reigniteTimeout time.Duration

	sf singleflight.Group

	mu      sync.Mutex
	state   State
	settled chan struct{} // closed whenever state becomes Active or Ember
	serving int
	drained chan struct{} // closed when serving drops to zero
}

// NewController builds a controller. A nil Clock is replaced by one starting
// now, a nil Logger by a no-op logger, and nil callbacks by inert ones.
func NewController(opts Options) *Controller {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	clock := opts.Clock
	if clock == nil {
		clock = NewClock(now())
	}
	logger := opts.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	timeout := opts.Timeout
	if timeout == nil {
		timeout = func() time.Duration { return 0 }
	}
	deep := opts.DeepExit
	if deep == nil {
		deep = func() bool { return false }
	}
	exit := opts.Exit
	if exit == nil {
		exit = func() {}
	}
	unloadTimeout := opts.UnloadTimeout
	if unloadTimeout <= 0 {
		unloadTimeout = defaultUnloadTimeout
	}
	reigniteTimeout := opts.ReigniteTimeout
	if reigniteTimeout <= 0 {
		reigniteTimeout = defaultReigniteTimeout
	}
	return &Controller{
		clock:           clock,
		backend:         opts.Backend,
		logger:          logger,
		timeout:         timeout,
		deep:            deep,
		exit:            exit,
		now:             now,
		unloadTimeout:   unloadTimeout,
		reigniteTimeout: reigniteTimeout,
		state:           StateActive,
		settled:         make(chan struct{}),
		drained:         closedChan(),
	}
}

func closedChan() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// Clock returns the activity clock, so the server can install its
// middleware.
func (c *Controller) Clock() *Clock { return c.clock }

// State reports the current lifecycle state.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Timeout is the currently resolved hub idle timeout (0 = off).
func (c *Controller) Timeout() time.Duration {
	if c == nil || c.timeout == nil {
		return 0
	}
	return c.timeout()
}

// Serving is the number of requests currently executing the real handler.
func (c *Controller) Serving() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.serving
}

// Handler wraps next with the ember lifecycle:
//   - while active it serves normally while counting the request;
//   - while ember it reignites the backend first (single-flight, so a burst
//     performs one reignite) and then serves;
//   - while a transition runs it waits for it to settle;
//   - health probes are answered minimally without reigniting.
func (c *Controller) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for {
			c.mu.Lock()
			state := c.state
			c.mu.Unlock()

			switch state {
			case StateActive:
				if isLongLivedPath(r.URL.Path) {
					// The SSE /events stream may outlive any idle window by
					// design; it must neither count as activity nor hold the
					// unload back.
					next.ServeHTTP(w, r)
					return
				}
				if served, done := c.beginServe(); served {
					next.ServeHTTP(w, r)
					done()
					return
				}
				// The state moved between the read and beginServe; retry.
			case StateEmber:
				if isMinimalPath(r.URL.Path) {
					serveMinimal(w)
					return
				}
				if err := c.reignite(r.Context()); err != nil {
					http.Error(w, `{"error":"hub is reigniting","retry":true}`, http.StatusServiceUnavailable)
					return
				}
			default: // Unloading / Reigniting
				if err := c.waitSettled(r.Context()); err != nil {
					http.Error(w, `{"error":"hub is busy","retry":true}`, http.StatusServiceUnavailable)
					return
				}
			}
		}
	})
}

// beginServe counts one request against the real handler. It refuses when a
// transition already owns the state, so the unload drain can never wait on a
// request that started after the decision.
func (c *Controller) beginServe() (bool, func()) {
	c.mu.Lock()
	if c.state != StateActive {
		c.mu.Unlock()
		return false, nil
	}
	if c.serving == 0 {
		c.drained = make(chan struct{})
	}
	c.serving++
	c.mu.Unlock()

	var once sync.Once
	return true, func() {
		once.Do(func() {
			c.mu.Lock()
			c.serving--
			if c.serving == 0 {
				close(c.drained)
			}
			c.mu.Unlock()
		})
	}
}

// waitSettled blocks until the state is Active or Ember, or ctx ends.
func (c *Controller) waitSettled(ctx context.Context) error {
	for {
		c.mu.Lock()
		state := c.state
		ch := c.settled
		c.mu.Unlock()
		if state == StateActive || state == StateEmber {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// setState stores st and wakes everyone waiting on a settled state when st is
// Active or Ember.
func (c *Controller) setState(st State) {
	c.mu.Lock()
	c.state = st
	if st == StateActive || st == StateEmber {
		close(c.settled)
		c.settled = make(chan struct{})
	}
	c.mu.Unlock()
}

// cas moves from one state to another; false when the state moved first.
func (c *Controller) cas(from, to State) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != from {
		return false
	}
	c.state = to
	return true
}

// reignite rebuilds the backend once for any number of concurrent callers.
// A failed reignite leaves the hub in ember state and forgets the result, so
// the next request retries instead of replaying the error forever.
func (c *Controller) reignite(ctx context.Context) error {
	_, err, _ := c.sf.Do("reignite", func() (any, error) {
		c.mu.Lock()
		state := c.state
		c.mu.Unlock()
		switch state {
		case StateActive:
			return nil, nil
		case StateEmber:
			// proceed below
		default:
			return nil, c.waitSettled(ctx)
		}
		if !c.cas(StateEmber, StateReigniting) {
			return nil, c.waitSettled(ctx)
		}

		c.logger.Info("Hub reigniting after ember unload")
		rctx, cancel := context.WithTimeout(ctx, c.reigniteTimeout)
		defer cancel()
		if err := c.backend.Reignite(rctx); err != nil {
			c.setState(StateEmber)
			c.sf.Forget("reignite")
			c.logger.Error("Hub reignite failed", zap.Error(err))
			return nil, err
		}
		c.clock.Touch(c.now())
		c.setState(StateActive)
		c.logger.Info("Hub reignited")
		return nil, nil
	})
	return err
}

// Run evaluates the idle policy until stop closes. It reads the timeout every
// round, so a hot-reloaded value changes the cadence without a restart.
func (c *Controller) Run(stop <-chan struct{}) {
	// A fresh serving run gets the full timeout window even if startup took a
	// while after the controller was built.
	c.clock.Touch(c.now())
	for {
		timeout := c.Timeout()
		wait := time.Second
		if timeout > 0 {
			wait = Tick(timeout)
		}
		timer := time.NewTimer(wait)
		select {
		case <-stop:
			timer.Stop()
			return
		case now := <-timer.C:
			c.Evaluate(now)
		}
	}
}

// Evaluate applies the idle policy at now: when the timeout is positive, the
// hub is active, no MCP call or other tracked request is running and the last
// MCP activity is old enough, it unloads. It is exported for tests; Run calls
// it once per tick.
func (c *Controller) Evaluate(now time.Time) {
	timeout := c.Timeout()
	if timeout <= 0 {
		return
	}
	if c.clock.InFlight() > 0 {
		return
	}
	if c.clock.IdleFor(now) < timeout {
		return
	}

	c.mu.Lock()
	if c.state != StateActive || c.serving > 0 {
		c.mu.Unlock()
		return
	}
	c.state = StateUnloading
	c.mu.Unlock()

	last := c.clock.LastActivity()
	c.logger.Info("Hub idle timeout reached, unloading heavy state",
		zap.Duration("hub_idle_timeout", timeout),
		zap.Duration("idle_for", now.Sub(last)),
		zap.Time("last_mcp_activity", last))

	ctx, cancel := context.WithTimeout(context.Background(), c.unloadTimeout)
	defer cancel()

	if !c.waitDrained(ctx) {
		c.setState(StateActive)
		c.logger.Warn("Hub unload aborted: a request is still in flight")
		return
	}
	if c.clock.InFlight() > 0 {
		c.setState(StateActive)
		c.logger.Warn("Hub unload aborted: an MCP call is still in flight")
		return
	}

	if err := c.backend.Unload(ctx); err != nil {
		c.setState(StateActive)
		c.logger.Error("Hub unload failed", zap.Error(err))
		return
	}

	pss := ReadPSS()
	c.setState(StateEmber)
	c.logger.Info("Hub unloaded to ember state; the listener stays up",
		zap.Int64("pss_kb", pss))

	if c.deep() {
		c.logger.Info("Hub deep-exit mode enabled, exiting after unload")
		c.exit()
	}
}

// waitDrained waits until no request is executing the real handler, or ctx
// ends.
func (c *Controller) waitDrained(ctx context.Context) bool {
	c.mu.Lock()
	if c.serving == 0 {
		c.mu.Unlock()
		return true
	}
	ch := c.drained
	c.mu.Unlock()
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}

// isMinimalPath is the small always-available surface: health probes must
// answer even while the runtime is unloaded.
func isMinimalPath(p string) bool {
	switch p {
	case "/healthz", "/readyz", "/livez", "/health", "/ready":
		return true
	default:
		return false
	}
}

// isLongLivedPath reports requests that may outlive any idle window: the SSE
// /events stream. They are served without being counted against the unload
// drain (they hold no heavy runtime work beyond a subscription).
func isLongLivedPath(p string) bool {
	return p == "/events"
}

func serveMinimal(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// ReleaseHeap returns the garbage heap to the OS. It temporarily lowers the
// soft memory limit to the live heap plus headroom so the GC works hard once,
// then restores the operator's limit. Safe to call from any goroutine, but it
// is a stop-the-world-ish operation: the unload path calls it when idle.
func ReleaseHeap() {
	headroom := int64(64 << 20)
	live := liveHeapBytes()
	previous := debug.SetMemoryLimit(live + headroom)
	debug.FreeOSMemory()
	debug.SetMemoryLimit(previous)
}

func liveHeapBytes() int64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
