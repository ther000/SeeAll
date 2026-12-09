//go:build windows

package main

import "golang.org/x/sys/windows"

// supportsPerPixelAlpha reports whether MyGo creates the panel window without
// a GDI redirection bitmap (DirectComposition + premultiplied alpha), matching
// MyGo's Windows 11 22H2+ (build 22621) threshold. When true, the panel keeps
// window-level opacity at 1.0 and fades only painted background surfaces so
// text, icons, and waveforms remain 100% sharp.
func supportsPerPixelAlpha() bool {
	v := windows.RtlGetVersion()
	if v == nil {
		return false
	}
	if v.MajorVersion > 10 {
		return true
	}
	return v.MajorVersion == 10 && v.BuildNumber >= 22621
}
