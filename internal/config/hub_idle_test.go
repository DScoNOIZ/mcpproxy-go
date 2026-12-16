package config

import (
	"strings"
	"testing"
	"time"
)

// TestHubIdleTimeoutTriState pins the contract: nil = OFF (the default),
// explicit 0 = OFF, positive = that interval.
func TestHubIdleTimeoutTriState(t *testing.T) {
	c := &Config{}
	if got := c.ResolveHubIdleTimeout(); got != 0 {
		t.Fatalf("unset hub_idle_timeout = %s, want OFF", got)
	}
	c.HubIdleTimeout = idleSleepDur(0)
	if got := c.ResolveHubIdleTimeout(); got != 0 {
		t.Fatalf("explicit 0 hub_idle_timeout = %s, want OFF", got)
	}
	c.HubIdleTimeout = idleSleepDur(30 * time.Minute)
	if got := c.ResolveHubIdleTimeout(); got != 30*time.Minute {
		t.Fatalf("hub_idle_timeout = %s, want 30m", got)
	}
}

// TestHubIdleTimeoutValidation pins {0} ∪ [1m, 24h], with the JSON key named in
// the error.
func TestHubIdleTimeoutValidation(t *testing.T) {
	for _, bad := range []time.Duration{30 * time.Second, 25 * time.Hour} {
		c := DefaultConfig()
		c.HubIdleTimeout = idleSleepDur(bad)
		err := c.Validate()
		if err == nil || !strings.Contains(err.Error(), "hub_idle_timeout") {
			t.Errorf("hub_idle_timeout=%s: Validate() error = %v, want hub_idle_timeout error", bad, err)
		}
	}
	for _, ok := range []time.Duration{0, time.Minute, 24 * time.Hour} {
		c := DefaultConfig()
		c.HubIdleTimeout = idleSleepDur(ok)
		if err := c.Validate(); err != nil {
			t.Errorf("hub_idle_timeout=%s: Validate() error = %v", ok, err)
		}
	}
}
