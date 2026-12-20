package runtime

import (
	"context"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/hubidle"
	"go.uber.org/zap"
)

// UnloadForEmber releases the hub's heavy runtime state for the ember idle
// state (hub_idle_timeout): it holds reconcile dispatch, disconnects every
// upstream client (their MCP sessions, transports and tool inventories are the
// dominant memory), drops memoized caches and returns the freed heap to the
// OS. The HTTP listener, storage and the search index stay open - they are
// needed to answer the next request and have no reversible close.
//
// It is the hubidle.Backend implementation. ReigniteFromEmber rebuilds what it
// released, so UnloadForEmber never destroys anything permanently.
func (r *Runtime) UnloadForEmber(ctx context.Context) error {
	// 1. Stop accepting new heavy work: hold reconcile dispatch and wait for
	// the actions already running.
	if r.supervisor != nil {
		r.supervisor.QuiesceForEmber()
	}

	// 2. Release upstream clients/transports. Disconnect (not ShutdownAll):
	// it is reversible and keeps the OAuth/Docker monitors alive.
	if r.upstreamManager != nil {
		for _, name := range r.upstreamManager.GetAllServerNames() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := r.upstreamManager.DisconnectServer(name); err != nil && r.logger != nil {
				r.logger.Debug("Ember unload: disconnect failed",
					zap.String("server", name), zap.Error(err))
			}
		}
	}

	// 3. Drop memoized caches. Derived data only: every entry re-computes on
	// demand after reignite.
	if r.sigCache != nil {
		r.sigCache.Reset()
	}
	r.tokenSavingsMu.Lock()
	r.tokenSavingsCache = nil
	r.tokenSavingsMu.Unlock()

	// 4. Return the heap to the OS.
	hubidle.ReleaseHeap()

	if r.logger != nil {
		r.logger.Info("Hub unloaded for ember idle", zap.Int64("pss_kb", hubidle.ReadPSS()))
	}
	return nil
}

// ReigniteFromEmber rebuilds the state UnloadForEmber released: it reconnects
// every enabled upstream (ConnectAll skips sleeping servers and disabled
// ones) and then resumes reconcile dispatch. A connect error is returned so
// the caller keeps the hub in ember state and retries on the next request.
func (r *Runtime) ReigniteFromEmber(ctx context.Context) error {
	var err error
	if r.upstreamManager != nil {
		err = r.upstreamManager.ConnectAll(ctx)
	}
	if err != nil {
		return err
	}
	if r.supervisor != nil {
		r.supervisor.ResumeFromEmber()
	}
	if r.logger != nil {
		r.logger.Info("Hub reignited from ember idle")
	}
	return nil
}
