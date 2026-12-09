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
		t.Logf("detected bluetooth device: id=%s name=%q battery=%d%% kind=%q", d.ID, d.Name, d.Battery, d.Kind)
		if d.Battery < 0 || d.Battery > 100 {
			t.Errorf("out-of-range battery %+v", d)
		}
	}
}

func TestResolveNodesClassicHFPHeadsetAndDisconnectedCache(t *testing.T) {
	// Models the exact Windows 10/11 PnP tree of a connected Classic Bluetooth
	// headset (e.g. OPPO Enco Air2 Pro / AirPods):
	//   - Primary BTHENUM\DEV_* node carries IsConnected=true and clean name
	//   - HFP Hands-Free AG child node carries DEVPKEY_Bluetooth_Battery=70
	//     but reports IsConnected=false on itself
	// Plus a disconnected headset whose HFP node still caches a stale battery=45
	// while every node in its container reports IsConnected=false.
	nodes := []pnpNode{
		{
			InstanceID:     `BTHENUM\DEV_84D352864DA4\9&146CFE7E&0&BLUETOOTHDEVICE_84D352864DA4`,
			ContainerID:    "5cccba74-cc0e-5df9-a357-ad201e2c01db",
			Name:           "OPPO Enco Air2 Pro",
			Connected:      true,
			ConnectedKnown: true,
		},
		{
			InstanceID:     `BTHENUM\{0000111E-0000-1000-8000-00805F9B34FB}_VID&000102B0_PID&0000\9&146CFE7E&0&84D352864DA4_C00000000`,
			ContainerID:    "5cccba74-cc0e-5df9-a357-ad201e2c01db",
			Name:           "OPPO Enco Air2 Pro Hands-Free AG",
			Battery:        70,
			HasBattery:     true,
			Connected:      false,
			ConnectedKnown: true,
		},
		{
			InstanceID:     `BTHENUM\DEV_AABBCCDDEEFF\9&146CFE7E&0&BLUETOOTHDEVICE_AABBCCDDEEFF`,
			ContainerID:    "11111111-2222-3333-4444-555555555555",
			Name:           "Offline Earbuds",
			Connected:      false,
			ConnectedKnown: true,
		},
		{
			InstanceID:     `BTHENUM\{0000111E-0000-1000-8000-00805F9B34FB}_VID&00010000_PID&0000\9&146CFE7E&0&AABBCCDDEEFF_C00000000`,
			ContainerID:    "11111111-2222-3333-4444-555555555555",
			Name:           "Offline Earbuds Hands-Free AG",
			Battery:        45,
			HasBattery:     true,
			Connected:      false,
			ConnectedKnown: true,
		},
		{
			InstanceID:     `BTHLEDEVICE\{0000180F-0000-1000-8000-00805F9B34FB}_DEV_VID&02046D_PID&B369\8&1234`,
			ContainerID:    "99999999-aaaa-bbbb-cccc-dddddddddddd",
			Name:           "MX Keys",
			Battery:        90,
			HasBattery:     true,
			Connected:      true,
			ConnectedKnown: true,
		},
	}

	devs := dedupeAndSort(resolveNodes(nodes))
	if len(devs) != 2 {
		t.Fatalf("got %d devices (%+v), want 2 (connected headset + BLE keyboard, skipping disconnected cache)", len(devs), devs)
	}
	if devs[0].Name != "OPPO Enco Air2 Pro" || devs[0].Battery != 70 || devs[0].Kind != "headphones" {
		t.Errorf("headset = %+v, want OPPO Enco Air2 Pro 70%% headphones", devs[0])
	}
	if devs[1].Name != "MX Keys" || devs[1].Battery != 90 || devs[1].Kind != "" {
		t.Errorf("keyboard = %+v, want MX Keys 90%% generic", devs[1])
	}

	snap := snapshotFor(devs, time.Now())
	if len(snap.Peripherals) != 2 {
		t.Fatalf("peripherals = %+v, want 2", snap.Peripherals)
	}
	if snap.Peripherals[0].Kind != "headphones" || snap.Peripherals[0].Link != "蓝牙耳机" {
		t.Errorf("headset peripheral = %+v, want Kind=headphones Link=蓝牙耳机", snap.Peripherals[0])
	}
	if snap.Peripherals[1].Kind != "" || snap.Peripherals[1].Link != "蓝牙" {
		t.Errorf("keyboard peripheral = %+v, want Kind=\"\" Link=蓝牙", snap.Peripherals[1])
	}
}

func TestCleanDeviceNameChineseAndEnglishSuffixes(t *testing.T) {
	cases := map[string]string{
		"OPPO Enco Air2 Pro Hands-Free AG": "OPPO Enco Air2 Pro",
		"OPPO Enco Air2 Pro Avrcp 传输":      "OPPO Enco Air2 Pro",
		"Sony WH-1000XM5 立体声":              "Sony WH-1000XM5",
		"华为 FreeBuds Pro 免提 AG 音频":         "华为 FreeBuds Pro",
	}
	for raw, want := range cases {
		if got := cleanDeviceName(raw); got != want {
			t.Errorf("cleanDeviceName(%q) = %q, want %q", raw, got, want)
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
