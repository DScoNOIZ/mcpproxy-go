package config

import (
	"strings"
	"testing"
	"time"
)

func hubTestDur(d time.Duration) *Duration {
	v := Duration(d)
	return &v
}

// TestHubIdleTimeoutTriState pins the contract: nil = OFF (the default), an
// explicit 0 = OFF too, and a positive value is the timeout.
func TestHubIdleTimeoutTriState(t *testing.T) {
	c := &Config{}
	if got := c.ResolveHubIdleTimeout(); got != 0 {
		t.Fatalf("unset hub_idle_timeout = %s, want OFF", got)
	}
	c.HubIdleTimeout = hubTestDur(0)
	if got := c.ResolveHubIdleTimeout(); got != 0 {
		t.Fatalf("explicit 0 hub_idle_timeout = %s, want OFF", got)
	}
	c.HubIdleTimeout = hubTestDur(30 * time.Minute)
	if got := c.ResolveHubIdleTimeout(); got != 30*time.Minute {
		t.Fatalf("hub_idle_timeout = %s, want 30m", got)
	}
}

// TestHubIdleTimeoutValidation pins {0} ∪ [1m, 24h], with the JSON key named in
// the error so an operator can find the offending field.
func TestHubIdleTimeoutValidation(t *testing.T) {
	for _, bad := range []time.Duration{time.Second, 30 * time.Second, 24*time.Hour + time.Second} {
		c := &Config{}
		c.HubIdleTimeout = hubTestDur(bad)
		err := c.Validate()
		if err == nil || !strings.Contains(err.Error(), "hub_idle_timeout") {
			t.Errorf("hub_idle_timeout=%s: Validate() error = %v, want hub_idle_timeout error", bad, err)
		}
	}
	for _, ok := range []time.Duration{0, time.Minute, 15 * time.Minute, 24 * time.Hour} {
		c := &Config{}
		c.HubIdleTimeout = hubTestDur(ok)
		if err := c.Validate(); err != nil && strings.Contains(err.Error(), "hub_idle_timeout") {
			t.Errorf("hub_idle_timeout=%s: Validate() error = %v", ok, err)
		}
	}
}

// TestHubIdleDeepExitDefault pins that the deep exit is opt-in.
func TestHubIdleDeepExitDefault(t *testing.T) {
	c := &Config{}
	if c.HubIdleDeepExit {
		t.Fatal("hub_idle_deep_exit defaults to true, want false")
	}
}
