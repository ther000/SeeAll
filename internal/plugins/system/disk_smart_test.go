package system

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestParseNVMeHealthLog(t *testing.T) {
	// All-zero buffer must be rejected.
	var zero [512]byte
	if _, ok := parseNVMeHealthLog(zero[:]); ok {
		t.Fatal("all-zero NVMe health log should be rejected")
	}

	// Short buffer must be rejected.
	if _, ok := parseNVMeHealthLog(zero[:64]); ok {
		t.Fatal("short buffer should be rejected")
	}

	// Standard healthy NVMe log: 4% used -> 96% health, 30,000,000 data units written (~15.36 TB), 1240 hours.
	var buf [512]byte
	buf[0] = 0                                      // CriticalWarning
	binary.LittleEndian.PutUint16(buf[1:3], 318)    // 45°C in Kelvin
	buf[3] = 100                                    // AvailableSpare 100%
	buf[5] = 4                                      // PercentageUsed 4%
	binary.LittleEndian.PutUint64(buf[48:56], 30000000)
	binary.LittleEndian.PutUint64(buf[128:136], 1240)

	got, ok := parseNVMeHealthLog(buf[:])
	if !ok {
		t.Fatal("parseNVMeHealthLog returned ok=false for valid log")
	}
	if !got.HasHealth || got.HealthPct != 96 {
		t.Errorf("HealthPct = (%v, %d), want (true, 96)", got.HasHealth, got.HealthPct)
	}
	wantWritten := 30000000.0 * 512000.0
	if math.Abs(got.WrittenBytes-wantWritten) > 1 {
		t.Errorf("WrittenBytes = %v, want %v", got.WrittenBytes, wantWritten)
	}
	if got.PowerOnHours != 1240 {
		t.Errorf("PowerOnHours = %d, want 1240", got.PowerOnHours)
	}
	if got.CriticalWarning != 0 {
		t.Errorf("CriticalWarning = %d, want 0", got.CriticalWarning)
	}

	// Over-worn drive (PercentageUsed > 100) clamps to 0% and preserves CriticalWarning.
	buf[0] = 0x04
	buf[5] = 125
	worn, ok := parseNVMeHealthLog(buf[:])
	if !ok || worn.HealthPct != 0 || worn.CriticalWarning != 0x04 {
		t.Errorf("worn drive = (%+v, %v), want health=0 crit=0x04", worn, ok)
	}
}
