package panel

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

// dashFixture is the panel the dashboard is drawn for: a machine that scores
// itself, names its parts and lists what it runs, and a mouse beside it.
func dashFixture(t *testing.T) (*app.Host, *App) {
	t.Helper()
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()
	h.OnChange = func() {}
	h.ClearHistory()

	h.Inject("mouse", core.Snapshot{
		Status: core.StatusOK, Title: "Rapoo Gaming Device",
		Subtitle: "无线 · 72%", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 72, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Detail: "2 秒前"},
			{ID: "link", Label: "连接", Text: "无线", Severity: core.SeverityOK},
			{ID: "dpi", Label: "DPI", Value: 1200, Severity: core.SeverityNone},
		},
	})
	h.Inject("bluetooth", core.Snapshot{Status: core.StatusOffline, Primary: "battery"})
	h.Inject("gamepad", core.Snapshot{Status: core.StatusOffline, Primary: "battery"})
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK, Title: "DESKTOP-4K1", Subtitle: "Windows 11 26H2", Primary: "cpu",
		Health: 90, HealthNote: "很好",
		Weather: &core.Weather{
			TempC: 18, Text: "多云", Kind: "partly", Place: "重庆", At: time.Now(),
		},
		Facts: []core.Fact{
			{Value: "Ryzen 7 6800H"},
			{Value: "13.7 GB"},
			{Value: "Windows 11 26H2"},
			{Label: "已运行", Value: "2天2小时"},
		},
		Processes: []core.Process{
			{Name: "QQ", Mem: 391 * 1024 * 1024},
			{Name: "DeepSeek Harness", Mem: 254 * 1024 * 1024},
			{Name: "Windows 服务主进程", Mem: 222 * 1024 * 1024, CPU: 3.3},
			{Name: "Everything", Mem: 143 * 1024 * 1024},
			{Name: "Quicker", Mem: 128 * 1024 * 1024},
		},
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 5, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "2.24 GHz", Detail: "16 线程"},
			{ID: "gpu", Label: "GPU", Value: 4, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "RTX 3060", Detail: "50°C · 2.1 / 5.9 GB"},
			{ID: "mem", Label: "内存", Value: 46, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "压力正常", Detail: "6.39 GB / 13.7 GB"},
			{ID: "disk", Label: "可用空间", Value: 63 * 1024 * 1024 * 1024, Unit: core.UnitBytes,
				Severity: core.SeverityOK, Badge: "C: · 159 GB", Detail: "已用 96 GB · 60%"},
			{ID: "net", Label: "网络", Text: "<1 KB/s",
				Severity: core.SeverityOK, Badge: "Wi-Fi", Detail: "上传 <1 KB/s"},
			{ID: "temp", Label: "温度", Value: 54, Text: "54°C",
				Severity: core.SeverityOK, Badge: "正常", Detail: "系统 54° · GPU 50°"},
			{ID: "vram", Label: "显存", Value: 36, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Detail: "2.1 GB / 5.9 GB"},
			{ID: "battery", Label: "电池", Value: 100, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "健康 78%", Detail: "已充满"},
			{ID: "uptime", Label: "开机", Text: "2天2小时", Severity: core.SeverityNone},
		},
	})
	h.InjectHistory("system", "cpu", flat(5, 40))
	h.InjectHistory("system", "gpu", wave(4, 40, 3))
	h.InjectHistory("system", "mem", wave(46, 40, 3))
	h.InjectHistory("mouse", "battery", wave(72, 40, 6))

	p := New(h)
	p.SetSize(designSize())
	p.SetSelected("system")
	return h, p
}

// designSize is the panel at the design's own size: 660×1110 DIPs, which is
// what Fit gives a display with room to spare at 100%.
func designSize() Metrics { return Fit(4000, 4000, 1) }

// flat and wave make histories for the charts.
func flat(v float64, count int) []float64 { return wave(v, count, 0) }

func wave(v float64, count int, wobble float64) []float64 {
	out := make([]float64, count)
	for i := range out {
		out[i] = v + wobble*float64(i%3)/2
	}
	return out
}

// TestTheDashboardIsOneScreen checks the page is one window and not more: at
// the design's size and at the 440×740 DIPs a 150% display gives the panel,
// every part of it — the score, the four rows of cards, the last program — is
// inside the window, so nothing has to be scrolled to.
func TestTheDashboardIsOneScreen(t *testing.T) {
	for _, size := range []Metrics{
		designSize(),        // 660×1110
		Fit(1706, 912, 1.5), // 440×740, a 150% display
		Fit(1920, 1040, 1),  // 618×1040, a 100% display whose work area is short
	} {
		_, p := dashFixture(t)
		p.SetSize(size)
		tt := ui.NewTester(p.View, size.Width, size.Height)

		last := float32(0)
		for _, s := range tt.Texts() {
			r, _ := tt.Find(s)
			if r.X < -0.5 || r.X+r.W > float32(size.Width)+0.5 ||
				r.Y < -0.5 || r.Y+r.H > float32(size.Height)+0.5 {
				t.Errorf("at %d×%d, %q is at %+v, outside the panel",
					size.Width, size.Height, s, r)
			}
			last = max(last, r.Y+r.H)
		}
		// The last line of the page has room under it rather than running
		// into the window's edge: the page fits, it is not being cut.
		if last > float32(size.Height)-4 {
			t.Errorf("at %d×%d the page ends at y=%v, at the window's edge",
				size.Width, size.Height, last)
		}
	}
}

