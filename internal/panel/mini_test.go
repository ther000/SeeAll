package panel

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

// TestMiniBarFitsAndShowsLiveMetrics checks the mini HUD bar renders all five
// live numbers plus the expand control inside MiniWidth×MiniHeight without
// pushing any element past the bar's edges.
func TestMiniBarFitsAndShowsLiveMetrics(t *testing.T) {
	_, p := dashFixture(t)
	size := FitMini(1706, 912)
	p.SetSize(size)
	p.Mini = true

	tt := ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"5%", "4%", "46%", "<1K", "72%"} {
		r, ok := tt.Find(want)
		if !ok {
			t.Fatalf("mini HUD missing %q: %v", want, tt.Texts())
		}
		if r.X < -0.5 || r.X+r.W > float32(size.Width)+0.5 ||
			r.Y < -0.5 || r.Y+r.H > float32(size.Height)+0.5 {
			t.Errorf("mini HUD text %q at %+v overflows %d×%d", want, r, size.Width, size.Height)
		}
	}
	exp, ok := tt.Find(expandLabel)
	if !ok {
		t.Fatalf("mini HUD missing expand button: %v", tt.Texts())
	}
	if exp.X+exp.W > float32(size.Width)+0.5 {
		t.Errorf("expand button ends at x=%v, outside %d-wide mini HUD", exp.X+exp.W, size.Width)
	}

	// Worst-case 3-digit numbers and fast network rate must still fit cleanly
	// without overlapping the expand button on the right.
	h, p2 := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	for i := range snap.Readings {
		switch snap.Readings[i].ID {
		case "cpu":
			snap.Readings[i].Value = 99
		case "gpu":
			snap.Readings[i].Value = 98
		case "mem":
			snap.Readings[i].Value = 97
		case "net":
			snap.Readings[i].Value = 98.5 * 1024 * 1024
			snap.Readings[i].Text = "98.5 MB/s"
		}
	}
	h.Inject("system", snap)
	msnap := h.Instance("mouse").Snapshot()
	msnap.Readings[0].Value = 100
	h.Inject("mouse", msnap)
	p2.SetSize(size)
	p2.Mini = true
	tt2 := ui.NewTester(p2.View, size.Width, size.Height)
	exp2, ok := tt2.Find(expandLabel)
	if !ok || exp2.X+exp2.W > float32(size.Width)+0.5 {
		t.Fatalf("worst-case expand button pushed out: %+v", exp2)
	}
	for _, want := range []string{"99%", "98%", "97%", "99M", "100%"} {
		r, ok := tt2.Find(want)
		if !ok {
			t.Fatalf("worst-case mini HUD missing %q: %v", want, tt2.Texts())
		}
		if r.X+r.W > exp2.X {
			t.Errorf("worst-case %q at %+v overlaps expand button at x=%v", want, r, exp2.X)
		}
	}
}

// TestMiniModeToggleAndExpand checks clicking the header mini button collapses
// into the mini HUD and clicking expand returns to the full dashboard.
func TestMiniModeToggleAndExpand(t *testing.T) {
	_, p := dashFixture(t)
	var events []bool
	p.OnMini = func(on bool) { events = append(events, on) }

	// 440×740 (150% display) must still show the mini toggle without clipping.
	size := Fit(1706, 912, 1.5)
	p.SetSize(size)
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click(miniLabel); err != nil {
		t.Fatalf("cannot click mini toggle at %d×%d: %v", size.Width, size.Height, err)
	}
	if !p.Mini || len(events) != 1 || !events[0] {
		t.Fatalf("after mini click: Mini=%v, events=%v", p.Mini, events)
	}

	miniSize := FitMini(1706, 912)
	p.SetSize(miniSize)
	tt = ui.NewTester(p.View, miniSize.Width, miniSize.Height)
	if err := tt.Click(expandLabel); err != nil {
		t.Fatalf("cannot click expand button: %v", err)
	}
	if p.Mini || len(events) != 2 || events[1] {
		t.Fatalf("after expand click: Mini=%v, events=%v", p.Mini, events)
	}

	// Narrow panel drops the mini toggle before pin/awake/settings.
	narrow := Fit(400, 400, 1)
	p.SetSize(narrow)
	tt = ui.NewTester(p.View, narrow.Width, narrow.Height)
	if _, ok := tt.Find(miniLabel); ok {
		t.Errorf("narrow header at %d DIPs still shows mini toggle", narrow.Width)
	}
}

