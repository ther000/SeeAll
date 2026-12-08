package mouse

import (
	"testing"
	"time"

	"seeall/internal/hid"
	"seeall/internal/plugin"
)

func TestIsLogitechHIDPP(t *testing.T) {
	// Logitech Bolt/Lightspeed short & long collections.
	if !IsLogitechHIDPP(hid.Interface{VendorID: 0x046D, UsagePage: 0xFF00, Usage: 0x0001}) {
		t.Error("expected Logitech short HID++ collection to match")
	}
	if !IsLogitechHIDPP(hid.Interface{VendorID: 0x046D, UsagePage: 0xFF00, Usage: 0x0002}) {
		t.Error("expected Logitech long HID++ collection to match")
	}
	// Rapoo receiver must NOT match Logitech HID++ active prober.
	if IsLogitechHIDPP(hid.Interface{VendorID: 0x24AE, UsagePage: 0xFF00, Usage: 0x0002}) {
		t.Error("Rapoo receiver must not be treated as Logitech HID++")
	}
	// Standard Logitech HID mouse pointer collection (UsagePage 0x0001) must not match.
	if IsLogitechHIDPP(hid.Interface{VendorID: 0x046D, UsagePage: 0x0001, Usage: 0x0002}) {
		t.Error("generic desktop mouse usage page must not match HID++")
	}
}

func TestHIDPPFeatureAndBatteryParsing(t *testing.T) {
	req := hidppGetFeatureReq(1, hidppSWID, featUnifiedBattery, true)
	if len(req) != 20 || req[0] != 0x11 || req[1] != 1 || req[2] != 0x00 || req[3] != hidppSWID || req[4] != 0x10 || req[5] != 0x04 {
		t.Fatalf("unexpected GetFeature request: %x", req)
	}

	// Valid IRoot.GetFeature response: feature index = 0x08.
	reply := []byte{0x11, 0x01, 0x00, hidppSWID, 0x08, 0x00, 0x00}
	if idx, ok := parseHIDPPFeatureReply(reply, 1, hidppSWID); !ok || idx != 0x08 {
		t.Fatalf("parseHIDPPFeatureReply = (%#x, %v), want (0x08, true)", idx, ok)
	}
	// Unsupported feature returns feature index 0 -> false.
	if _, ok := parseHIDPPFeatureReply([]byte{0x11, 0x01, 0x00, hidppSWID, 0x00, 0x00, 0x00}, 1, hidppSWID); ok {
		t.Error("feature index 0 must not succeed")
	}

	// 1) Unified Battery (0x1004): 84% discharging.
	ub := []byte{0x11, 0x01, 0x08, 0x10 | hidppSWID, 84, 0x04, 0x00}
	f, ok := parseHIDPPBattery(ub, featUnifiedBattery, 1, 0x08)
	if !ok || f.Battery != 84 || f.Wired() {
		t.Fatalf("UnifiedBattery discharging = (%+v, %v), want 84%% wireless", f, ok)
	}
	// Unified Battery charging (status = 1).
	ubChg := []byte{0x11, 0x01, 0x08, 0x10 | hidppSWID, 62, 0x04, 0x01}
	f, ok = parseHIDPPBattery(ubChg, featUnifiedBattery, 1, 0x08)
	if !ok || f.Battery != 62 || !f.Wired() {
		t.Fatalf("UnifiedBattery charging = (%+v, %v), want 62%% wired/charging", f, ok)
	}

	// 2) Battery Status (0x1000): 45% discharging.
	bs := []byte{0x10, 0x02, 0x05, hidppSWID, 45, 30, 0x00}
	f, ok = parseHIDPPBattery(bs, featBatteryStatus, 2, 0x05)
	if !ok || f.Battery != 45 || f.Wired() {
		t.Fatalf("BatteryStatus = (%+v, %v), want 45%% wireless", f, ok)
	}

	// 3) Battery Voltage (0x1001): 4010 mV (0x0FAA) with charging bit set (0x80).
	bv := []byte{0x10, 0x01, 0x06, hidppSWID, 0x0F, 0xAA, 0x80}
	f, ok = parseHIDPPBattery(bv, featBatteryVoltage, 1, 0x06)
	if !ok || f.Battery < 70 || f.Battery > 80 || !f.Wired() {
		t.Fatalf("BatteryVoltage = (%+v, %v), want ~75%% wired/charging", f, ok)
	}

	// Error frame (0x8F) must be rejected.
	if _, ok := parseHIDPPBattery([]byte{0x10, 0x01, 0x8F, 0x08, 0x01, 0x02, 0x00}, featUnifiedBattery, 1, 0x08); ok {
		t.Error("HID++ error frame should be rejected")
	}
}