// TestEveryCardIsTheSameSize checks the core metric tracks keep equal 2-column
// geometry and that all battery-reporting devices (machine battery + wireless
// peripherals) are merged into one unified full-width power card below them.
func TestEveryCardIsTheSameSize(t *testing.T) {
	_, p := dashFixture(t)
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)

	// Core metric tracks stay in two aligned columns.
	cpu, ok := tt.Find("CPU")
	if !ok {
		t.Fatalf("CPU track missing: %v", tt.Texts())
	}
	gpu, ok := tt.Find("GPU")
	if !ok {
		t.Fatalf("GPU track missing: %v", tt.Texts())
	}
	temp, ok := tt.Find("温度")
	if !ok {
		t.Fatalf("temp track missing: %v", tt.Texts())
	}
	disk, ok := tt.Find("可用空间")
	if !ok {
		t.Fatalf("disk track missing: %v", tt.Texts())
	}
	if got, want := disk.X-temp.X, gpu.X-cpu.X; abs(got-want) > 1 {
		t.Errorf("temp and disk are %v apart, CPU and GPU %v", got, want)
	}

	// Machine battery and mouse sit inside the single unified power card.
	powerCard, ok := tt.Find("查看设备电量详情")
	if !ok {
		t.Fatalf("unified power card missing: %v", tt.Texts())
	}
	if powerCard.Y <= disk.Y {
		t.Errorf("power card at y=%v should sit below disk track at y=%v", powerCard.Y, disk.Y)
	}
	if _, split := tt.Find("查看鼠标详情"); split {
		t.Errorf("mouse unexpectedly rendered as a separate dashboard card")
	}
	if _, split := tt.Find("查看电池详情"); split {
		t.Errorf("battery unexpectedly rendered as a separate dashboard card")
	}

	battery, ok := tt.Find("电池")
	if !ok {
		t.Fatalf("the machine battery has no slot in power card: %v", tt.Texts())
	}
	mouse, ok := tt.Find("鼠标")
	if !ok {
		t.Fatalf("the mouse has no slot in power card: %v", tt.Texts())
	}
	if abs(battery.Y-mouse.Y) > 1 {
		t.Errorf("the machine battery and the mouse are not on one row: y=%v and y=%v",
			battery.Y, mouse.Y)
	}
	if mouse.X <= battery.X {
		t.Errorf("the mouse at x=%v is not to the right of the machine battery at x=%v",
			mouse.X, battery.X)
	}
	for _, badge := range []string{"健康 78%", "无线"} {
		r, ok := tt.Find(badge)
		if !ok {
			t.Fatalf("the power card has no badge %q: %v", badge, tt.Texts())
		}
		if r.X+r.W > DesignWidth-dashGutter+0.5 {
			t.Errorf("%q ends at x=%v, past the card that ends at %v",
				badge, r.X+r.W, DesignWidth-dashGutter)
		}
	}

	batteryValue, ok := tt.Find("100")
	if !ok {
		t.Fatalf("the battery shows no level: %v", tt.Texts())
	}
	mouseValue, ok := tt.Find("72")
	if !ok {
		t.Fatalf("the mouse shows no level: %v", tt.Texts())
	}
	if abs(batteryValue.Y-mouseValue.Y) > 1 {
		t.Errorf("battery value y=%v and mouse value y=%v are not aligned", batteryValue.Y, mouseValue.Y)
	}
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// TestTheMouseCardShowsTheDevice checks the mouse's card says whose it is, how
// it is connected, its level, and what the device calls itself.
func TestTheMouseCardShowsTheDevice(t *testing.T) {
	_, p := dashFixture(t)
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)

	if !tt.HasText("鼠标") {
		t.Fatalf("the machine's page does not name the mouse: %v", tt.Texts())
	}
	if !tt.HasText("72") {
		t.Errorf("the mouse's level is not on the page: %v", tt.Texts())
	}
	if !tt.HasText("无线") {
		t.Errorf("the mouse's card does not say how it is connected: %v", tt.Texts())
	}
	if !tt.HasText("Rapoo Gaming Device") {
		t.Errorf("the mouse's card does not say what the device calls itself: %v", tt.Texts())
	}
	if !tt.HasText("DPI 1200") {
		t.Errorf("the mouse's card does not say the rest of what it reports: %v", tt.Texts())
	}

	// The DPI sits on the compact sub-line below the battery bar alongside the
	// link badge and device name, without repeating in the device name string.
	level, ok := tt.Find("72")
	if !ok {
		t.Fatalf("the mouse's card has no level: %v", tt.Texts())
	}
	dpi, ok := tt.Find("DPI 1200")
	if !ok {
		t.Fatalf("the mouse's card has no DPI: %v", tt.Texts())
	}
	devName, ok := tt.Find("Rapoo Gaming Device")
	if !ok {
		t.Fatalf("the mouse's card has no device name: %v", tt.Texts())
	}
	if dpi.Y <= level.Y+level.H {
		t.Errorf("the DPI at y=%v should sit on the sub-line below the level at y=%v..%v",
			dpi.Y, level.Y, level.Y+level.H)
	}
	if dpi.Y < devName.Y-2 || dpi.Y > devName.Y+devName.H+2 {
		t.Errorf("the DPI at y=%v is not aligned on the sub-line with device name at y=%v",
			dpi.Y, devName.Y)
	}
	if tt.HasText("Rapoo Gaming Device · DPI 1200") {
		t.Errorf("the card still repeats the DPI in its line: %v", tt.Texts())
	}
}

