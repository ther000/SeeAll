package main

import (
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"seeall/internal/app"
	"seeall/internal/core"
	"seeall/internal/panel"
	"seeall/internal/tray"
)

func TestTrayMetricModes(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	h.Inject("mouse", core.Snapshot{
		Status: core.StatusOffline,
		Readings: []core.Reading{
			{ID: "battery", Value: 0, Unit: core.UnitPercent, Severity: core.SeverityOffline},
		},
	})
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 88,
		Readings: []core.Reading{
			{ID: "cpu", Value: 23, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "mem", Value: 64, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "temp", Value: 58, Text: "58°C", Severity: core.SeverityOK},
		},
	})

	// Auto falls back to system health when the mouse is offline.
	st, ok := trayMetric(h.Instances(), app.TrayAuto, true, true)
	if !ok || st.Level != 88 || st.Offline {
		t.Fatalf("auto with offline mouse = (%+v, %v), want health 88", st, ok)
	}

	// Explicit mouse mode still shows the offline mouse ring.
	st, ok = trayMetric(h.Instances(), app.TrayMouse, true, true)
	if !ok || !st.Offline {
		t.Fatalf("mouse mode with offline mouse = (%+v, %v), want offline", st, ok)
	}

	// Once the mouse comes online, auto prefers the device battery.
	h.Inject("mouse", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "battery", Value: 72, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})
	st, ok = trayMetric(h.Instances(), app.TrayAuto, true, true)
	if !ok || st.Level != 72 {
		t.Fatalf("auto with online mouse = (%+v, %v), want battery 72", st, ok)
	}

	for mode, want := range map[string]float64{
		app.TrayHealth: 88,
		app.TrayCPU:    23,
		app.TrayMem:    64,
		app.TrayTemp:   58,
	} {
		st, ok = trayMetric(h.Instances(), mode, true, true)
		if !ok || st.Level != want {
			t.Errorf("mode %q = (%+v, %v), want level %v", mode, st, ok, want)
		}
	}
}

func TestTrayAlertOverrideTakesPriority(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	h.Inject("mouse", core.Snapshot{
		Status: core.StatusWarn,
		Readings: []core.Reading{
			{ID: "battery", Value: 12, Unit: core.UnitPercent, Severity: core.SeverityWarn},
		},
	})
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 90,
		Readings: []core.Reading{
			{ID: "cpu", Value: 18, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "temp", Value: 54, Text: "54°C", Severity: core.SeverityOK},
		},
	})

	// Pinned to CPU, but <=15% mouse battery overrides when alertOverride=true.
	st, ok := trayMetric(h.Instances(), app.TrayCPU, true, true)
	if !ok || st.Level != 12 {
		t.Fatalf("alert override with 12%% mouse = (%+v, %v), want 12", st, ok)
	}
	// Disabled alertOverride respects pinned CPU mode.
	st, ok = trayMetric(h.Instances(), app.TrayCPU, false, true)
	if !ok || st.Level != 18 {
		t.Fatalf("no alert override = (%+v, %v), want CPU 18", st, ok)
	}

	// Wired/charging mouse at 12% should not hijack tray ring as a low-battery alert.
	h.Inject("mouse", core.Snapshot{
		Status: core.StatusWarn,
		Readings: []core.Reading{
			{ID: "battery", Value: 12, Unit: core.UnitPercent, Severity: core.SeverityWarn},
			{ID: "charging", Text: "有线", Severity: core.SeverityInfo},
		},
	})
	st, ok = trayMetric(h.Instances(), app.TrayCPU, true, true)
	if !ok || st.Level != 18 {
		t.Fatalf("charging mouse unexpectedly hijacked tray ring: (%+v, %v), want CPU 18", st, ok)
	}

	// Healthy mouse + critical temperature -> critical temperature takes over.
	h.Inject("mouse", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "battery", Value: 80, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})
	h.Inject("system", core.Snapshot{
		Status: core.StatusWarn,
		Health: 62,
		Readings: []core.Reading{
			{ID: "cpu", Value: 18, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "temp", Value: 91, Text: "91°C", Severity: core.SeverityCritical},
		},
	})
	st, ok = trayMetric(h.Instances(), app.TrayHealth, true, true)
	if !ok || st.Level != 91 {
		t.Fatalf("alert override with 91°C critical temp = (%+v, %v), want 91", st, ok)
	}

	// Healthy system + service outage -> service online percentage takes over in red.
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 90,
		Readings: []core.Reading{
			{ID: "cpu", Value: 18, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "temp", Value: 54, Text: "54°C", Severity: core.SeverityOK},
		},
	})
	h.Inject("services", core.Snapshot{
		Status:  core.StatusError,
		Primary: "online",
		Readings: []core.Reading{
			{ID: "online", Label: "在线", Value: 50, Unit: core.UnitPercent, Text: "1/2", Severity: core.SeverityCritical},
		},
	})
	st, ok = trayMetric(h.Instances(), app.TrayCPU, true, true)
	if !ok || st.Level != 50 {
		t.Fatalf("service outage alert takeover = (%+v, %v), want level 50", st, ok)
	}

	// Recover services and verify critical server load also takes over the tray ring.
	h.Inject("services", core.Snapshot{
		Status:  core.StatusOK,
		Primary: "online",
		Readings: []core.Reading{
			{ID: "online", Value: 100, Text: "2/2", Severity: core.SeverityOK},
		},
	})
	h.Inject("servers", core.Snapshot{
		Status:  core.StatusError,
		Primary: "load",
		Readings: []core.Reading{
			{ID: "load", Value: 96, Unit: core.UnitPercent, Severity: core.SeverityCritical},
		},
	})
	st, ok = trayMetric(h.Instances(), app.TrayCPU, true, true)
	if !ok || st.Level != 96 {
		t.Fatalf("server critical alert takeover = (%+v, %v), want level 96", st, ok)
	}
}

