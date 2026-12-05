package system

import (
	"fmt"
	"math"
	"strings"
)

const nvidiaVendorID = 0x10DE

// isNVIDIAAdapter reports whether the selected DXGI adapter is an NVIDIA GPU.
// Checking VendorID first avoids misattributing discrete GPU telemetry to an
// integrated Intel/AMD adapter when the user selects the iGPU in settings.
func isNVIDIAAdapter(vendorID uint32, name string) bool {
	if vendorID == nvidiaVendorID {
		return true
	}
	if vendorID != 0 {
		return false
	}
	return strings.Contains(strings.ToLower(name), "nvidia")
}

// matchNVMLIndex picks the NVML device index corresponding to the selected DXGI
// adapter name. Exact/normalized name matches win; when there is only one NVML
// device and the selected adapter is NVIDIA, index 0 is used as a safe fallback.
func matchNVMLIndex(dxgiName string, nvmlNames []string) (int, bool) {
	if len(nvmlNames) == 0 {
		return -1, false
	}
	want := normalizeGPUModel(dxgiName)
	if want != "" {
		for i, n := range nvmlNames {
			if normalizeGPUModel(n) == want {
				return i, true
			}
		}
		for i, n := range nvmlNames {
			cand := normalizeGPUModel(n)
			if cand != "" && (strings.Contains(cand, want) || strings.Contains(want, cand)) {
				return i, true
			}
		}
	}
	if len(nvmlNames) == 1 {
		return 0, true
	}
	return -1, false
}

func normalizeGPUModel(s string) string {
	s = strings.ToLower(strings.TrimSpace(shortGPUName(s)))
	s = strings.TrimPrefix(s, "geforce ")
	return strings.Join(strings.Fields(s), " ")
}

// gpuPowerText formats GPU board power consumption ("18.4 W" or "142 W").
func gpuPowerText(watts float64) string {
	if watts < 0 || math.IsNaN(watts) {
		return ""
	}
	if watts >= 100 {
		return fmt.Sprintf("%.0f W", math.Round(watts))
	}
	if watts >= 10 {
		return fmt.Sprintf("%.1f W", watts)
	}
	return fmt.Sprintf("%.1f W", watts)
}