// TestTheGPUModelDoesNotPushOutItsTitle checks a card's badge gives way to its
// title: the plugins name a graphics card in the badge, and a long name must be
// cut rather than push "GPU" off the card.
func TestTheGPUModelDoesNotPushOutItsTitle(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	for i := range snap.Readings {
		if snap.Readings[i].ID == "gpu" {
			snap.Readings[i].Badge = "NVIDIA GeForce RTX 3060 Laptop GPU"
		}
	}
	h.Inject("system", snap)

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	title, ok := tt.Find("GPU")
	if !ok {
		t.Fatalf("the card lost its title to its badge: %v", tt.Texts())
	}
	// The card has to name the card in less room than the whole model takes:
	// the badge says what it could, and ends at a word where it could.
	var badge ui.Rect
	var model string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "NVIDIA") {
			model = s
			badge, ok = tt.Find(s)
		}
	}
	if model == "" || !ok {
		t.Fatalf("the card does not show the model: %v", tt.Texts())
	}
	if !strings.HasSuffix(model, "…") || strings.HasSuffix(model, " …") {
		t.Errorf("the badge shows %q, want the model cut at a word", model)
	}
	// The badge sits on the sub-line below the waveform, capped to half a card
	// so it never crowds the sub-detail or overflows the cell.
	cardW := float32(DesignWidth-2*dashGutter-dashGap) / 2
	half := (cardW - 2*dashCardPad) / 2
	if badge.W > half+1 {
		t.Errorf("the model's badge is %v wide, more than half a card (%v)", badge.W, half)
	}
	if badge.Y <= title.Y+title.H {
		t.Errorf("the model at y=%v is not placed on the sub-line below the title at y=%v..%v",
			badge.Y, title.Y, title.Y+title.H)
	}
	// The badge stays inside its card: the right column ends at the gutter.
	if badge.X+badge.W > DesignWidth-dashGutter+0.5 {
		t.Errorf("the model ends at x=%v, outside the card that ends at %v",
			badge.X+badge.W, DesignWidth-dashGutter)
	}
}

// TestTheFactsStayInsideTheirPills: a line of facts too wide for the panel is
// capped to fit, and capping a pill has to shorten its words. A pill whose box
// is capped while its text is drawn whole runs over the pill beside it — which
// is what a 150% display, where the design's 660 pixels become 440 DIP, showed.
func TestTheFactsStayInsideTheirPills(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	snap.Facts = []core.Fact{
		{Value: "Ryzen 7 6800H"},
		{Value: "13.7 GB"},
		{Value: "Windows 11 26H2"},
		{Label: "已运行", Value: "2天18小时"},
	}
	h.Inject("system", snap)
	p.SetSize(Fit(2560, 1440, 1.5)) // 440×740: the design on a 150% display
	tt := ui.NewTester(p.View, p.Size.Width, p.Size.Height)

	// Two pills' words keep both paddings and the gap between the pills: a
	// text wider than the box it was given eats into that room.
	want := float32(2*dashFactPadX + dashFactGap)
	end := float32(0)
	for i, text := range []string{"Ryzen 7 6800H", "13.7 GB", "Windows 11 26H2", "已运行 2天18小时"} {
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("the header lost the pill %q: %v", text, tt.Texts())
		}
		if i > 0 {
			if gap := r.X - end; gap < want-0.5 {
				t.Errorf("%q starts %v after the words before it, want %v: its text is drawn over its pill",
					text, gap, want)
			}
		}
		end = r.X + r.W
	}
	if end > float32(p.Size.Width-dashGutter)+0.5 {
		t.Errorf("the last pill's words end at x=%v, outside the header's room", end)
	}
}

// TestTheWeatherLeadsTheHeader: with a service that answers, the top of the
// page is the sky — a mark, the temperature and the word for it — and the
// machine's score steps back to a pill beside the buttons instead of the big
// number it is when no sky is known.
func TestTheWeatherLeadsTheHeader(t *testing.T) {
	_, p := dashFixture(t)
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)

	temp, ok := tt.Find("18°")
	if !ok {
		t.Fatalf("the header does not say the temperature: %v", tt.Texts())
	}
	word, ok := tt.Find("多云")
	if !ok {
		t.Fatalf("the header does not say the sky: %v", tt.Texts())
	}
	city, ok := tt.Find("重庆")
	if !ok {
		t.Fatalf("the header does not say the city: %v", tt.Texts())
	}
	if word.X < temp.X+temp.W || city.X < temp.X+temp.W {
		t.Errorf("the sky (%+v) / city (%+v) are not beside the temperature at x=%v..%v",
			word, city, temp.X, temp.X+temp.W)
	}

	score, ok := tt.Find("90 很好")
	if !ok {
		t.Fatalf("the score is not on the page at all: %v", tt.Texts())
	}
	// Small: a pill's words, not the 42-pixel number the score is on a page
	// with no sky.
	if score.H > 26 {
		t.Errorf("the score is set %v tall, want the facts' size rather than the header's",
			score.H)
	}
	if score.X < word.X+word.W {
		t.Errorf("the score at x=%v is not to the right of the sky that ends at %v",
			score.X, word.X+word.W)
	}
	// The big number is gone: it is the same fact, and a fact told twice is a
	// line nobody reads.
	for _, s := range tt.Texts() {
		if s == "90" {
			t.Errorf("the header still draws the score as its own number: %v", tt.Texts())
		}
	}
}

// TestTheSkySaysItsCity checks the phrase beside the temperature: the sky and
// the city it is over, joined when both are known and one of them alone when
// the service could not say the other — rather than a stray separator or an
// empty gap where a word should be.
func TestTheSkySaysItsCity(t *testing.T) {
	for _, c := range []struct {
		text, place string
		want        []string
	}{
		{"多云", "重庆", []string{"多云", "重庆"}},
		{"多云", "", []string{"多云"}},
		{"", "重庆", []string{"重庆"}},
	} {
		h, p := dashFixture(t)
		snap := h.Instance("system").Snapshot()
		snap.Weather = &core.Weather{
			TempC: 18, Text: c.text, Kind: "partly", Place: c.place, At: time.Now(),
		}
		h.Inject("system", snap)
		tt := ui.NewTester(p.View, DesignWidth, DesignHeight)

		for _, w := range c.want {
			if !tt.HasText(w) {
				t.Errorf("sky %q over %q reads %v, want %q", c.text, c.place, tt.Texts(), w)
			}
		}
		// The temperature is what the phrase hangs off, whatever the services
		// managed to say.
		if !tt.HasText("18°") {
			t.Errorf("sky %q over %q left the header without a temperature", c.text, c.place)
		}
	}
}

