package bluetooth

import (
	"strings"
	"testing"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

func TestSnapshotForDevices(t *testing.T) {
	now := time.Now()

	// No devices -> offline snapshot with no readings so the dashboard hides it.
	empty := snapshotFor(nil, now)
	if empty.Status != core.StatusOffline || len(empty.Readings) != 0 {
		t.Fatalf("empty bluetooth snapshot = %+v, want offline with no readings", empty)
	}

	// Duplicate interfaces of the same physical headset collapse to one entry,
	// and the lowest-battery device leads while hover lists every device.
	snap := snapshotFor([]Device{
		{ID: "container-1", Name: "AirPods Pro Hands-Free AG", Battery: 80},
		{ID: "container-1", Name: "AirPods Pro", Battery: 80},
		{ID: "container-2", Name: "MX Keys", Battery: 22},
	}, now)

	if snap.Status != core.StatusOK {
		t.Fatalf("status = %v, want OK", snap.Status)
	}
	if snap.Title != "MX Keys" {
		t.Errorf("lead device = %q, want MX Keys (lowest battery)", snap.Title)
	}
	bat, ok := snap.Reading("battery")
	if !ok || bat.Value != 22 || bat.Severity != core.SeverityWarn {
		t.Errorf("battery reading = (%+v, %v), want 22%% warn", bat, ok)
	}
	if !strings.Contains(bat.Tooltip, "AirPods Pro  80%") || !strings.Contains(bat.Tooltip, "MX Keys  22%") {
		t.Errorf("tooltip = %q, want both devices listed", bat.Tooltip)
	}
	link, ok := snap.Reading("link")
	if !ok || link.Text != "蓝牙 · 2 台" {
		t.Errorf("link reading = (%+v, %v), want 蓝牙 · 2 台", link, ok)
	}
}

func TestScanDevicesSmoke(t *testing.T) {
	// Real Windows PnP query must succeed cleanly even when no Bluetooth
	// battery devices are connected.
	devices, err := scanDevices()
	if err != nil {
		t.Fatalf("scanDevices failed: %v", err)
	}
	for _, d := range devices {
		if d.Battery < 0 || d.Battery > 100 {
			t.Errorf("out-of-range battery %+v", d)
		}
	}
}

func TestPollSkipsDuplicatePublish(t *testing.T) {
	m := Manifest()
	env := plugin.NewEnv("bluetooth", m, plugin.NewSettings(m.Settings))
	publishes := 0
	env.SetPublishHook(func(string, core.Snapshot) { publishes++ })

	current := []Device{{ID: "dev-1", Name: "AirPods Pro", Battery: 80}}
	in := &instance{
		env:     env,
		scan:    func() ([]Device, error) { return current, nil },
		visible: true,
	}

	in.Poll()
	in.Poll()
	if publishes != 1 {
		t.Fatalf("duplicate identical polls published %d times, want 1", publishes)
	}

	current = []Device{{ID: "dev-1", Name: "AirPods Pro", Battery: 75}}
	in.Poll()
	if publishes != 2 {
		t.Fatalf("battery drop published %d times, want 2", publishes)
	}
}
