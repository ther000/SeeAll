package mouse

import (
	"testing"

	"seeall/internal/hid"
)

func TestRazerBatteryProtocolCRCAndParsing(t *testing.T) {
	req := razerBatteryReq(0x1F, razerCmdBat)
	if len(req) != razerReportLen+1 || req[0] != 0x00 {
		t.Fatalf("razer req len=%d reportID=%02x", len(req), req[0])
	}
	if req[1+88] != razerCRC(req[1:]) {
		t.Fatalf("razer request CRC mismatch: got %02x, want %02x", req[89], razerCRC(req[1:]))
	}

	// Valid success reply (0x02): battery raw = 204 (~80%).
	resp := make([]byte, razerReportLen+1)
	resp[0] = 0x00
	p := resp[1:]
	p[0] = 0x02
	p[1] = 0x1F
	p[5] = 0x02
	p[6] = razerCmdClass
	p[7] = razerCmdBat
	p[9] = 204
	p[88] = razerCRC(p)

	raw, ok := parseRazerReply(resp, razerCmdBat)
	if !ok || razerRawToPercent(raw) != 80 {
		t.Fatalf("parseRazerReply = (%d -> %d%%, %v), want (204 -> 80%%, true)", raw, razerRawToPercent(raw), ok)
	}

	// Corrupted CRC must be rejected.
	resp[89] ^= 0xFF
	if _, ok := parseRazerReply(resp, razerCmdBat); ok {
		t.Error("corrupted Razer CRC should be rejected")
	}

	// Timeout status (0x04) must be rejected.
	p[0] = 0x04
	p[88] = razerCRC(p)
	if _, ok := parseRazerReply(resp, razerCmdBat); ok {
		t.Error("Razer timeout status should be rejected")
	}
}

func TestCompXBatteryProtocolAndSelection(t *testing.T) {
	req := compxBatteryReq()
	if len(req) != compxReportLen || req[0] != 0x08 || req[1] != 0x04 || req[16] != 0x49 {
		t.Fatalf("compxBatteryReq = % X", req)
	}

	// Build valid 17-byte response: 68% wireless, 3950 mV.
	rep := make([]byte, compxReportLen)
	rep[0] = 0x08
	rep[1] = 0x04
	rep[6] = 68
	rep[7] = 0x00 // wireless
	rep[8] = byte(3950 & 0xFF)
	rep[9] = byte(3950 >> 8)
	var sum byte
	for i := 0; i < 16; i++ {
		sum += rep[i]
	}
	rep[16] = compxCheckSum - sum

	f, ok := parseCompXBattery(rep)
	if !ok || f.Battery != 68 || f.Wired() {
		t.Fatalf("parseCompXBattery = (%+v, %v), want 68%% wireless", f, ok)
	}

	// Wired/charging flag (byte 7 == 1) + voltage fallback when byte 6 == 0.
	rep[6] = 0
	rep[7] = 1
	sum = 0
	for i := 0; i < 16; i++ {
		sum += rep[i]
	}
	rep[16] = compxCheckSum - sum
	f2, ok := parseCompXBattery(rep)
	if !ok || !f2.Wired() || f2.Battery < 60 || f2.Battery > 75 {
		t.Fatalf("voltage fallback CompX = (%+v, %v), want ~66%% wired", f2, ok)
	}

	// Bad checksum must be rejected.
	rep[16] ^= 0x01
	if _, ok := parseCompXBattery(rep); ok {
		t.Error("bad CompX checksum should be rejected")
	}

	// Deduplication keeps one Razer collection per device.
	selected := selectMouseCollections([]hid.Interface{
		{Path: "r1", VendorID: razerVendorID, ProductID: 0x00A5, FeatureReportByteLength: 91, Product: "Viper V2 Pro"},
		{Path: "r2", VendorID: razerVendorID, ProductID: 0x00A5, FeatureReportByteLength: 91, Product: "Viper V2 Pro"},
		{Path: "cx", VendorID: compxVendorID, ProductID: 0xF58E, UsagePage: 0xFF02, Usage: 0x0002, Product: "VXE R1 Pro"},
	})
	if len(selected) != 2 {
		t.Fatalf("selectMouseCollections got %d entries, want 2: %+v", len(selected), selected)
	}
}