func TestNormalizeTrayStateDeduplicatesFractionalLevels(t *testing.T) {
	c := color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 255}
	a := normalizeTrayState(tray.State{Level: 12.1, Color: c, Dark: true})
	b := normalizeTrayState(tray.State{Level: 12.4, Color: c, Dark: true})
	d := normalizeTrayState(tray.State{Level: 12.6, Color: c, Dark: true})
	if a != b {
		t.Fatalf("12.1 and 12.4 normalized differently: %+v vs %+v", a, b)
	}
	if a == d || d.Level != 13 {
		t.Fatalf("12.6 normalized to %+v, want level 13 distinct from %+v", d, a)
	}
	offA := normalizeTrayState(tray.State{Level: 50, Offline: true, Dark: true})
	offB := normalizeTrayState(tray.State{Level: 0, Offline: true, Dark: true})
	if offA != offB || offA.Level != -1 {
		t.Fatalf("offline states normalized to %+v vs %+v, want identical Level=-1", offA, offB)
	}
}

func TestRotateLogIfNeeded(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "seeall.log")
	oldPath := logPath + ".old"

	// Below threshold: must stay in place.
	if err := os.WriteFile(logPath, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	rotateLogIfNeeded(logPath, 200)
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("small log was unexpectedly rotated: %v", err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("unexpected .old file created for small log")
	}

	// At/above threshold: moves to .old and replaces previous .old.
	if err := os.WriteFile(oldPath, []byte("ancient"), 0o644); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 256)
	big[0] = 'X'
	if err := os.WriteFile(logPath, big, 0o644); err != nil {
		t.Fatal(err)
	}
	rotateLogIfNeeded(logPath, 200)
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("oversized log still exists after rotation")
	}
	got, err := os.ReadFile(oldPath)
	if err != nil || len(got) != 256 || got[0] != 'X' {
		t.Fatalf("rotated .old content mismatch: err=%v len=%d", err, len(got))
	}
}

func TestSanitizeSSHTargetOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only helper")
	}
	for _, good := range []string{"prod", "root@10.0.0.5", "admin@nas.local:2222"} {
		if got, err := sanitizeSSHTarget(good); err != nil || got != good {
			t.Errorf("sanitizeSSHTarget(%q) = (%q, %v), want valid", good, got, err)
		}
	}
	for _, bad := range []string{"", "   ", "-oProxyCommand=calc", "host; calc", "root@host && whoami"} {
		if _, err := sanitizeSSHTarget(bad); err == nil {
			t.Errorf("sanitizeSSHTarget(%q) unexpectedly accepted", bad)
		}
	}
}

func TestRefreshCoalescerNonBlockingAndCoalesces(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var runs atomic.Int32

	rc := newRefreshCoalescer(func(fn func()) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		fn()
	}, func() {
		runs.Add(1)
	})
	defer rc.Close()

	// First trigger occupies the worker inside the blocked main-thread dispatch.
	rc.Trigger()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("worker did not enter dispatch")
	}

	// Bursting 20 triggers while the main thread is busy must never block the caller.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20 {
			rc.Trigger()
		}
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Trigger blocked while main-thread dispatch was busy")
	}

	// Unblock main-thread dispatch: both the in-flight run and the coalesced
	// pending trigger should complete without dropping the trailing update.
	close(release)
	deadline := time.Now().Add(time.Second)
	for runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := runs.Load(); got != 2 {
		t.Fatalf("coalesced runs = %d, want 2 (1 in-flight + 1 coalesced)", got)
	}
}

