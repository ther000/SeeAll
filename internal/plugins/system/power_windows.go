//go:build windows

package system

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// Windows power mode switching through powrprof.dll (user-mode, no
// administrator elevation required). Supports both classic S3 power schemes
// (PowerGetActiveScheme / PowerSetActiveScheme) and Windows 10/11 Modern
// Standby (S0ix) power mode overlay sliders (PowerGetEffectiveOverlayScheme /
// PowerSetActiveOverlayScheme).

var (
	powrprof                       = syscall.NewLazyDLL("powrprof.dll")
	procPowerGetActiveScheme       = powrprof.NewProc("PowerGetActiveScheme")
	procPowerSetActiveScheme       = powrprof.NewProc("PowerSetActiveScheme")
	procPowerGetEffectiveOverlay   = powrprof.NewProc("PowerGetEffectiveOverlayScheme")
	procPowerSetActiveOverlay      = powrprof.NewProc("PowerSetActiveOverlayScheme")
	procLocalFree                  = kernel32.NewProc("LocalFree")
)

const (
	PowerPlanSaver    = "saver"
	PowerPlanBalanced = "balanced"
	PowerPlanHigh     = "high"
)

var (
	guidPowerSaver = guid{0xa1841308, 0x3541, 0x4fab,
		[8]byte{0xbc, 0x81, 0xf7, 0x15, 0x56, 0xf2, 0x0b, 0x4a}}
	guidBalanced = guid{0x381b4222, 0xf694, 0x41f0,
		[8]byte{0x96, 0x85, 0xff, 0x5b, 0xb2, 0x60, 0xdf, 0x2e}}
	guidHighPerf = guid{0x8c5e7fda, 0xe8bf, 0x4a96,
		[8]byte{0x9a, 0x85, 0xa6, 0xe2, 0x3a, 0x8c, 0x63, 0x5c}}

	// Windows 10/11 Modern Standby (S0ix) Power Mode overlay GUIDs.
	guidOverlayBetterBattery = guid{0x961cc777, 0x2547, 0x4f9d,
		[8]byte{0x81, 0x74, 0x7d, 0x86, 0x18, 0x1b, 0x8a, 0x7a}}
	guidOverlayBalanced = guid{} // all zeros = default Balanced overlay
	guidOverlayBestPerf = guid{0xded574b5, 0x45a0, 0x4f42,
		[8]byte{0x87, 0x37, 0x46, 0x34, 0x5c, 0x09, 0xc2, 0x38}}
)

// ActivePowerPlan returns the active Windows power mode ("saver", "balanced",
// "high"), combining classic S3 schemes with Modern Standby overlay modes.
func ActivePowerPlan() string {
	var scheme guid
	hasScheme := false
	if procPowerGetActiveScheme.Find() == nil {
		var ptr *guid
		r, _, _ := procPowerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&ptr)))
		if r == 0 && ptr != nil {
			scheme = *ptr
			hasScheme = true
			procLocalFree.Call(uintptr(unsafe.Pointer(ptr)))
		}
	}
	var overlay guid
	hasOverlay := false
	if procPowerGetEffectiveOverlay.Find() == nil {
		r, _, _ := procPowerGetEffectiveOverlay.Call(uintptr(unsafe.Pointer(&overlay)))
		if r == 0 {
			hasOverlay = true
		}
	}
	return resolvePowerPlan(scheme, hasScheme, overlay, hasOverlay)
}