// TestTheScoreLeadsWithoutASky: a machine whose source cannot ask about the
// weather — one that is offline, or a source that never asks — leads with its
// score in the size the sky would have taken, rather than with an empty space.
func TestTheScoreLeadsWithoutASky(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	snap.Weather = nil
	h.Inject("system", snap)
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)

	score, ok := tt.Find("90")
	if !ok {
		t.Fatalf("a page with no weather lost its score: %v", tt.Texts())
	}
	if score.H < 40 {
		t.Errorf("the score is set %v tall, want the header's own size", score.H)
	}
	if !tt.HasText("很好") {
		t.Errorf("the score lost its word: %v", tt.Texts())
	}
	if tt.HasText("多云") {
		t.Errorf("a page with no weather draws weather: %v", tt.Texts())
	}
}

// TestTheScoreNeverCrowdsTheFacts: the score is a pill on the header's first
// line, not a fifth fact. The four facts fill a 440 DIP panel — the one a 150%
// display gives the design — exactly, so a fifth pill there would cut them, and
// the fact that would lose its end is the machine's uptime.
func TestTheScoreNeverCrowdsTheFacts(t *testing.T) {
	_, p := dashFixture(t)
	p.SetSize(Fit(2560, 1440, 1.5)) // 440×740
	tt := ui.NewTester(p.View, p.Size.Width, p.Size.Height)

	for _, fact := range []string{"Ryzen 7 6800H", "13.7 GB", "Windows 11 26H2", "已运行 2天2小时"} {
		if !tt.HasText(fact) {
			t.Errorf("the weather and the score crowded the fact %q: %v", fact, tt.Texts())
		}
	}
	score, ok := tt.Find("90 很好")
	if !ok {
		t.Fatalf("the score is not on the page: %v", tt.Texts())
	}
	facts, _ := tt.Find("Ryzen 7 6800H")
	if score.Y+score.H > facts.Y {
		t.Errorf("the score at y=%v..%v is not above the facts' line at y=%v",
			score.Y, score.Y+score.H, facts.Y)
	}
}

// TestALongBadgeEndsAtAWholeWord: a model longer than the badge has room for is
// cut where a word ends, so the badge reads "RTX 3060…" rather than "RTX 3060
// La…", and the words it keeps stay inside its own surface.
func TestALongBadgeEndsAtAWholeWord(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	for i := range snap.Readings {
		if snap.Readings[i].ID == "gpu" {
			snap.Readings[i].Badge = "NVIDIA GeForce RTX 3060 Laptop"
		}
	}
	h.Inject("system", snap)
	p.SetSize(Fit(2560, 1440, 1.5))
	tt := ui.NewTester(p.View, p.Size.Width, p.Size.Height)

	foundCut := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "NVIDIA") && strings.HasSuffix(s, "…") && !strings.HasSuffix(s, " …") {
			foundCut = true
			break
		}
	}
	if !foundCut {
		t.Errorf("a model too long for half a card was not ended at a word: %v", tt.Texts())
	}
	if tt.HasText("NVIDIA GeForce RTX 3060 Laptop") {
		t.Errorf("the whole model is still drawn, over a badge it does not fit: %v", tt.Texts())
	}
}

func TestDownsampleMaxPreservesSpikes(t *testing.T) {
	// 120 samples collapsed into 60 bars must keep a single-sample 95% spike
	// instead of averaging it down.
	in := make([]float64, 120)
	for i := range in {
		in[i] = 5
	}
	in[41] = 95
	got := downsampleMax(in, 8, 60)
	if len(got) != 60 {
		t.Fatalf("len(got) = %d, want 60", len(got))
	}
	if got[20] != 95 {
		t.Errorf("bucket 20 = %v, want 95 (spike lost during downsampling)", got[20])
	}
	if got[59] != 8 {
		t.Errorf("last bar = %v, want current value 8", got[59])
	}
}

func TestVibrancyKeepsBackdropTranslucent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var offDash, lowDash, midDash, highDash, nonVibDash dash
		tt := ui.NewTester(func(c *ui.Context) {
			if c.Vibrancy() {
				offDash = dashForBackdrop(c, dark, false, 0.5)
				lowDash = dashForBackdrop(c, dark, true, 0.0)
				midDash = dashForBackdrop(c, dark, true, 0.5)
				highDash = dashForBackdrop(c, dark, true, 1.0)
			} else {
				nonVibDash = dashForBackdrop(c, dark, true, 0.5)
			}
		}, 120, 80)
		tt.SetVibrancy(false)
		tt.SetVibrancy(true)

		if nonVibDash.canvasTop.A != 255 || offDash.canvasTop.A != 255 {
			t.Errorf("dark=%v disabled/non-vibrancy canvas must be opaque, got nonVib=%d off=%d",
				dark, nonVibDash.canvasTop.A, offDash.canvasTop.A)
		}
		if !(lowDash.canvasTop.A < midDash.canvasTop.A && midDash.canvasTop.A < highDash.canvasTop.A) {
			t.Errorf("dark=%v strength did not increase frost monotonically: 0%%=%d 50%%=%d 100%%=%d",
				dark, lowDash.canvasTop.A, midDash.canvasTop.A, highDash.canvasTop.A)
		}
		if lowDash.canvasTop.A >= 25 || highDash.canvasTop.A >= 170 {
			t.Errorf("dark=%v alpha range out of bounds: low=%d high=%d",
				dark, lowDash.canvasTop.A, highDash.canvasTop.A)
		}
	}
}