func TestBuildMenuItemsStructureAndActions(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Inject("system", core.Snapshot{
		Status:     core.StatusOK,
		Health:     88,
		HealthNote: "良好",
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 19, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "mem", Label: "内存", Value: 50, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})
	h.Inject("mouse", core.Snapshot{
		Status:  core.StatusOK,
		Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 89, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})

	p := panel.New(h)
	s := &state{host: h, panel: p}

	findItem := func(items []*mygo.MenuItem, match func(*mygo.MenuItem) bool) *mygo.MenuItem {
		for _, it := range items {
			if match(it) {
				return it
			}
		}
		return nil
	}

	items := s.buildMenuItems()
	sysItem := findItem(items, func(it *mygo.MenuItem) bool { return strings.HasPrefix(it.Label, "本机") })
	if sysItem == nil || !strings.Contains(sysItem.Label, "88 良好") || !strings.Contains(sysItem.Label, "CPU 19%") || !strings.Contains(sysItem.Label, "内存 50%") {
		t.Fatalf("unexpected machine menu item: %+v", sysItem)
	}
	mouseItem := findItem(items, func(it *mygo.MenuItem) bool { return strings.HasPrefix(it.Label, "鼠标") })
	if mouseItem == nil || !strings.Contains(mouseItem.Label, "89%") {
		t.Fatalf("unexpected mouse menu item: %+v", mouseItem)
	}
	// Clicking a combined device item opens its detail page directly.
	mouseItem.Click(mouseItem, nil)
	if got := p.DetailTarget(); got != "device:mouse" {
		t.Errorf("clicking mouse menu item set detail target = %q, want device:mouse", got)
	}
	// Clicking machine item returns from detail to main dashboard.
	sysItem.Click(sysItem, nil)
	if got := p.DetailTarget(); got != "" {
		t.Errorf("clicking machine menu item left detail target = %q, want empty", got)
	}

	// Visibility toggle reflects live window visibility.
	if findItem(items, func(it *mygo.MenuItem) bool { return it.Label == "显示面板" }) == nil {
		t.Errorf("hidden panel should label toggle as 显示面板")
	}
	s.winVisible.Store(true)
	items = s.buildMenuItems()
	if findItem(items, func(it *mygo.MenuItem) bool { return it.Label == "隐藏面板" }) == nil {
		t.Errorf("visible panel should label toggle as 隐藏面板")
	}

	// Tray display mode submenu switches mode and reflects radio check.
	trayMenu := findItem(items, func(it *mygo.MenuItem) bool { return it.Label == "托盘显示" })
	if trayMenu == nil || len(trayMenu.Submenu) == 0 {
		t.Fatalf("missing 托盘显示 submenu")
	}
	cpuOpt := findItem(trayMenu.Submenu, func(it *mygo.MenuItem) bool { return it.Label == "CPU 占用" })
	if cpuOpt == nil {
		t.Fatalf("missing CPU 占用 option in 托盘显示 submenu")
	}
	cpuOpt.Click(cpuOpt, nil)
	if got := h.TrayMode(); got != app.TrayCPU {
		t.Errorf("host.TrayMode() = %q, want %q", got, app.TrayCPU)
	}

	// Quit item carries Chinese label and RoleQuit.
	quitItem := findItem(items, func(it *mygo.MenuItem) bool { return it.Role == mygo.RoleQuit })
	if quitItem == nil || quitItem.Label != "退出 SeeAll" {
		t.Errorf("quit item = %+v, want Label=退出 SeeAll with RoleQuit", quitItem)
	}
}

func TestTrayMenuPosPlacesRightOfAnchor(t *testing.T) {
	area := mygo.Rectangle{X: 8, Y: 8, Width: 1264, Height: 700}
	const w, h = 264, 460

	// 1. Plenty of room on the right -> sits directly to the right of the icon.
	anchor := mygo.Rectangle{X: 800, Y: 720, Width: 24, Height: 24}
	x, y := trayMenuPos(anchor, area, w, h)
	if x != 830 || y != area.Y+area.Height-h {
		t.Errorf("open right: got (%d, %d), want (830, %d)", x, y, area.Y+area.Height-h)
	}

	// 2. Near right edge -> clamps flush to right edge instead of flipping left of anchor.
	nearRight := mygo.Rectangle{X: 1120, Y: 720, Width: 24, Height: 24}
	x, y = trayMenuPos(nearRight, area, w, h)
	wantX := area.X + area.Width - w
	if x != wantX {
		t.Errorf("near right edge: x = %d, want %d (clamped right, not flipped left)", x, wantX)
	}
	if y != area.Y+area.Height-h {
		t.Errorf("near right edge: y = %d, want %d", y, area.Y+area.Height-h)
	}

	// 3. Top taskbar -> sits at top of work area, right of anchor.
	topBar := mygo.Rectangle{X: 800, Y: 0, Width: 24, Height: 8}
	x, y = trayMenuPos(topBar, area, w, h)
	if x != 830 || y != area.Y {
		t.Errorf("top taskbar: got (%d, %d), want (830, %d)", x, y, area.Y)
	}
}
