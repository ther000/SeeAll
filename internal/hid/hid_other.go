//go:build !windows

package hid

import "time"

// HID device batteries are read on Windows only for now. On other systems
// the app still builds and the device plugins report that the platform has
// nothing to read.

// Enumerate lists HID collections; elsewhere it returns none.
func Enumerate(filter func(Interface) bool) ([]Interface, error) { return nil, nil }

// Reader listens to one collection; elsewhere there is none.
type Reader struct{}

// OpenReader fails on systems without HID support.
func OpenReader(intf Interface) (*Reader, error) { return &Reader{}, nil }

// Read never returns a report.
func (r *Reader) Read(timeout time.Duration) ([]byte, error) { return nil, nil }

// Cancel wakes any blocked Read call; no-op elsewhere.
func (r *Reader) Cancel() {}

// Close releases the reader.
func (r *Reader) Close() {}

// Path returns the collection the reader listens to.
func (r *Reader) Path() string { return "" }

// WriteConfig fails on systems without HID support.
func WriteConfig(intf Interface, payload []byte) error { return nil }

// SendOutputReport is a no-op on systems without HID support.
func SendOutputReport(intf Interface, report []byte) error { return nil }

// SendFeatureReport is a no-op on systems without HID support.
func SendFeatureReport(intf Interface, report []byte) error { return nil }

// GetFeatureReport returns nil on systems without HID support.
func GetFeatureReport(intf Interface, reportID byte, size int) ([]byte, error) { return nil, nil }

// RapooReportID returns 0: no Rapoo collections exist here.
func RapooReportID(outputReportByteLength int) byte { return 0 }
