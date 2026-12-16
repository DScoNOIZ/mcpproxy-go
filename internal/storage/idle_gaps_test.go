package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.etcd.io/bbolt"
	"go.uber.org/zap"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/config"
)

func idleGapsTestConfig(name string) *config.ServerConfig {
	return &config.ServerConfig{
		Name:    name,
		URL:     "http://127.0.0.1:9999/mcp",
		Enabled: true,
	}
}

// TestUpstreamIdleGapsRoundTrip proves the persistence contract end to end:
// gaps written on a disconnect/wake edge survive in the row, come back equal,
// and the loaded slice is a copy the caller cannot use to corrupt the store.
func TestUpstreamIdleGapsRoundTrip(t *testing.T) {
	m, err := NewManager(t.TempDir(), zap.NewNop().Sugar())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })

	require.NoError(t, m.SaveUpstreamServer(idleGapsTestConfig("s")))
	gaps := []time.Duration{time.Minute, 30 * time.Minute, 2 * time.Hour}
	require.NoError(t, m.SaveUpstreamIdleGaps("s", gaps))

	loaded := m.GetUpstreamIdleGaps("s")
	require.Equal(t, gaps, loaded)

	// Mutating the loaded slice must not affect the stored history.
	loaded[0] = time.Nanosecond
	require.Equal(t, gaps, m.GetUpstreamIdleGaps("s"))

	// Rewriting gaps replaces the history in full.
	smaller := []time.Duration{5 * time.Minute}
	require.NoError(t, m.SaveUpstreamIdleGaps("s", smaller))
	require.Equal(t, smaller, m.GetUpstreamIdleGaps("s"))
}

// TestUpstreamIdleGapsAbsentRow proves absent/corrupt histories read as empty
// and that persisting gaps for a server with no row is a no-op, not a create.
func TestUpstreamIdleGapsAbsentRow(t *testing.T) {
	m, err := NewManager(t.TempDir(), zap.NewNop().Sugar())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })

	require.Nil(t, m.GetUpstreamIdleGaps("missing"))
	require.NoError(t, m.SaveUpstreamIdleGaps("missing", []time.Duration{time.Minute}))
	require.Nil(t, m.GetUpstreamIdleGaps("missing"))
}

// TestUpstreamIdleGapsPreservesStampsAndQuarantine is the regression test for
// the SaveUpstreamServer write path this API replaces: a full record rewrite
// of a config-built ServerConfig zeroes the row's commit stamps and (without
// the guard) its quarantine. The targeted write must leave both byte-equal.
func TestUpstreamIdleGapsPreservesStampsAndQuarantine(t *testing.T) {
	m, err := NewManager(t.TempDir(), zap.NewNop().Sugar())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })

	sc := idleGapsTestConfig("s")
	sc.Quarantined = true
	sc.MarkQuarantineExplicitlySet(true)
	require.NoError(t, m.SaveUpstreamServer(sc))

	// Stamp the row the way a commit does, then persist gaps out of band.
	bolt := m.GetBoltDB()
	require.NoError(t, bolt.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(UpstreamsBucket))
		record := &UpstreamRecord{}
		if err := record.UnmarshalBinary(bucket.Get([]byte("s"))); err != nil {
			return err
		}
		record.Generation = 7
		record.Incarnation = 5
		record.OAuthEpoch = 6
		data, err := record.MarshalBinary()
		if err != nil {
			return err
		}
		return bucket.Put([]byte("s"), data)
	}))

	require.NoError(t, m.SaveUpstreamIdleGaps("s", []time.Duration{time.Minute}))

	stored, err := bolt.GetUpstream("s")
	require.NoError(t, err)
	require.Equal(t, int64(7), stored.Generation)
	require.Equal(t, int64(5), stored.Incarnation)
	require.Equal(t, int64(6), stored.OAuthEpoch)
	require.True(t, stored.Quarantined, "targeted gap write keeps the quarantine")
	require.Equal(t, []time.Duration{time.Minute}, stored.IdleSleepGaps)
}

// TestUpstreamIdleGapsCorruptRecord proves a corrupt row degrades to "no
// history" on read and refuses the targeted write instead of overwriting.
func TestUpstreamIdleGapsCorruptRecord(t *testing.T) {
	m, err := NewManager(t.TempDir(), zap.NewNop().Sugar())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })

	require.NoError(t, m.SaveUpstreamServer(idleGapsTestConfig("s")))
	bolt := m.GetBoltDB()
	require.NoError(t, bolt.db.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket([]byte(UpstreamsBucket)).Put([]byte("s"), []byte("{not json"))
	}))

	require.Nil(t, m.GetUpstreamIdleGaps("s"))
	require.Error(t, m.SaveUpstreamIdleGaps("s", []time.Duration{time.Minute}))
}

// TestServerRowMatchesIgnoresIdleGaps pins the projection invariant: a
// gap-only difference between the live config (which never carries gaps) and
// the stored row must not look like a config change, or every commit would
// rewrite the row and wipe the history with the live config's nil gaps.
func TestServerRowMatchesIgnoresIdleGaps(t *testing.T) {
	live := idleGapsTestConfig("s")
	stored := idleGapsTestConfig("s")
	stored.IdleSleepGaps = []time.Duration{time.Minute, time.Hour}
	require.True(t, ServerRowMatches(live, stored), "gap-only difference is not a config change")

	changed := idleGapsTestConfig("s")
	changed.URL = "http://127.0.0.1:9998/mcp"
	require.False(t, ServerRowMatches(changed, stored), "a real field change still rewrites the row")
}

// TestWithStoredIdleGaps lives in internal/runtime/idle_gaps_commit_test.go:
// withStoredIdleGaps is a runtime-package helper, this file is package storage.
