//go:build !windows

package system

// IsFullscreenActive returns false on non-Windows platforms.
func IsFullscreenActive() bool { return false }
