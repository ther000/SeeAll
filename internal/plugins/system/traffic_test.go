package system

import (
	"math"
	"testing"
	"time"
)

func TestDailyTrafficAccumulationSleepGuardMidnightAndPersistence(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 8, 23, 59, 50, 0, time.Local)

	var tr dailyTraffic
	tr.init(dir, base)
	// First sample only establishes timestamp baseline.
	rx, tx := tr.add(base, 1000, 500)
	if rx != 0 || tx != 0 {
		t.Fatalf("first tick integrated (%v, %v), want (0, 0)", rx, tx)
	}

	// 2s later: integrates 2 * rate.
	t1 := base.Add(2 * time.Second)
	rx, tx = tr.add(t1, 1000, 500)
	if math.Abs(rx-2000) > 1 || math.Abs(tx-1000) > 1 {
		t.Fatalf("2s tick = (%v, %v), want (2000, 1000)", rx, tx)
	}

	// Cross-sleep gap (10 minutes) must be ignored to avoid phantom spikes.
	tSleep := t1.Add(30 * time.Minute)
	dir2 := t.TempDir()
	dayBase := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	var tr2 dailyTraffic
	tr2.init(dir2, dayBase)
	tr2.add(dayBase, 1000, 500)
	tr2.add(dayBase.Add(2*time.Second), 1000, 500)
	rx2, tx2 := tr2.add(dayBase.Add(10*time.Minute), 1_000_000, 1_000_000)
	if math.Abs(rx2-2000) > 1 || math.Abs(tx2-1000) > 1 {
		t.Fatalf("sleep gap inflated traffic to (%v, %v), want (2000, 1000)", rx2, tx2)
	}
	tr2.flush(dayBase.Add(10 * time.Minute))

	// Reload on same day restores persisted totals.
	var reloaded dailyTraffic
	reloaded.init(dir2, dayBase.Add(12*time.Minute))
	if math.Abs(reloaded.rx-2000) > 1 || math.Abs(reloaded.tx-1000) > 1 {
		t.Fatalf("reloaded totals = (%v, %v), want (2000, 1000)", reloaded.rx, reloaded.tx)
	}

	// Midnight rollover resets totals cleanly.
	rxNext, txNext := tr.add(tSleep, 500, 200)
	if rxNext != 0 || txNext != 0 {
		t.Fatalf("midnight rollover did not reset: (%v, %v)", rxNext, txNext)
	}

	// Manual reset zeroes and persists immediately.
	reloaded.resetToday(dayBase.Add(15 * time.Minute))
	var afterReset dailyTraffic
	afterReset.init(dir2, dayBase.Add(16*time.Minute))
	if afterReset.rx != 0 || afterReset.tx != 0 {
		t.Fatalf("afterReset = (%v, %v), want (0, 0)", afterReset.rx, afterReset.tx)
	}
}
