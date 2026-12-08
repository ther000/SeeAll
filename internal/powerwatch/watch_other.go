//go:build !windows

package powerwatch

// Watcher is a no-op stub on non-Windows platforms.
type Watcher struct{}

// Start returns an inert Watcher on non-Windows platforms.
func Start(func()) *Watcher { return &Watcher{} }

// Close is a no-op.
func (*Watcher) Close() {}