// TestMiniModeAndPosPersistAcrossReload checks saved mini HUD mode and screen
// coordinates survive a restart of the host.
func TestMiniModeAndPosPersistAcrossReload(t *testing.T) {
	dir := t.TempDir()
	h := app.NewHost(dir)
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	if h.MiniMode() {
		t.Fatal("fresh host should start with MiniMode=false")
	}
	if _, _, ok := h.MiniPos(); ok {
		t.Fatal("fresh host should have no saved MiniPos")
	}
	h.SetMiniMode(true)
	h.SetMiniPos(320, 48)

	h2 := app.NewHost(dir)
	if err := h2.Load(); err != nil {
		t.Fatal(err)
	}
	h2.Stop()
	if !h2.MiniMode() {
		t.Error("reloaded host lost MiniMode=true")
	}
	x, y, ok := h2.MiniPos()
	if !ok || x != 320 || y != 48 {
		t.Errorf("reloaded MiniPos = (%d, %d, %v), want (320, 48, true)", x, y, ok)
	}

	h2.SetTrayAlert(false)
	h2.SetHotkey(app.HotkeyCtrlAlt)

	h3 := app.NewHost(dir)
	if err := h3.Load(); err != nil {
		t.Fatal(err)
	}
	h3.Stop()
	if h3.TrayAlert() {
		t.Error("reloaded host lost TrayAlert=false")
	}
	if got := h3.Hotkey(); got != app.HotkeyCtrlAlt {
		t.Errorf("reloaded Hotkey = %q, want %q", got, app.HotkeyCtrlAlt)
	}
}

func TestMiniRateCompactsFastSpeeds(t *testing.T) {
	cases := []struct {
		r    core.Reading
		want string
	}{
		{core.Reading{Value: 0, Text: "<1 KB/s"}, "<1K"},
		{core.Reading{Value: 512}, "<1K"},
		{core.Reading{Value: 52 * 1024}, "52K"},
		{core.Reading{Value: 2.4 * 1024 * 1024}, "2.4M"},
		{core.Reading{Value: 48 * 1024 * 1024}, "48M"},
		{core.Reading{Value: 1.5 * 1024 * 1024 * 1024}, "1.5G"},
	}
	for _, tc := range cases {
		if got := miniRate(tc.r); got != tc.want {
			t.Errorf("miniRate(%+v) = %q, want %q", tc.r, got, tc.want)
		}
	}
}

func TestMiniBarPresetsFitWithoutOverflow(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 85,
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 42, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "gpu", Label: "GPU", Value: 78, Unit: core.UnitPercent, Severity: core.SeverityWarn},
			{ID: "temp", Label: "温度", Value: 69, Text: "69°C", Severity: core.SeverityOK},
			{ID: "mem", Label: "内存", Value: 64, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "net", Label: "网络", Value: 12.4 * 1024 * 1024, Unit: core.UnitBytes, Text: "12.4 MB/s", Detail: "上传 2.1 MB/s"},
		},
	})
	p.SetMini(true)
	size := FitMini(1706, 912)
	p.SetSize(size)

	h.SetMiniPreset(app.MiniGaming)
	tt := ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"42%", "78%", "69°", "64%", "12M"} {
		r, ok := tt.Find(want)
		if !ok {
			t.Errorf("gaming mini bar missing %q; texts=%v", want, tt.Texts())
			continue
		}
		if r.X+r.W > float32(size.Width) {
			t.Errorf("gaming mini token %q overflows bar width %d", want, size.Width)
		}
	}

	h.SetMiniPreset(app.MiniNetwork)
	tt = ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"↓12M", "↑2.1M", "42%", "64%", "72%"} {
		r, ok := tt.Find(want)
		if !ok {
			t.Errorf("network mini bar missing %q; texts=%v", want, tt.Texts())
			continue
		}
		if r.X+r.W > float32(size.Width) {
			t.Errorf("network mini token %q overflows bar width %d", want, size.Width)
		}
	}
}