// SetPowerPlan activates the requested Windows power mode. On Modern Standby
// (S0ix) laptops where only the Balanced classic scheme exists, it seamlessly
// switches the Windows Power Mode overlay slider instead of failing.
func SetPowerPlan(plan string) error {
	target, overlay, ok := planGUIDs(plan)
	if !ok {
		return fmt.Errorf("未知电源模式：%s", plan)
	}
	if procPowerSetActiveScheme.Find() != nil && procPowerSetActiveOverlay.Find() != nil {
		return errors.New("当前系统不支持切换电源模式")
	}

	// On Balanced, try setting both classic Balanced and clearing any overlay
	// so Modern Standby laptops genuinely return from Saver/Best Performance.
	if plan == PowerPlanBalanced {
		var schemeErr, overlayErr error
		if procPowerSetActiveScheme.Find() == nil {
			if r, _, _ := procPowerSetActiveScheme.Call(0, uintptr(unsafe.Pointer(&target))); r != 0 {
				schemeErr = fmt.Errorf("切换电源模式失败（错误 %d）", r)
			}
		}
		if procPowerSetActiveOverlay.Find() == nil {
			if r, _, _ := procPowerSetActiveOverlay.Call(uintptr(unsafe.Pointer(&overlay))); r != 0 {
				overlayErr = fmt.Errorf("切换电源模式失败（错误 %d）", r)
			}
		}
		if schemeErr == nil || overlayErr == nil {
			return nil
		}
		return schemeErr
	}

	// Prefer classic scheme first when installed (desktops & S3 laptops),
	// clearing any conflicting overlay on success.
	var lastErr error
	if procPowerSetActiveScheme.Find() == nil {
		r, _, _ := procPowerSetActiveScheme.Call(0, uintptr(unsafe.Pointer(&target)))
		if r == 0 {
			if procPowerSetActiveOverlay.Find() == nil {
				clearOverlay := guidOverlayBalanced
				procPowerSetActiveOverlay.Call(uintptr(unsafe.Pointer(&clearOverlay)))
			}
			return nil
		}
		lastErr = fmt.Errorf("切换电源模式失败（错误 %d，可能未启用该电源计划）", r)
	}

	// Fallback for Modern Standby (S0ix): ensure Balanced base scheme when
	// possible and apply the Windows Power Mode overlay slider.
	if procPowerSetActiveOverlay.Find() == nil {
		if procPowerSetActiveScheme.Find() == nil {
			bal := guidBalanced
			procPowerSetActiveScheme.Call(0, uintptr(unsafe.Pointer(&bal)))
		}
		r, _, _ := procPowerSetActiveOverlay.Call(uintptr(unsafe.Pointer(&overlay)))
		if r == 0 {
			return nil
		}
		lastErr = fmt.Errorf("切换电源模式失败（错误 %d）", r)
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("当前系统不支持切换电源模式")
}

func planGUIDs(plan string) (scheme, overlay guid, ok bool) {
	switch plan {
	case PowerPlanSaver:
		return guidPowerSaver, guidOverlayBetterBattery, true
	case PowerPlanBalanced:
		return guidBalanced, guidOverlayBalanced, true
	case PowerPlanHigh:
		return guidHighPerf, guidOverlayBestPerf, true
	default:
		return guid{}, guid{}, false
	}
}

func resolvePowerPlan(scheme guid, hasScheme bool, overlay guid, hasOverlay bool) string {
	if hasScheme {
		switch scheme {
		case guidPowerSaver:
			return PowerPlanSaver
		case guidHighPerf:
			return PowerPlanHigh
		case guidBalanced:
			if hasOverlay {
				if p := overlayNameFromGUID(overlay); p != "" {
					return p
				}
			}
			return PowerPlanBalanced
		}
	}
	if hasOverlay {
		if p := overlayNameFromGUID(overlay); p != "" {
			return p
		}
	}
	return ""
}

func overlayNameFromGUID(g guid) string {
	switch g {
	case guidOverlayBetterBattery:
		return PowerPlanSaver
	case guidOverlayBestPerf:
		return PowerPlanHigh
	case guidOverlayBalanced, guidBalanced:
		return PowerPlanBalanced
	default:
		return ""
	}
}

func planNameFromGUID(g guid) string {
	switch g {
	case guidPowerSaver:
		return PowerPlanSaver
	case guidBalanced:
		return PowerPlanBalanced
	case guidHighPerf:
		return PowerPlanHigh
	default:
		return ""
	}
}