func TestAcrylicToggleAndPersistence(t *testing.T) {
	dir := t.TempDir()
	h := app.NewHost(dir)
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()
	h.OnChange = func() {}

	p := New(h)
	p.SetSize(Fit(1706, 912, 1.5))
	p.SetSelected(SettingsPage)
	var events []bool
	p.OnAcrylic = func(on bool) { events = append(events, on) }

	tt := ui.NewTester(p.View, p.Size.Width, p.Size.Height)
	if !tt.HasText("亚克力背景") || !tt.HasText("亚克力程度") {
		t.Fatalf("settings missing acrylic controls when enabled: %v", tt.Texts())
	}
	if err := tt.Click("切换亚克力背景"); err != nil {
		t.Fatalf("cannot toggle acrylic off: %v", err)
	}
	if p.Acrylic || len(events) != 1 || events[0] {
		t.Fatalf("after toggle off: Acrylic=%v, events=%v", p.Acrylic, events)
	}
	tt = ui.NewTester(p.View, p.Size.Width, p.Size.Height)
	if tt.HasText("亚克力程度") {
		t.Errorf("acrylic strength slider should hide when acrylic is off")
	}

	h.SetAcrylicStrength(0.25)

	h2 := app.NewHost(dir)
	if err := h2.Load(); err != nil {
		t.Fatal(err)
	}
	h2.Stop()
	if h2.Acrylic() {
		t.Errorf("reloaded host lost Acrylic=false")
	}
	if got := h2.AcrylicStrength(); got != 0.25 {
		t.Errorf("reloaded AcrylicStrength = %v, want 0.25", got)
	}
}

// TestADeviceWithoutDataKeepsItsCard checks a device that reports nothing is
// still on the page, saying so: a card that disappears is a device the user
// forgets the panel watches.
func TestADeviceWithoutDataKeepsItsCard(t *testing.T) {
	h, p := dashFixture(t)
	h.Inject("mouse", core.Snapshot{Status: core.StatusOffline})
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)

	if !tt.HasText("鼠标") {
		t.Fatalf("a device that reports nothing lost its card: %v", tt.Texts())
	}
	if !tt.HasText("未连接") {
		t.Errorf("the card does not say the device is not answering: %v", tt.Texts())
	}
	if !tt.HasText("—") {
		t.Errorf("the card shows no level at all: %v", tt.Texts())
	}
}

// TestDashboardKeepsItsShapeWhenNarrow checks the page is laid out from the
// window's width rather than from the design's: the panel on a 150% display is
// narrower than the design, and a card that kept the design's width would hang
// off its edge.
func TestDashboardKeepsItsShapeWhenNarrow(t *testing.T) {
	for _, size := range []Metrics{
		designSize(),
		Fit(1706, 912, 1.5),
		Fit(400, 400, 1), // a small display, where the panel shrinks
	} {
		_, p := dashFixture(t)
		p.SetSize(size)
		tt := ui.NewTester(p.View, size.Width, size.Height)
		for _, s := range tt.Texts() {
			r, _ := tt.Find(s)
			if r.X < -0.5 || r.X+r.W > float32(size.Width)+0.5 {
				t.Errorf("at %d×%d, %q spans %v..%v, outside the window",
					size.Width, size.Height, s, r.X, r.X+r.W)
			}
		}
	}
}

// TestDashboardDegradesWithoutData checks a machine that reports less is drawn
// with less: no score means the page leads with the machine's name, no programs
// means no list, and no battery means no card — rather than an empty box where
// each would have been.
func TestDashboardDegradesWithoutData(t *testing.T) {
	h, p := dashFixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK, Title: "旧电脑", Subtitle: "Windows 10",
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 71, Unit: core.UnitPercent,
				Severity: core.SeverityWarn, Detail: "8 线程"},
		},
	})
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	texts := strings.Join(tt.Texts(), " ")

	if !tt.HasText("旧电脑") {
		t.Errorf("a page without a score does not name the machine: %s", texts)
	}
	if !tt.HasText("CPU") {
		t.Errorf("the one reading it reports is not shown: %s", texts)
	}
	for _, absent := range []string{"高占用进程", "电池", "本机", "显存", "开机"} {
		if tt.HasText(absent) {
			t.Errorf("the page shows %q although the machine reports no such thing: %s", absent, texts)
		}
	}
	if !tt.HasText("高负载") {
		t.Errorf("a busy processor is not called one: %s", texts)
	}
}

// TestTheHeaderHoldsTheScreenOn checks the header's own button holds the
// screen on and then lets it go: a hold nobody can release is a screen that
// stays lit all night, and a button that only turns on would look the same.
func TestTheHeaderHoldsTheScreenOn(t *testing.T) {
	_, p := dashFixture(t)
	var asked []bool
	p.OnKeepAwake = func(on bool) error {
		asked = append(asked, on)
		return nil
	}
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if _, ok := tt.Find(keepAwakeLabel); !ok {
		t.Fatalf("the header offers no way to hold the screen on: %v", tt.Texts())
	}

	if err := tt.Click(keepAwakeLabel); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !asked[0] {
		t.Fatalf("the first press asked for %v, want the screen held on", asked)
	}
	if !p.KeepAwake {
		t.Error("the panel does not show the hold it asked for")
	}

	if err := tt.Click(keepAwakeLabel); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || asked[1] {
		t.Fatalf("the second press asked for %v, want the machine let go", asked)
	}
	if p.KeepAwake {
		t.Error("the panel still shows the hold after letting go")
	}
}

