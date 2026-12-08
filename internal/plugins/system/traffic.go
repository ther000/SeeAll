package system

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"time"
)

const (
	trafficMaxStepSec = 15.0
	trafficFlushSpan  = 60 * time.Second
)

type trafficFile struct {
	Day string  `json:"day"`
	Rx  float64 `json:"rx"`
	Tx  float64 `json:"tx"`
}

// dailyTraffic accumulates today's downloaded/uploaded bytes from the system
// sampler's existing byte-rate readings, rolling over cleanly at local midnight
// and persisting lazily to traffic.json beside seeall.json.
type dailyTraffic struct {
	path       string
	day        string
	rx         float64
	tx         float64
	lastSample time.Time
	lastSaved  time.Time
	dirty      bool
	loaded     bool
}

func (t *dailyTraffic) init(dataDir string, now time.Time) {
	if t.loaded {
		return
	}
	t.loaded = true
	t.day = localDay(now)
	if dataDir != "" {
		t.path = filepath.Join(dataDir, "traffic.json")
		t.load(now)
	}
}

func (t *dailyTraffic) load(now time.Time) {
	if t.path == "" {
		return
	}
	data, err := os.ReadFile(t.path)
	if err != nil {
		return
	}
	var saved trafficFile
	if err := json.Unmarshal(data, &saved); err != nil {
		return
	}
	if saved.Day == localDay(now) {
		if saved.Rx >= 0 && !math.IsNaN(saved.Rx) && !math.IsInf(saved.Rx, 0) {
			t.rx = saved.Rx
		}
		if saved.Tx >= 0 && !math.IsNaN(saved.Tx) && !math.IsInf(saved.Tx, 0) {
			t.tx = saved.Tx
		}
	}
}

func (t *dailyTraffic) add(now time.Time, rxRate, txRate float64) (float64, float64) {
	day := localDay(now)
	if t.day == "" {
		t.day = day
	} else if day != t.day {
		t.day = day
		t.rx = 0
		t.tx = 0
		t.dirty = true
	}
	if !t.lastSample.IsZero() {
		dt := now.Sub(t.lastSample).Seconds()
		// Ignore cross-sleep or clock-jump gaps (>15s) so waking a laptop never
		// fabricates phantom gigabytes.
		if dt > 0 && dt <= trafficMaxStepSec {
			if rxRate > 0 && !math.IsNaN(rxRate) && !math.IsInf(rxRate, 0) {
				t.rx += rxRate * dt
				t.dirty = true
			}
			if txRate > 0 && !math.IsNaN(txRate) && !math.IsInf(txRate, 0) {
				t.tx += txRate * dt
				t.dirty = true
			}
		}
	}
	t.lastSample = now
	if t.dirty && (t.lastSaved.IsZero() || now.Sub(t.lastSaved) >= trafficFlushSpan) {
		t.save(now)
	}
	return t.rx, t.tx
}

// resetBaseline drops the last sample timestamp on sleep/wake resume so the
// next tick establishes a fresh interval without integrating sleep time.
func (t *dailyTraffic) resetBaseline() {
	t.lastSample = time.Time{}
}

// resetToday zeroes today's counters and persists immediately.
func (t *dailyTraffic) resetToday(now time.Time) {
	t.day = localDay(now)
	t.rx = 0
	t.tx = 0
	t.lastSample = now
	t.dirty = true
	t.save(now)
}

func (t *dailyTraffic) flush(now time.Time) {
	if t.dirty {
		t.save(now)
	}
}

func (t *dailyTraffic) save(now time.Time) {
	if t.path == "" {
		t.dirty = false
		t.lastSaved = now
		return
	}
	data, err := json.Marshal(trafficFile{
		Day: t.day,
		Rx:  math.Round(t.rx),
		Tx:  math.Round(t.tx),
	})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o755); err != nil {
		return
	}
	tmp := t.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if os.Rename(tmp, t.path) == nil {
		t.dirty = false
		t.lastSaved = now
	}
}

func localDay(t time.Time) string {
	return t.Local().Format("2006-01-02")
}
