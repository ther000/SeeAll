package mouse

import "testing"

func TestParseSteelSeriesBatteryAndChargingLinkText(t *testing.T) {
	// Wireless 78% with leading report ID 0x00.
	rep := []byte{0x00, 0x92, 78, 0x00}
	f, ok := parseSteelSeriesBattery(rep)
	if !ok || f.Battery != 78 || f.Charging || f.LinkText() != "无线" {
		t.Fatalf("wireless frame = %+v, ok=%v", f, ok)
	}

	// Charging bit (0x80) + 64% -> Charging=true, LinkText="充电中".
	repChg := []byte{0x92, 0x80 | 64}
	fChg, ok := parseSteelSeriesBattery(repChg)
	if !ok || fChg.Battery != 64 || !fChg.Charging || fChg.LinkText() != "充电中" {
		t.Fatalf("charging frame = %+v, ok=%v", fChg, ok)
	}

	// Reject invalid command byte or out-of-range percentage.
	if _, ok := parseSteelSeriesBattery([]byte{0x00, 0x91, 50}); ok {
		t.Errorf("accepted wrong command byte")
	}
	if _, ok := parseSteelSeriesBattery([]byte{0x92, 0x7F}); ok {
		t.Errorf("accepted out-of-range battery 127")
	}
}