// TestARefusedHoldLeavesTheButtonDark checks the one thing a mode button must
// not do: stay lit over a screen that still turns itself off.
func TestARefusedHoldLeavesTheButtonDark(t *testing.T) {
	_, p := dashFixture(t)
	p.OnKeepAwake = func(bool) error { return errors.New("锁定的会话") }

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if err := tt.Click(keepAwakeLabel); err != nil {
		t.Fatal(err)
	}
	if p.KeepAwake {
		t.Error("the button lights up although the machine refused the hold")
	}
}

// TestTheNarrowHeaderGivesUpTheHoldFirst checks a panel too narrow for every
// action keeps the two that have no other way in — the refresh and the
// settings — instead of pushing one of them off the window to make room.
func TestTheNarrowHeaderGivesUpTheHoldFirst(t *testing.T) {
	_, p := dashFixture(t)
	p.SetSize(Fit(400, 400, 1))
	tt := ui.NewTester(p.View, p.Size.Width, p.Size.Height)

	if _, ok := tt.Find(keepAwakeLabel); ok {
		t.Errorf("the header at %d wide still carries the hold", p.Size.Width)
	}
	gear, ok := tt.Find("打开设置")
	if !ok {
		t.Fatalf("the narrow header lost the settings: %v", tt.Texts())
	}
	if end := gear.X + gear.W; end > float32(p.Size.Width) {
		t.Errorf("the gear ends at x=%v, outside the %d-wide window", end, p.Size.Width)
	}
}

