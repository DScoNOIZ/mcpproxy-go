package hubidle

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeBackend stands in for the upstream manager: it records calls and can
// fail or block either transition.
type fakeBackend struct {
	mu              sync.Mutex
	unloads         int
	reignites       int
	unloadErr       error
	reigniteErr     error
	unloadGate      chan struct{} // when non-nil, Unload waits for close
	reigniteGate    chan struct{} // when non-nil, Reignite waits for close
	reigniteStarted chan struct{} // receives once when Reignite is entered
}

func (f *fakeBackend) Unload(ctx context.Context) error {
	f.mu.Lock()
	f.unloads++
	gate := f.unloadGate
	err := f.unloadErr
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err != nil {
		return err
	}
	return nil
}

func (f *fakeBackend) Reignite(ctx context.Context) error {
	f.mu.Lock()
	f.reignites++
	gate := f.reigniteGate
	started := f.reigniteStarted
	err := f.reigniteErr
	f.mu.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (f *fakeBackend) counts() (unloads, reignites int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unloads, f.reignites
}

func newTestController(t *testing.T, backend Backend, timeout time.Duration) (*Controller, *Clock, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := NewClock(now)
	c := NewController(Options{
		Clock:   clock,
		Backend: backend,
		Timeout: func() time.Duration { return timeout },
		Now:     func() time.Time { return now },
	})
	return c, clock, &now
}

func TestEvaluateDisabledTimeout(t *testing.T) {
	backend := &fakeBackend{}
	c, _, now := newTestController(t, backend, 0)
	c.Evaluate(now.Add(24 * time.Hour))
	if unloads, _ := backend.counts(); unloads != 0 {
		t.Fatalf("unloads with timeout 0 = %d, want 0", unloads)
	}
	if got := c.State(); got != StateActive {
		t.Fatalf("state = %s, want active", got)
	}
}

func TestEvaluateUnloadsAndReignites(t *testing.T) {
	backend := &fakeBackend{}
	c, _, now := newTestController(t, backend, 10*time.Minute)

	c.Evaluate(now.Add(11 * time.Minute))
	if unloads, _ := backend.counts(); unloads != 1 {
		t.Fatalf("unloads = %d, want 1", unloads)
	}
	if got := c.State(); got != StateEmber {
		t.Fatalf("state = %s, want ember", got)
	}

	// Health probes answer minimally without reigniting.
	rec := httptest.NewRecorder()
	c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("health probe reached the real handler")
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", rec.Code)
	}
	if _, reignites := backend.counts(); reignites != 0 {
		t.Fatalf("reignites after health probe = %d, want 0", reignites)
	}

	// The first real request reignites and is served normally.
	rec = httptest.NewRecorder()
	c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp/call", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("served status = %d, want 418", rec.Code)
	}
	if _, reignites := backend.counts(); reignites != 1 {
		t.Fatalf("reignites = %d, want 1", reignites)
	}
	if got := c.State(); got != StateActive {
		t.Fatalf("state after reignite = %s, want active", got)
	}
}

func TestEvaluateHonorsInFlightMCPCall(t *testing.T) {
	backend := &fakeBackend{}
	c, clock, now := newTestController(t, backend, 10*time.Minute)

	done := clock.Begin(*now)
	c.Evaluate(now.Add(time.Hour))
	if unloads, _ := backend.counts(); unloads != 0 {
		t.Fatalf("unloads while an MCP call is in flight = %d, want 0", unloads)
	}
	done(*now)
	c.Evaluate(now.Add(time.Hour))
	if unloads, _ := backend.counts(); unloads != 1 {
		t.Fatalf("unloads after the call finished = %d, want 1", unloads)
	}
}

func TestEvaluateHonorsServingRequest(t *testing.T) {
	backend := &fakeBackend{}
	c, _, now := newTestController(t, backend, 10*time.Minute)

	entered := make(chan struct{})
	release := make(chan struct{})
	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	}))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	<-entered

	c.Evaluate(now.Add(time.Hour))
	if unloads, _ := backend.counts(); unloads != 0 {
		t.Fatalf("unloads while a request is being served = %d, want 0", unloads)
	}
	close(release)
}

