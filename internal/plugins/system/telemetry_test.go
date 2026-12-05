package system

import (
	"encoding/binary"
	"strings"
	"testing"

	"seeall/internal/core"
)

func TestIsNVIDIAAdapterAndMatchNVML(t *testing.T) {
	if !isNVIDIAAdapter(0x10DE, "NVIDIA GeForce RTX 4060 Laptop GPU") {
		t.Error("expected NVIDIA vendor ID 0x10DE to match")
	}
	if isNVIDIAAdapter(0x8086, "Intel(R) Iris(R) Xe Graphics") {
		t.Error("integrated Intel GPU must never match NVML")
	}
	if isNVIDIAAdapter(0x1002, "AMD Radeon(TM) Graphics") {
		t.Error("AMD GPU must never match NVML")
	}

	idx, ok := matchNVMLIndex("NVIDIA GeForce RTX 4060 Laptop GPU", []string{
		"NVIDIA GeForce RTX 3080",
		"NVIDIA GeForce RTX 4060 Laptop GPU",
	})
	if !ok || idx != 1 {
		t.Fatalf("matchNVMLIndex exact = (%d, %v), want (1, true)", idx, ok)
	}

	// Single NVIDIA card fallback when DXGI string differs slightly.
	idx, ok = matchNVMLIndex("NVIDIA GeForce RTX 4060", []string{"RTX 4060 Laptop GPU"})
	if !ok || idx != 0 {
		t.Fatalf("matchNVMLIndex single fallback = (%d, %v), want (0, true)", idx, ok)
	}

	// Ambiguous multi-GPU mismatch must not silently pick index 0.
	if _, ok := matchNVMLIndex("NVIDIA GeForce GTX 1060", []string{"NVIDIA GeForce RTX 3080", "NVIDIA GeForce RTX 4090"}); ok {
		t.Error("ambiguous multi-GPU mismatch should return false")
	}
}

func TestParseStorageTemperature(t *testing.T) {
	// Truncated buffer returns false.
	if _, ok := parseStorageTemperature(make([]byte, 20)); ok {
		t.Error("truncated descriptor should fail")
	}

	// Composite sensor (index 0) at 51°C must win over a hotter secondary
	// controller sensor (index 2) at 80°C.
	buf := make([]byte, 24+3*16)
	binary.LittleEndian.PutUint32(buf[0:4], 1)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(buf)))
	binary.LittleEndian.PutUint16(buf[12:14], 3)
	// Sensor 0 (composite): 51°C
	binary.LittleEndian.PutUint16(buf[24:26], 0)
	binary.LittleEndian.PutUint16(buf[24+2:24+4], 51)
	// Sensor 1: 51°C
	binary.LittleEndian.PutUint16(buf[24+16:24+18], 1)
	binary.LittleEndian.PutUint16(buf[24+16+2:24+16+4], 51)
	// Sensor 2 (controller hotspot): 80°C
	binary.LittleEndian.PutUint16(buf[24+32:24+34], 2)
	binary.LittleEndian.PutUint16(buf[24+32+2:24+32+4], 80)

	temp, ok := parseStorageTemperature(buf)
	if !ok || temp != 51 {
		t.Fatalf("parseStorageTemperature composite = (%v, %v), want (51, true)", temp, ok)
	}

	// When index 0 is unreported (0°C), fall back to the first valid sensor.
	binary.LittleEndian.PutUint16(buf[24+2:24+4], 0)
	binary.LittleEndian.PutUint16(buf[24+16+2:24+16+4], 44)
	temp, ok = parseStorageTemperature(buf)
	if !ok || temp != 44 {
		t.Fatalf("parseStorageTemperature fallback = (%v, %v), want (44, true)", temp, ok)
	}

	// Negative / out-of-range temperature must be rejected.
	bad := make([]byte, 24+16)
	binary.LittleEndian.PutUint16(bad[12:14], 1)
	neg := int16(-10)
	binary.LittleEndian.PutUint16(bad[24+2:24+4], uint16(neg))
	if _, ok := parseStorageTemperature(bad); ok {
		t.Error("negative sensor temperature should be rejected")
	}
}

func TestGPUAndTempFallbackReadings(t *testing.T) {
	m := metrics{
		HasGPU:      true,
		GPUName:     "RTX 4060 Laptop",
		GPUPercent:  62,
		VRAMUsed:    3 << 30,
		VRAMTotal:   8 << 30,
		HasGPUTemp:  true,
		GPUTempC:    71,
		HasGPUPower: true,
		GPUPowerW:   94.3,
		HasGPUFan:   true,
		GPUFanPct:   58,
		HasDisk:     true,
		DiskDrive:   "C:",
		DiskTotal:   500 << 30,
		DiskFree:    180 << 30,
		HasDiskTemp: true,
		DiskTempC:   43,
	}

	gpu, ok := gpuReading(m)
	if !ok {
		t.Fatal("gpuReading missing")
	}
	if !strings.Contains(gpu.Tooltip, "71°C") || !strings.Contains(gpu.Tooltip, "94.3 W") || !strings.Contains(gpu.Tooltip, "58%") {
		t.Errorf("gpu tooltip = %q, want temp, wattage and fan speed", gpu.Tooltip)
	}
	hasFact := func(list []core.Fact, label, sub string) bool {
		for _, f := range list {
			if f.Label == label && strings.Contains(f.Value, sub) {
				return true
			}
		}
		return false
	}
	if !hasFact(gpu.Details, "实时功耗", "94.3 W") || !hasFact(gpu.Details, "风扇转速", "58%") {
		t.Errorf("gpu details missing power/fan: %+v", gpu.Details)
	}

	// When ACPI thermal zone is absent, tempReading must fall back to GPU temp
	// and list disk temp in details.
	temp, ok := tempReading(m)
	if !ok {
		t.Fatal("tempReading should fall back to GPU temperature when ACPI is absent")
	}
	if temp.Value != 71 || !strings.Contains(temp.Detail, "GPU 71°") {
		t.Errorf("temp fallback = value %v detail %q", temp.Value, temp.Detail)
	}
	if !hasFact(temp.Details, "硬盘温度", "43°C") {
		t.Errorf("temp details missing disk temp: %+v", temp.Details)
	}

	disk, ok := diskReading(m)
	if !ok || !hasFact(disk.Details, "硬盘温度", "43°C") {
		t.Errorf("disk reading missing disk temp: %+v", disk.Details)
	}
}
