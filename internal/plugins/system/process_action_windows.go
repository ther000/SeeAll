//go:build windows

package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"seeall/internal/core"
)

var procTerminateProcess = kernel32.NewProc("TerminateProcess")

const processTerminate = 0x0001

// TerminatePIDs attempts to end every OS process in pids whose live image name
// still matches expectedName. Verifying the image name and skipping our own PID
// guards against Windows PID reuse and critical process protection bypasses.
func TerminatePIDs(expectedName string, pids []uint32) error {
	expected := programName(expectedName)
	if expected == "" || core.IsProtectedProcess(expected) {
		return errors.New("系统关键进程受保护，禁止结束")
	}
	if len(pids) == 0 {
		return errors.New("没有可结束的进程")
	}
	selfPID := uint32(os.Getpid())
	seen := make(map[uint32]bool, len(pids))
	var lastErr error
	killed := 0
	for _, pid := range pids {
		if pid == 0 || pid == selfPID || seen[pid] {
			continue
		}
		seen[pid] = true
		h, _, err := procOpenProcess.Call(processTerminate|processQueryLimitedInformation, 0, uintptr(pid))
		if h == 0 {
			lastErr = err
			continue
		}
		actualPath := processImagePath(h)
		if actualPath == "" {
			closeHandle(h)
			continue
		}
		actualName := programName(filepath.Base(actualPath))
		if actualName == "" || !strings.EqualFold(actualName, expected) || core.IsProtectedProcess(actualName) {
			closeHandle(h)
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
		return errors.New("进程已退出或不再匹配")
	}
	return nil
}