func TestSelectMouseCollectionsDeduplicatesLogitech(t *testing.T) {
	in := []hid.Interface{
		{Path: "rapoo1", VendorID: 0x24AE, ProductID: 0x185A, UsagePage: 0xFF00, Usage: 0x0002, Product: "Rapoo"},
		{Path: "logi-short", VendorID: 0x046D, ProductID: 0xC547, UsagePage: 0xFF00, Usage: 0x0001, Product: "PRO X"},
		{Path: "logi-long", VendorID: 0x046D, ProductID: 0xC547, UsagePage: 0xFF00, Usage: 0x0002, Product: "PRO X"},
	}
	got := selectMouseCollections(in)
	if len(got) != 2 {
		t.Fatalf("selectMouseCollections got %d entries (%+v), want 2", len(got), got)
	}
	if got[0].Path != "rapoo1" || got[1].Path != "logi-long" {
		t.Errorf("selectMouseCollections = [%s, %s], want [rapoo1, logi-long]", got[0].Path, got[1].Path)
	}
}

func TestParseHIDPPDPIAndZeroDPIOmitted(t *testing.T) {
	// Valid AdjustableDPI.getSensorDpi reply: sensor 0, current DPI = 1600 (0x0640).
	rep := []byte{0x11, 0x01, 0x09, 0x1A, 0x00, 0x06, 0x40, 0x03, 0x20}
	dpi, ok := parseHIDPPDPI(rep, 0x01, 0x09)
	if !ok || dpi != 1600 {
		t.Fatalf("parseHIDPPDPI = (%d, %v), want (1600, true)", dpi, ok)
	}
	// Out-of-range DPI or error frame must be rejected.
	if _, ok := parseHIDPPDPI([]byte{0x11, 0x01, 0x09, 0x1A, 0x00, 0x00, 0x00}, 0x01, 0x09); ok {
		t.Error("zero DPI frame should be rejected")
	}
	if _, ok := parseHIDPPDPI([]byte{0x11, 0x01, 0x8F, 0x09, 0x00, 0x06, 0x40}, 0x01, 0x09); ok {
		t.Error("error frame should be rejected")
	}

	// Publishing a frame with DPI == 0 (e.g. Logitech mouse without 0x2201)
	// must NOT emit a bogus "DPI 0" reading or fact.
	m := Manifest()
	env := plugin.NewEnv("mouse", m, plugin.NewSettings(m.Settings))
	in := &instance{
		env:        env,
		device:     "MX Master 3S",
		frame:      Frame{Battery: 82, DPI: 0, Link: 0x01},
		hasFrame:   true,
		lastAt:     time.Now(),
		staleAfter: time.Minute,
	}
	in.publish()
	snap := env.Snapshot()
	if _, hasDPI := snap.Reading("dpi"); hasDPI {
		t.Errorf("DPI == 0 should omit dpi reading, got %+v", snap.Readings)
	}
	for _, f := range snap.Facts {
		if f.Label == "DPI" {
			t.Errorf("DPI == 0 should omit DPI fact, got %+v", snap.Facts)
		}
	}
	if len(snap.Peripherals) == 0 || snap.Peripherals[0].Detail == "" {
		t.Fatalf("expected peripheral detail, got %+v", snap.Peripherals)
	}
	if snap.Peripherals[0].Detail == "DPI 0 · 刚刚" {
		t.Errorf("peripheral detail still shows DPI 0: %q", snap.Peripherals[0].Detail)
	}
}
