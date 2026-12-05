//go:build windows

package system

import (
	"syscall"
	"unsafe"
)

var (
	shell32                        = syscall.NewLazyDLL("shell32.dll")
	user32FS                       = syscall.NewLazyDLL("user32.dll")
	procSHQueryUserNotificationSts = shell32.NewProc("SHQueryUserNotificationState")
	procGetForegroundWindow        = user32FS.NewProc("GetForegroundWindow")
	procGetWindowRect              = user32FS.NewProc("GetWindowRect")
	procGetClassNameW              = user32FS.NewProc("GetClassNameW")
	procMonitorFromWindow          = user32FS.NewProc("MonitorFromWindow")
	procGetMonitorInfoW            = user32FS.NewProc("GetMonitorInfoW")
)

const (
	qunsBusy                 = 2 // full-screen app / video / Focus Assist
	qunsRunningD3DFullScreen = 3 // Direct3D full-screen game
	qunsPresentationMode     = 4 // presentation / projection mode
	monitorDefaultToNearest  = 2
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

// IsFullscreenActive reports whether a full-screen game, video, or presentation
// currently covers the user's display, so the floating mini HUD can step aside.
//
// QUNS_BUSY alone is not enough on Windows 11 because Focus Assist and certain
// borderless/maximized apps report QUNS_BUSY on a normal desktop; we therefore
// confirm that the foreground window actually covers its full monitor rect
// (including the taskbar area) and is not the desktop shell itself.
func IsFullscreenActive() bool {
	if procSHQueryUserNotificationSts.Find() != nil {
		return false
	}
	var st uint32
	hr, _, _ := procSHQueryUserNotificationSts.Call(uintptr(unsafe.Pointer(&st)))
	if int32(hr) < 0 {
		return false
	}
	if st == qunsRunningD3DFullScreen || st == qunsPresentationMode {
		return true
	}
	if st == qunsBusy {
		return foregroundCoversMonitor()
	}
	return false
}

func foregroundCoversMonitor() bool {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return false
	}
	// Never treat the Windows desktop shell or taskbar as a full-screen app.
	var clsBuf [64]uint16
	if n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf))); n > 0 {
		cls := syscall.UTF16ToString(clsBuf[:n])
		if cls == "Progman" || cls == "WorkerW" || cls == "Shell_TrayWnd" || cls == "Shell_SecondaryTrayWnd" {
			return false
		}
	}
	var wr winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); ok == 0 {
		return false
	}
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if mon == 0 {
		return false
	}
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return false
	}
	// Foreground window covers the entire monitor (beyond the taskbar work area).
	return wr.Left <= mi.Monitor.Left &&
		wr.Top <= mi.Monitor.Top &&
		wr.Right >= mi.Monitor.Right &&
		wr.Bottom >= mi.Monitor.Bottom
}
