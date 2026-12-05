//go:build windows

package system

import (
	"errors"
	"fmt"
)

var procTerminateProcess = kernel32.NewProc("TerminateProcess")

const processTerminate = 0x0001

// TerminatePIDs attempts to end every OS process in pids. It returns an error
// only when no process could be terminated (for example, elevated targets).
func TerminatePIDs(pids []uint32) error {
	if len(pids) == 0 {
		return errors.New("没有可结束的进程")
	}
	seen := make(map[uint32]bool, len(pids))
	var lastErr error
	killed := 0
	for _, pid := range pids {
		if pid == 0 || seen[pid] {
			continue
		}
		seen[pid] = true
		h, _, err := procOpenProcess.Call(processTerminate, 0, uintptr(pid))
		if h == 0 {
			lastErr = err
			continue
		}
		ok, _, termErr := procTerminateProcess.Call(h, 1)
		closeHandle(h)
		if ok == 0 {
			lastErr = termErr
			continue
		}
		killed++
	}
	if killed == 0 {
		if lastErr != nil {
			return fmt.Errorf("权限不足或进程已退出：%v", lastErr)
		}
		return errors.New("无法结束该进程")
	}
	return nil
}
