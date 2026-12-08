package powerwatch

import (
	"testing"
	"time"
)

func TestResumeEventClassificationAndDebounce(t *testing.T) {
	if isResumeEvent(pbtAPMSuspend) {
		t.Error("PBT_APMSUSPEND must not be treated as resume")
	}
	if !isResumeEvent(pbtAPMResumeAuto) || !isResumeEvent(pbtAPMResumeSuspend) {
		t.Error("PBT_APMRESUMEAUTOMATIC and PBT_APMRESUMESUSPEND must be treated as resume")
	}

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	d := newResumeDebouncer(2 * time.Second)
	d.now = func() time.Time { return now }

	if !d.allow() {
		t.Fatal("first resume should be allowed")
	}
	now = now.Add(300 * time.Millisecond)
	if d.allow() {
		t.Fatal("duplicate resume within debounce window should be coalesced")
	}
	now = now.Add(2 * time.Second)
	if !d.allow() {
		t.Fatal("resume after debounce window should be allowed")
	}
}

func TestStartAndCloseLifecycle(t *testing.T) {
	w := Start(func() {})
	w.Close()
	w.Close() // idempotent
}
