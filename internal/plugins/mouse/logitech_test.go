package mouse

import (
	"testing"

	"seeall/internal/hid"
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
