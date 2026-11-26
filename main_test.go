package main

import (
	"testing"

	"seeall/internal/app"
	"seeall/internal/core"
)

func TestTrayMetricModes(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	h.Inject("mouse", core.Snapshot{
		Status: core.StatusOffline,
		Readings: []core.Reading{
			{ID: "battery", Value: 0, Unit: core.UnitPercent, Severity: core.SeverityOffline},
		},
	})
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 88,
		Readings: []core.Reading{
			{ID: "cpu", Value: 23, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "mem", Value: 64, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "temp", Value: 58, Text: "58°C", Severity: core.SeverityOK},
		},
	})

	// Auto falls back to system health when the mouse is offline.
	st, ok := trayMetric(h.Instances(), app.TrayAuto, true)
	if !ok || st.Level != 88 || st.Offline {
		t.Fatalf("auto with offline mouse = (%+v, %v), want health 88", st, ok)
	}

	// Explicit mouse mode still shows the offline mouse ring.
	st, ok = trayMetric(h.Instances(), app.TrayMouse, true)
	if !ok || !st.Offline {
		t.Fatalf("mouse mode with offline mouse = (%+v, %v), want offline", st, ok)
	}

	// Once the mouse comes online, auto prefers the device battery.
	h.Inject("mouse", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "battery", Value: 72, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})
	st, ok = trayMetric(h.Instances(), app.TrayAuto, true)
	if !ok || st.Level != 72 {
		t.Fatalf("auto with online mouse = (%+v, %v), want battery 72", st, ok)
	}

	for mode, want := range map[string]float64{
		app.TrayHealth: 88,
		app.TrayCPU:    23,
		app.TrayMem:    64,
		app.TrayTemp:   58,
	} {
		st, ok = trayMetric(h.Instances(), mode, true)
		if !ok || st.Level != want {
			t.Errorf("mode %q = (%+v, %v), want level %v", mode, st, ok, want)
		}
	}
}
