//go:build windows

package system

import "testing"

func TestResolvePowerPlanSupportsModernStandbyOverlays(t *testing.T) {
	cases := []struct {
		name       string
		scheme     guid
		hasScheme  bool
		overlay    guid
		hasOverlay bool
		want       string
	}{
		{"classic saver wins", guidPowerSaver, true, guidOverlayBestPerf, true, PowerPlanSaver},
		{"classic high perf wins", guidHighPerf, true, guidOverlayBetterBattery, true, PowerPlanHigh},
		{"S0ix balanced + better battery overlay", guidBalanced, true, guidOverlayBetterBattery, true, PowerPlanSaver},
		{"S0ix balanced + best perf overlay", guidBalanced, true, guidOverlayBestPerf, true, PowerPlanHigh},
		{"S0ix balanced + zero overlay", guidBalanced, true, guidOverlayBalanced, true, PowerPlanBalanced},
		{"S0ix balanced without overlay API", guidBalanced, true, guid{}, false, PowerPlanBalanced},
		{"overlay only fallback", guid{}, false, guidOverlayBestPerf, true, PowerPlanHigh},
		{"unknown custom scheme no overlay", guid{Data1: 0x12345678}, true, guid{}, false, ""},
	}
	for _, tc := range cases {
		if got := resolvePowerPlan(tc.scheme, tc.hasScheme, tc.overlay, tc.hasOverlay); got != tc.want {
			t.Errorf("%s: resolvePowerPlan() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
