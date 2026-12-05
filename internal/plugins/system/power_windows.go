//go:build windows

package system

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// Windows standard power scheme switching through powrprof.dll (user-mode,
// no administrator elevation required).

var (
	powrprof                 = syscall.NewLazyDLL("powrprof.dll")
	procPowerGetActiveScheme = powrprof.NewProc("PowerGetActiveScheme")
	procPowerSetActiveScheme = powrprof.NewProc("PowerSetActiveScheme")
	procLocalFree            = kernel32.NewProc("LocalFree")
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
)

// ActivePowerPlan returns the active Windows power plan ("saver", "balanced",
// "high"), or "" if a custom/OEM scheme is active or querying fails.
func ActivePowerPlan() string {
	if procPowerGetActiveScheme.Find() != nil {
		return ""
	}
	var ptr *guid
	r, _, _ := procPowerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&ptr)))
	if r != 0 || ptr == nil {
		return ""
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(ptr)))
	return planNameFromGUID(*ptr)
}

// SetPowerPlan activates one of the three standard Windows power schemes.
func SetPowerPlan(plan string) error {
	if procPowerSetActiveScheme.Find() != nil {
		return errors.New("当前系统不支持切换电源模式")
	}
	var target guid
	switch plan {
	case PowerPlanSaver:
		target = guidPowerSaver
	case PowerPlanBalanced:
		target = guidBalanced
	case PowerPlanHigh:
		target = guidHighPerf
	default:
		return fmt.Errorf("未知电源模式：%s", plan)
	}
	r, _, _ := procPowerSetActiveScheme.Call(0, uintptr(unsafe.Pointer(&target)))
	if r != 0 {
		return fmt.Errorf("切换电源模式失败（错误 %d，可能未启用该电源计划）", r)
	}
	return nil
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