// TestTheGearOpensTheSettingsAndTheBackReturns checks the panel has two pages
// and one way between them: the header's gear opens the settings, and the
// settings' back returns to the machine's page.
func TestTheGearOpensTheSettingsAndTheBackReturns(t *testing.T) {
	h, p := dashFixture(t)
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if err := tt.Click("打开设置"); err != nil {
		t.Fatalf("the header offers no settings: %v", tt.Texts())
	}
	if p.Selected() != SettingsPage {
		t.Fatalf("the gear showed %q, want the settings", p.Selected())
	}

	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	if _, ok := tt.Find("返回"); !ok {
		t.Fatalf("the settings have no way back: %v", tt.Texts())
	}
	if !tt.HasText("开机自启") {
		t.Errorf("the settings page lost its own rows: %v", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	if p.Selected() == SettingsPage {
		t.Fatal("back stayed in the settings")
	}
	if got := p.Selected(); got != h.LastInstance() {
		t.Errorf("back chose %q, want the monitor the panel was on, %q", got, h.LastInstance())
	}
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	if !tt.HasText("高占用进程") {
		t.Errorf("back did not return to the machine's page: %v", tt.Texts())
	}
}

// TestProcessHeaderSwitchesSortColumn checks clicking "% CPU" reorders the
// process table so a CPU-heavy low-memory program surfaces at the top.
func TestProcessHeaderSwitchesSortColumn(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	for i := len(snap.Processes); i < dashProcMax; i++ {
		snap.Processes = append(snap.Processes, core.Process{
			Name: fmt.Sprintf("helper-%02d", i+1),
			Mem:  float64(120-i) * 1024 * 1024,
			CPU:  0.1,
		})
	}
	snap.Processes = append(snap.Processes,
		core.Process{Name: "cc1plus", Mem: 30 << 20, CPU: 68.5},
	)
	h.Inject("system", snap)

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if tt.HasText("cc1plus") {
		t.Fatalf("memory-sorted list unexpectedly showed low-memory cc1plus: %v", tt.Texts())
	}
	if err := tt.Click("按 CPU 排序"); err != nil {
		t.Fatalf("cannot click CPU sort header: %v", err)
	}
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	cpuRow, ok := tt.Find("cc1plus")
	if !ok {
		t.Fatalf("CPU-sorted top 5 did not surface cc1plus: %v", tt.Texts())
	}
	qqRow, ok := tt.Find("QQ")
	if ok && cpuRow.Y > qqRow.Y {
		t.Errorf("cc1plus at y=%v should sit above 0%% CPU QQ at y=%v", cpuRow.Y, qqRow.Y)
	}
	if err := tt.Click("按内存排序"); err != nil {
		t.Fatalf("cannot click memory sort header: %v", err)
	}
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	if tt.HasText("cc1plus") {
		t.Errorf("switching back to memory sort still shows low-memory cc1plus: %v", tt.Texts())
	}
}

// TestSeverityOverridesCardColor checks warning and critical readings switch
// their card accent away from the normal calm palette so trouble stands out.
func TestSeverityOverridesCardColor(t *testing.T) {
	d := dash{
		Theme: &ui.Theme{
			Warning: ui.Hex("#d9a26e"),
			Danger:  ui.Hex("#f87171"),
		},
		waveCol: ui.Hex("#82c8ff"),
		teal:    ui.Hex("#45b394"),
		blue:    ui.Hex("#4a8fe7"),
		mint:    ui.Hex("#4fd6a9"),
	}
	if got := dashColor(d, core.Reading{ID: "temp", Severity: core.SeverityOK}); got != d.waveCol {
		t.Errorf("normal temp color = %v, want waveCol", got)
	}
	if got := dashColor(d, core.Reading{ID: "temp", Severity: core.SeverityWarn}); got != d.Warning {
		t.Errorf("warn temp color = %v, want warning", got)
	}
	if got := dashColor(d, core.Reading{ID: "disk", Severity: core.SeverityCritical}); got != d.Danger {
		t.Errorf("critical disk color = %v, want danger", got)
	}
	if got := dashScoreColor(d, 90); got != d.mint {
		t.Errorf("score 90 color = %v, want mint", got)
	}
	if got := dashScoreColor(d, 70); got != d.Warning {
		t.Errorf("score 70 color = %v, want warning", got)
	}
	if got := dashScoreColor(d, 50); got != d.Danger {
		t.Errorf("score 50 color = %v, want danger", got)
	}
}

// TestWeatherTooltipIncludesDailyDetails checks the weather hover text formats
// range, feels-like, humidity and update time cleanly.
func TestWeatherTooltipIncludesDailyDetails(t *testing.T) {
	w := core.Weather{
		TempC: 18, FeelsLikeC: 17, HasFeelsLike: true,
		Humidity: 62, HasHumidity: true,
		LowC: 14, HighC: 21, HasRange: true,
		At: time.Date(2026, 11, 26, 13, 41, 0, 0, time.Local),
	}
	got := weatherTooltip(w)
	want := "今日 14°–21° · 体感 17° · 湿度 62% · 天气 13:41 更新"
	if got != want {
		t.Errorf("weatherTooltip = %q, want %q", got, want)
	}
}

// TestTheHeaderPinsThePanel checks clicking the pin button toggles Pinned and
// notifies the host, while a narrow window drops the pin button before the
// essential refresh/settings controls.
func TestTheHeaderPinsThePanel(t *testing.T) {
	_, p := dashFixture(t)
	var states []bool
	p.OnPin = func(on bool) { states = append(states, on) }

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if err := tt.Click(pinLabel); err != nil {
		t.Fatalf("cannot click pin button: %v", err)
	}
	if !p.Pinned || len(states) != 1 || !states[0] {
		t.Fatalf("pin state = %v, events = %v, want pinned", p.Pinned, states)
	}
	if err := tt.Click(pinLabel); err != nil {
		t.Fatalf("cannot unpin: %v", err)
	}
	if p.Pinned || len(states) != 2 || states[1] {
		t.Fatalf("unpin state = %v, events = %v, want unpinned", p.Pinned, states)
	}

	p.SetSize(Fit(400, 400, 1))
	tt = ui.NewTester(p.View, p.Size.Width, p.Size.Height)
	if _, ok := tt.Find(pinLabel); ok {
		t.Errorf("narrow panel at %d DIPs still shows pin button", p.Size.Width)
	}
}

// TestQuickActionsCopyAndOpen checks clicking the facts line copies a summary
// and clicking the process heading or disk card opens the right target.
func TestQuickActionsCopyAndOpen(t *testing.T) {
	_, p := dashFixture(t)
	var copied string
	var opened []string
	p.OnCopy = func(s string) { copied = s }
	p.OnOpen = func(target string) error {
		opened = append(opened, target)
		return nil
	}

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if err := tt.Click("复制配置摘要"); err != nil {
		t.Fatalf("cannot click facts row: %v", err)
	}
	if !strings.Contains(copied, "Ryzen 7 6800H") || !strings.Contains(copied, "Windows 11 26H2") {
		t.Errorf("copied summary = %q, want machine specs", copied)
	}
	if err := tt.Click("打开任务管理器"); err != nil {
		t.Fatalf("cannot click process heading: %v", err)
	}
	if len(opened) != 1 || opened[0] != "taskmgr.exe" {
		t.Errorf("opened = %v, want [taskmgr.exe]", opened)
	}
}

// TestOptionalBluetoothCardAppearsOnlyWhenConnected checks a HideWhenOffline
// device stays hidden when nothing is connected and appears as a device card
// once a Bluetooth peripheral reports its battery.
func TestOptionalBluetoothCardAppearsOnlyWhenConnected(t *testing.T) {
	h, p := dashFixture(t)
	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if tt.HasText("蓝牙") {
		t.Fatalf("offline bluetooth unexpectedly took a card: %v", tt.Texts())
	}

	h.Inject("bluetooth", core.Snapshot{
		Status: core.StatusOK, Title: "AirPods Pro", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 85, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "link", Label: "连接", Text: "蓝牙", Severity: core.SeverityOK},
		},
	})
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	for _, want := range []string{"蓝牙", "85", "AirPods Pro"} {
		if !tt.HasText(want) {
			t.Errorf("connected bluetooth card missing %q: %v", want, tt.Texts())
		}
	}
}

// TestProcessRowsFillAvailableHeight checks that the process list expands to
// fill the remaining viewport height instead of leaving a dead gap at the foot.
func TestProcessRowsFillAvailableHeight(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	snap.Processes = make([]core.Process, 12)
	for i := range snap.Processes {
		snap.Processes[i] = core.Process{
			Name: fmt.Sprintf("proc-%02d", i+1),
			Mem:  float64(12-i) * 100 * 1024 * 1024,
			CPU:  float64(12 - i),
		}
	}
	h.Inject("system", snap)
	// Add a 3rd battery device (bluetooth) so the unified power card expands to
	// 2 rows at 440×740 DIP and the process table adapts cleanly below it.
	h.Inject("bluetooth", core.Snapshot{
		Status: core.StatusOK, Title: "AirPods Pro", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 85, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})

	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)
	tt := ui.NewTester(p.View, size.Width, size.Height)

	r8, ok := tt.Find("proc-08")
	if !ok {
		t.Fatalf("expected 8th process row to fill remaining height at %dx%d, got texts: %v", size.Width, size.Height, tt.Texts())
	}
	bottom := r8.Y + r8.H
	if bottom > float32(size.Height) {
		t.Errorf("8th process row overflows viewport: bottom=%.1f > height=%d", bottom, size.Height)
	}
	if gap := float32(size.Height) - bottom; gap > 36 {
		t.Errorf("excessive empty gap below last process row: %.1f DIP", gap)
	}
	if got := dashProcRows(size.Height, true, 4); got <= dashProcRows(size.Height, true, 5) {
		t.Errorf("fewer track rows should allow more process rows: 4-row=%d, 5-row=%d", got, dashProcRows(size.Height, true, 5))
	}
	if got := dashProcRows(size.Height, true, 8); got != dashProcMin {
		t.Errorf("crowded layout should clamp to dashProcMin (%d), got %d", dashProcMin, got)
	}
}

