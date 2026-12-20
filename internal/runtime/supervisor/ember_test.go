package supervisor

import (
	"testing"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/config"
	"github.com/smart-mcp-proxy/mcpproxy-go/internal/runtime/configsvc"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestEmberQuiesceHoldsReconcileDispatch proves the reversible ember hold: a
// disconnected server that reconcile would normally reconnect stays down while
// quiesced, and ResumeFromEmber lets the normal loop take over again.
func TestEmberQuiesceHoldsReconcileDispatch(t *testing.T) {
	srv := &config.ServerConfig{Name: "s", Enabled: true, ReconnectOnUse: true}
	up := NewMockUpstreamAdapter()
	t.Cleanup(up.Close)
	require.NoError(t, up.AddServer("s", srv))

	svc := configsvc.NewService(&config.Config{Servers: []*config.ServerConfig{srv}}, "", zap.NewNop())
	sup := New(svc, up, zap.NewNop())
	snap := svc.Current()

	// Baseline: an unquiesced reconcile reconnects the disconnected server.
	require.NoError(t, sup.reconcile(snap))
	sup.drainActions()
	up.mu.Lock()
	connected := up.states["s"].Connected
	up.mu.Unlock()
	require.True(t, connected, "baseline reconcile must connect the server")

	require.NoError(t, up.DisconnectServer("s"))
	sup.QuiesceForEmber()
	require.True(t, sup.EmberQuiesced())

	require.NoError(t, sup.reconcile(snap))
	sup.drainActions()
	up.mu.Lock()
	connected = up.states["s"].Connected
	up.mu.Unlock()
	require.False(t, connected, "a quiesced supervisor must not reconnect the server")

	// Reignite path: clear the hold and let the supervisor reconcile again.
	sup.ResumeFromEmber()
	require.False(t, sup.EmberQuiesced())
	require.NoError(t, sup.reconcile(snap))
	sup.drainActions()
	up.mu.Lock()
	connected = up.states["s"].Connected
	up.mu.Unlock()
	require.True(t, connected, "resumed reconcile must reconnect the server")
}
