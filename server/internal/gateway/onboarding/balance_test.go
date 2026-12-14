package onboarding

import (
	"testing"

	"configflow/internal/oxidns"
)

func TestBalancePreservesGatewayFallback(t *testing.T) {
	p, err := oxidns.ProfileFromJSON([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	applied, err := oxidns.ApplyCommonSettings(oxidns.DefaultSettings(), oxidns.M(
		"fallback_dns", "- addr: 192.0.2.1\n- addr: 192.0.2.2\n",
		"fallback_strategy", "weighted_random", "fallback_weights", oxidns.L(2),
		"fallback_groups", oxidns.L(oxidns.M("size", 2, "concurrent", 2)),
	), p, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckNativeDNSPath(applied.Settings, true); err != nil {
		t.Fatal(err)
	}
	if restored, err := PrepareNativeFallback(applied.Settings); err != nil || restored != applied.Settings {
		t.Fatalf("gateway must keep the active fallback graph: %v", err)
	}
}
