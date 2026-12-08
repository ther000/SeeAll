//go:build windows

package gamepad

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	xinputBatteryDevTypeGamepad = 0x00

	xinputBatteryTypeDisconnected = 0x00
	xinputBatteryTypeWired        = 0x01
	xinputBatteryTypeAlkaline     = 0x02
	xinputBatteryTypeNiMH         = 0x03

	xinputBatteryLevelEmpty  = 0x00
	xinputBatteryLevelLow    = 0x01
	xinputBatteryLevelMedium = 0x02
	xinputBatteryLevelFull   = 0x03
)

type xinputBatteryInfo struct {
	BatteryType  byte
	BatteryLevel byte
}

var (
	xinput14 = syscall.NewLazyDLL("xinput1_4.dll")
	xinput13 = syscall.NewLazyDLL("xinput1_3.dll")
)

func xinputProcs() (getState, getBattery *syscall.LazyProc, ok bool) {
	if err := xinput14.Load(); err == nil {
		return xinput14.NewProc("XInputGetState"), xinput14.NewProc("XInputGetBatteryInformation"), true
	}
	if err := xinput13.Load(); err == nil {
		return xinput13.NewProc("XInputGetState"), xinput13.NewProc("XInputGetBatteryInformation"), true
	}
	return nil, nil, false
}

func scanXInput() []controller {
	procState, procBat, ok := xinputProcs()
	if !ok {
		return nil
	}
	var out []controller
	var stateBuf [16]byte
	for idx := uintptr(0); idx < 4; idx++ {
		r, _, _ := procState.Call(idx, uintptr(unsafe.Pointer(&stateBuf[0])))
		if r != 0 {
			continue
		}
		var info xinputBatteryInfo
		rBat, _, _ := procBat.Call(idx, xinputBatteryDevTypeGamepad, uintptr(unsafe.Pointer(&info)))
		name := fmt.Sprintf("Xbox 手柄 #%d", idx+1)
		if rBat != 0 {
			out = append(out, controller{
				Name:    name,
				Battery: 100,
				Link:    "有线",
				Wired:   true,
			})
			continue
		}
		if c, valid := parseXInputBattery(name, info.BatteryType, info.BatteryLevel); valid {
			out = append(out, c)
		}
	}
	return out
}
