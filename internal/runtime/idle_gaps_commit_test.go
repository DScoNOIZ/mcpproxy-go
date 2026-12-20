package runtime

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/config"
)

func idleGapsCommitTestConfig(name string) *config.ServerConfig {
	return &config.ServerConfig{
		Name:    name,
		URL:     "http://127.0.0.1:9999/mcp",
		Enabled: true,
	}
}

// TestWithStoredIdleGaps pins the commit-side carry: a row rewritten for an
// unrelated field change keeps the stored history, the input config is not
// mutated, and rows without stored history pass through untouched.
func TestWithStoredIdleGaps(t *testing.T) {
	live := idleGapsCommitTestConfig("s")
	live.URL = "http://127.0.0.1:9998/mcp"
	stored := idleGapsCommitTestConfig("s")
	stored.IdleSleepGaps = []time.Duration{time.Minute}

	merged := withStoredIdleGaps(live, stored)
	require.Equal(t, []time.Duration{time.Minute}, merged.IdleSleepGaps)
	require.Equal(t, "http://127.0.0.1:9998/mcp", merged.URL)
	require.Nil(t, live.IdleSleepGaps, "the live config is never mutated")
	require.NotSame(t, live, merged)

	require.Same(t, live, withStoredIdleGaps(live, nil))
	require.Same(t, live, withStoredIdleGaps(live, idleGapsCommitTestConfig("s")))
	require.Nil(t, withStoredIdleGaps(nil, stored))
}