// TestUnifiedPowerCardMergesAllDevicesAndOpensDetail verifies that machine
// battery, mouse, multi-device Bluetooth peripherals, and gamepads all live in
// one card in stable order, surface low-battery alerts, fit inside 440×740
// without clipping, and drill down into the unified power detail page and back.
func TestUnifiedPowerCardMergesAllDevicesAndOpensDetail(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	for i := range snap.Readings {
		if snap.Readings[i].ID == "battery" {
			snap.Readings[i].Details = []core.Fact{
				{Label: "当前电量", Value: "100%"},
				{Label: "电池健康", Value: "78%"},
			}
		}
	}
	h.Inject("system", snap)
	h.Inject("bluetooth", core.Snapshot{
		Status: core.StatusOK, Title: "AirPods Pro", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 40, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "link", Label: "连接", Text: "蓝牙 · 2 台", Severity: core.SeverityOK},
		},
		Peripherals: []core.Peripheral{
			{Name: "AirPods Pro", Battery: 40, Link: "蓝牙耳机", Kind: "headphones"},
			{Name: "MX Master 3S", Battery: 85, Link: "蓝牙"},
		},
	})
	h.Inject("gamepad", core.Snapshot{
		Status: core.StatusError, Title: "DualSense", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 12, Unit: core.UnitPercent, Severity: core.SeverityCritical},
			{ID: "link", Label: "连接", Text: "无线", Severity: core.SeverityCritical},
		},
		Peripherals: []core.Peripheral{
			{Name: "DualSense", Battery: 12, Link: "无线"},
		},
	})

	curPlan := "balanced"
	p.OnPowerPlan = func() string { return curPlan }
	p.OnSetPowerPlan = func(plan string) error {
		curPlan = plan
		return nil
	}

	size := Fit(1706, 912, 1.5) // 440×740
	p.SetSize(size)
	tt := ui.NewTester(p.View, size.Width, size.Height)

	// Every device appears inside the single power card, with no separate cards.
	for _, absent := range []string{"查看电池详情", "查看鼠标详情", "查看蓝牙详情", "查看手柄详情"} {
		if _, found := tt.Find(absent); found {
			t.Errorf("unexpected standalone card %q when devices should be merged", absent)
		}
	}
	for _, want := range []string{"设备电量", "电池", "鼠标", "AirPods Pro", "MX Master 3S", "DualSense", "DualSense 12%"} {
		if !tt.HasText(want) {
			t.Errorf("unified power card missing %q: %v", want, tt.Texts())
		}
	}
	// Stable ordering: 电池 and 鼠标 stay on row 1; Bluetooth peripherals sit below them.
	hostRect, _ := tt.Find("电池")
	mouseRect, _ := tt.Find("鼠标")
	airpodsRect, _ := tt.Find("AirPods Pro")
	if abs(hostRect.Y-mouseRect.Y) > 1 {
		t.Errorf("电池 (y=%v) and 鼠标 (y=%v) should stay on row 1", hostRect.Y, mouseRect.Y)
	}
	if airpodsRect.Y <= mouseRect.Y {
		t.Errorf("Bluetooth AirPods Pro (y=%v) should appear below row 1 (y=%v)", airpodsRect.Y, mouseRect.Y)
	}
	// Nothing clips horizontally outside the 440 DIP viewport.
	for _, s := range tt.Texts() {
		r, _ := tt.Find(s)
		if r.X < -0.5 || r.X+r.W > float32(size.Width)+0.5 {
			t.Errorf("text %q spans %.1f..%.1f outside width %d", s, r.X, r.X+r.W, size.Width)
		}
	}

	// Click unified power card -> opens unified power detail view.
	if err := tt.Click("查看设备电量详情"); err != nil {
		t.Fatalf("cannot click unified power card: %v", err)
	}
	tt = ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"全部设备（5）", "电池", "鼠标", "AirPods Pro", "MX Master 3S", "DualSense", "电源模式", "本机电池"} {
		if !tt.HasText(want) {
			t.Errorf("power detail missing %q: %v", want, tt.Texts())
		}
	}
	// Power plan switcher works directly from the unified power detail page.
	if err := tt.Click("切换电源模式 高性能"); err != nil {
		t.Fatalf("cannot switch power plan from power detail: %v", err)
	}
	if curPlan != "high" {
		t.Fatalf("curPlan = %q, want high", curPlan)
	}

	// Drill down a second level into mouse detail, then return step-by-step.
	if err := tt.Click("查看鼠标电量详情"); err != nil {
		t.Fatalf("cannot drill down into mouse detail from power page: %v", err)
	}
	if p.DetailTarget() != "device:mouse" {
		t.Fatalf("detailTarget = %q, want device:mouse", p.DetailTarget())
	}
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("cannot click back from mouse detail: %v", err)
	}
	if p.DetailTarget() != "power" {
		t.Fatalf("first back went to %q, want power", p.DetailTarget())
	}
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("cannot click back from power detail: %v", err)
	}
	if p.DetailTarget() != "" {
		t.Fatalf("second back left detailTarget = %q, want dashboard", p.DetailTarget())
	}
}
