package gamepad

import (
	"testing"
	"time"

	"seeall/internal/core"
)

func TestParseXInputBatteryLevels(t *testing.T) {
	if _, ok := parseXInputBattery("Xbox #1", 0x00, 0x00); ok {
		t.Fatalf("disconnected controller should return ok=false")
	}
	wired, ok := parseXInputBattery("Xbox #1", 0x01, 0x00)
	if !ok || !wired.Wired || wired.Battery != 100 || wired.Link != "有线" {
		t.Fatalf("wired = %+v, ok=%v", wired, ok)
	}
	low, ok := parseXInputBattery("Xbox #2", 0x02, 0x01)
	if !ok || low.Battery != 25 || low.Link != "无线" {
		t.Fatalf("low = %+v, ok=%v", low, ok)
	}
	empty, ok := parseXInputBattery("Xbox #3", 0x03, 0x00)
	if !ok || empty.Battery != 5 {
		t.Fatalf("empty = %+v, ok=%v", empty, ok)
	}
}

func TestParseSonyGamepadReports(t *testing.T) {
	// DualSense USB (report ID 0x01, byte 53: state=0x1 charging, level=6 -> 65%).
	dsUSB := make([]byte, 54)
	dsUSB[0] = 0x01
	dsUSB[53] = 0x16
	pct, chg, wired, ok := parseSonyGamepadReport(pidDualSense, dsUSB)
	if !ok || pct != 65 || !chg || !wired {
		t.Fatalf("DualSense USB = (%d, %v, %v, %v)", pct, chg, wired, ok)
	}

	// DualSense Bluetooth (report ID 0x31, byte 54: state=0x2 full).
	dsBT := make([]byte, 55)
	dsBT[0] = 0x31
	dsBT[54] = 0x28
	pct, chg, wired, ok = parseSonyGamepadReport(pidDualSense, dsBT)
	if !ok || pct != 100 || chg || wired {
		t.Fatalf("DualSense BT = (%d, %v, %v, %v)", pct, chg, wired, ok)
	}

	// DualShock 4 Bluetooth (report ID 0x11, byte 32: cable=0, level=3 -> 35%).
	ds4BT := make([]byte, 33)
	ds4BT[0] = 0x11
	ds4BT[32] = 0x03
	pct, chg, wired, ok = parseSonyGamepadReport(pidDS4V2, ds4BT)
	if !ok || pct != 35 || chg || wired {
		t.Fatalf("DS4 BT = (%d, %v, %v, %v)", pct, chg, wired, ok)
	}
}

func TestSnapshotLeadsWithLowestBattery(t *testing.T) {
	snap := snapshotFor([]controller{
		{Name: "DualSense", Battery: 85, Link: "无线"},
		{Name: "Xbox 手柄 #1", Battery: 12, Link: "无线"},
	}, time.Now())
	if snap.Status != core.StatusError {
		t.Fatalf("snap.Status = %v, want StatusError", snap.Status)
	}
	if snap.Readings[0].Value != 12 || snap.Readings[0].Severity != core.SeverityCritical {
		t.Fatalf("lead reading = %+v", snap.Readings[0])
	}
	if len(snap.Peripherals) != 2 || snap.Peripherals[0].Name != "Xbox 手柄 #1" {
		t.Fatalf("peripherals = %+v", snap.Peripherals)
	}
}
