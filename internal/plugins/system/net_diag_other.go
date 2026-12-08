//go:build !windows

package system

import (
	"errors"
	"time"

	"seeall/internal/core"
)

// CollectNetDiag returns an empty diagnostic snapshot on non-Windows platforms.
func CollectNetDiag() core.NetDiag {
	return core.NetDiag{At: time.Now()}
}

// SetSystemProxy is only supported on Windows.
func SetSystemProxy(bool) error {
	return errors.New("当前系统不支持切换系统代理")
}

// FlushDNS is only supported on Windows.
func FlushDNS() error {
	return errors.New("当前系统不支持刷新 DNS 缓存")
}
