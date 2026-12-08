package main

import "os"

const maxLogBytes = 2 << 20 // 2 MiB

// rotateLogIfNeeded moves an oversized log file to "<path>.old" on startup so
// long-lived installs never grow logs/seeall.log without bound.
func rotateLogIfNeeded(path string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() < maxBytes {
		return
	}
	oldPath := path + ".old"
	_ = os.Remove(oldPath)
	_ = os.Rename(path, oldPath)
}
