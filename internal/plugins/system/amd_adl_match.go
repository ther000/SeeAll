package system

import "strings"

const amdVendorID = 0x1002

// isAMDAdapter reports whether the selected DXGI adapter is an AMD Radeon GPU.
func isAMDAdapter(vendorID uint32, name string) bool {
	if vendorID == amdVendorID {
		return true
	}
	if vendorID != 0 {
		return false
	}
	low := strings.ToLower(name)
	return strings.Contains(low, "amd") || strings.Contains(low, "radeon")
}

// matchADLIndex picks the ADL adapter slice index corresponding to the selected
// DXGI adapter name, mirroring matchNVMLIndex.
func matchADLIndex(dxgiName string, adlNames []string) (int, bool) {
	if len(adlNames) == 0 {
		return -1, false
	}
	want := normalizeAMDModel(dxgiName)
	if want != "" {
		for i, n := range adlNames {
			if normalizeAMDModel(n) == want {
				return i, true
			}
		}
		for i, n := range adlNames {
			cand := normalizeAMDModel(n)
			if cand != "" && (strings.Contains(cand, want) || strings.Contains(want, cand)) {
				return i, true
			}
		}
	}
	if len(adlNames) == 1 {
		return 0, true
	}
	return -1, false
}

func normalizeAMDModel(s string) string {
	s = strings.ToLower(strings.TrimSpace(shortGPUName(s)))
	s = strings.TrimPrefix(s, "amd ")
	s = strings.TrimPrefix(s, "radeon ")
	return strings.Join(strings.Fields(s), " ")
}
