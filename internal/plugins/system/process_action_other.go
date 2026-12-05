//go:build !windows

package system

import "errors"

// TerminatePIDs is only implemented on Windows.
func TerminatePIDs(expectedName string, pids []uint32) error {
	return errors.New("当前平台不支持结束进程")
}
