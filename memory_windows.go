//go:build windows

package main

import "syscall"

var (
	memKernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess       = memKernel32.NewProc("GetCurrentProcess")
	procSetProcessWorkingSetSiz = memKernel32.NewProc("SetProcessWorkingSetSize")
)

// trimWorkingSet asks Windows to release unused physical pages from this
// process's working set once the panel has been hidden.
func trimWorkingSet() {
	h, _, _ := procGetCurrentProcess.Call()
	if h == 0 {
		return
	}
	const trim = ^uintptr(0) // (SIZE_T)-1 instructs Windows to trim unused pages
	procSetProcessWorkingSetSiz.Call(h, trim, trim)
}
