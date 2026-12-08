// Package powerwatch listens for OS sleep/resume transitions (both classic S3
// suspend and Windows Modern Standby S0ix) so SeeAll can reset stale deltas,
// rebuild dead SSH connections, and refresh weather/network immediately on wake.
package powerwatch

import (
	"sync"
	"time"
)

const (
	pbtAPMSuspend        uint32 = 0x0004
	pbtAPMResumeSuspend  uint32 = 0x0007
	pbtAPMResumeAuto     uint32 = 0x0012
	defaultDebounceSpan         = 2 * time.Second
)

// isResumeEvent reports whether a Windows PBT_* power broadcast code indicates
// the machine just resumed from sleep or Modern Standby.
func isResumeEvent(eventType uint32) bool {
	return eventType == pbtAPMResumeAuto || eventType == pbtAPMResumeSuspend
}

// resumeDebouncer coalesces duplicate resume notifications (e.g. Windows
// firing PBT_APMRESUMEAUTOMATIC followed milliseconds later by
// PBT_APMRESUMESUSPEND) into a single callback.
type resumeDebouncer struct {
	mu       sync.Mutex
	minGap   time.Duration
	lastFire time.Time
	now      func() time.Time
}

func newResumeDebouncer(minGap time.Duration) *resumeDebouncer {
	if minGap <= 0 {
		minGap = defaultDebounceSpan
	}
	return &resumeDebouncer{minGap: minGap, now: time.Now}
}

func (d *resumeDebouncer) allow() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	if !d.lastFire.IsZero() && now.Sub(d.lastFire) < d.minGap {
		return false
	}
	d.lastFire = now
	return true
}
