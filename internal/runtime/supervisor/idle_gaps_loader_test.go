package supervisor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/config"
)

// TestIdleSleep_LoaderSeedsGapsOnFirstAllocation pins the restart contract:
// when a server's adaptive counters are first allocated, the supervisor seeds
// them with the persisted gap history from storage, exactly once. Adaptive is
// opt-in, so the config asks for it; the default stays off.
func TestIdleSleep_LoaderSeedsGapsOnFirstAllocation(t *testing.T) {
	old := time.Now().Add(-20 * time.Minute)
	srv := &config.ServerConfig{Name: "s", Enabled: true, ReconnectOnUse: true}
	retained := retainedConnected(true, old, old)
	retained.Idle = nil
	sup, _, snap := idleSleepFixture(t, &config.Config{IdleSleepMode: "adaptive"}, srv, retained)

	gaps := []time.Duration{5 * time.Minute, 40 * time.Minute}
	loads := 0
	sup.SetIdleGapsLoader(func(name string) []time.Duration {
		loads++
		require.Equal(t, "s", name)
		return append([]time.Duration(nil), gaps...)
	})

	actual := &ServerState{Name: "s", Connected: true, LastActivity: old, ConnectedAt: old}
	sup.updateSnapshot(snap, map[string]*ServerState{"s": actual})

	updated := sup.CurrentSnapshot().Servers["s"]
	require.NotNil(t, updated.Idle)
	require.Equal(t, gaps, updated.Idle.Gaps, "persisted history seeds the counters")
	require.Equal(t, 1, loads, "the loader runs once, at first allocation")

	// A later reconcile keeps the counters: no second load, history kept.
	sup.updateSnapshot(snap, map[string]*ServerState{"s": updated})
	require.Equal(t, 1, loads)
	require.Equal(t, gaps, sup.CurrentSnapshot().Servers["s"].Idle.Gaps)
}

// TestIdleSleep_DefaultOffAllocatesNoCounters pins the default-off contract:
// in fixed mode (the default) no adaptive counters are allocated, so the v1
// behaviour is unchanged. With adaptive opted in and no loader, an absent row
// or a corrupt record both mean no history (fresh start).
func TestIdleSleep_DefaultOffAllocatesNoCounters(t *testing.T) {
	old := time.Now().Add(-20 * time.Minute)
	srv := &config.ServerConfig{Name: "s", Enabled: true, ReconnectOnUse: true}
	retained := retainedConnected(true, old, old)
	retained.Idle = nil
	sup, _, snap := idleSleepFixture(t, &config.Config{}, srv, retained)

	actual := &ServerState{Name: "s", Connected: true, LastActivity: old, ConnectedAt: old}
	sup.updateSnapshot(snap, map[string]*ServerState{"s": actual})
	require.Nil(t, sup.CurrentSnapshot().Servers["s"].Idle, "fixed mode keeps no counters")

	adaptive, _, adaptiveSnap := idleSleepFixture(t, &config.Config{IdleSleepMode: "adaptive"}, srv, retainedConnected(true, old, old))
	adaptive.updateSnapshot(adaptiveSnap, map[string]*ServerState{"s": actual})
	updated := adaptive.CurrentSnapshot().Servers["s"]
	require.NotNil(t, updated.Idle, "adaptive mode allocates counters")
	require.Empty(t, updated.Idle.Gaps, "no loader means no history")
}
