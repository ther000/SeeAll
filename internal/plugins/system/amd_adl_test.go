package system

import "testing"

func TestAMDAdapterDetectionAndMatching(t *testing.T) {
	if !isAMDAdapter(amdVendorID, "Some Card") {
		t.Error("vendor 0x1002 should be detected as AMD")
	}
	if isAMDAdapter(nvidiaVendorID, "AMD Radeon RX 7900") {
		t.Error("explicit NVIDIA vendor ID must not match AMD")
	}
	if !isAMDAdapter(0, "AMD Radeon RX 7800 XT") {
		t.Error("name fallback should detect AMD Radeon")
	}

	names := []string{"AMD Radeon(TM) Graphics", "AMD Radeon RX 7900 XTX"}
	if idx, ok := matchADLIndex("AMD Radeon RX 7900 XTX", names); !ok || idx != 1 {
		t.Fatalf("exact match = (%d, %v), want (1, true)", idx, ok)
	}
	if idx, ok := matchADLIndex("Radeon RX 7900", names); !ok || idx != 1 {
		t.Fatalf("substring match = (%d, %v), want (1, true)", idx, ok)
	}
	if idx, ok := matchADLIndex("Unknown AMD", []string{"AMD Radeon RX 6700 XT"}); !ok || idx != 0 {
		t.Fatalf("single-adapter fallback = (%d, %v), want (0, true)", idx, ok)
	}
	if _, ok := matchADLIndex("NVIDIA RTX 4090", names); ok {
		t.Error("unrelated card should not match among multiple AMD adapters")
	}
}