func TestEvaluateAbortsWhenDrainTimesOut(t *testing.T) {
	backend := &fakeBackend{}
	c, _, now := newTestController(t, backend, 10*time.Minute)
	c.unloadTimeout = 50 * time.Millisecond

	entered := make(chan struct{})
	release := make(chan struct{})
	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	}))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	<-entered

	c.Evaluate(now.Add(time.Hour))
	if unloads, _ := backend.counts(); unloads != 0 {
		t.Fatalf("unloads after a timed-out drain = %d, want 0", unloads)
	}
	if got := c.State(); got != StateActive {
		t.Fatalf("state after aborted unload = %s, want active", got)
	}
	close(release)
}

func TestReigniteIsSingleFlight(t *testing.T) {
	backend := &fakeBackend{
		reigniteGate:    make(chan struct{}),
		reigniteStarted: make(chan struct{}, 1),
	}
	c, _, now := newTestController(t, backend, 10*time.Minute)
	c.Evaluate(now.Add(11 * time.Minute))

	var wg sync.WaitGroup
	var served atomic.Int32
	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
	}))
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp/call", nil))
		}()
	}
	<-backend.reigniteStarted // every caller now overlaps inside the reignite
	close(backend.reigniteGate)
	wg.Wait()
	if _, reignites := backend.counts(); reignites != 1 {
		t.Fatalf("reignites for 8 concurrent requests = %d, want 1", reignites)
	}
	if got := served.Load(); got != 8 {
		t.Fatalf("served = %d, want 8", got)
	}
}

func TestReigniteFailureReturnsErrorAndRetries(t *testing.T) {
	backend := &fakeBackend{reigniteErr: errors.New("upstream unavailable")}
	c, _, now := newTestController(t, backend, 10*time.Minute)
	c.Evaluate(now.Add(11 * time.Minute))

	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp/call", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status on failed reignite = %d, want 503", rec.Code)
	}
	if got := c.State(); got != StateEmber {
		t.Fatalf("state after failed reignite = %s, want ember", got)
	}

	// The failure is forgotten: the next request retries and succeeds.
	backend.mu.Lock()
	backend.reigniteErr = nil
	backend.mu.Unlock()
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp/call", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status after retry = %d, want 200", rec.Code)
	}
	if _, reignites := backend.counts(); reignites != 2 {
		t.Fatalf("reignites = %d, want 2 (one failed, one retried)", reignites)
	}
}

func TestDeepExitRunsExitAfterUnload(t *testing.T) {
	backend := &fakeBackend{}
	var exited atomic.Int32
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	c := NewController(Options{
		Clock:    NewClock(now),
		Backend:  backend,
		Timeout:  func() time.Duration { return 10 * time.Minute },
		DeepExit: func() bool { return true },
		Exit:     func() { exited.Add(1) },
		Now:      func() time.Time { return now },
	})
	c.Evaluate(now.Add(11 * time.Minute))
	if got := exited.Load(); got != 1 {
		t.Fatalf("exit calls = %d, want 1", got)
	}
	if got := c.State(); got != StateEmber {
		t.Fatalf("state = %s, want ember before exit", got)
	}
}

func TestUnloadFailureReturnsToActive(t *testing.T) {
	backend := &fakeBackend{unloadErr: errors.New("boom")}
	c, _, now := newTestController(t, backend, 10*time.Minute)
	c.Evaluate(now.Add(11 * time.Minute))
	if got := c.State(); got != StateActive {
		t.Fatalf("state after failed unload = %s, want active", got)
	}
}

func TestEvaluateDoesNotWaitForEventsStream(t *testing.T) {
	backend := &fakeBackend{}
	c, _, now := newTestController(t, backend, 10*time.Minute)

	entered := make(chan struct{})
	release := make(chan struct{})
	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	}))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/events", nil))
	<-entered

	c.Evaluate(now.Add(time.Hour))
	if unloads, _ := backend.counts(); unloads != 1 {
		t.Fatalf("unloads with an open /events stream = %d, want 1", unloads)
	}
	close(release)
}
