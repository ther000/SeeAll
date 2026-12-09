package panel

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
)

// TestOpacitySliderFadesTheWindowAsItIsDragged checks the settings page's
// transparency slider: dragging it down asks the window to fade on the way,
// and the value is written to the settings file only once the pointer is let
// go — a settings file rewritten sixty times a second is a disk problem, not a
// feature.
func TestOpacitySliderFadesTheWindowAsItIsDragged(t *testing.T) {
	h, p := fixture(t)
	if got := p.Opacity; got != 1 {
		t.Fatalf("a fresh panel is %v solid, want 1", got)
	}
	var asked []float64
	p.OnOpacity = func(v float64) { asked = append(asked, v) }
	p.SetSelected(SettingsPage)
	p.SetSize(Fit(1920, 1040, 1))
	tt := ui.NewTester(func(c *ui.Context) { p.View(c) }, DesignWidth, DesignHeight)

	slider, ok := tt.Find("面板不透明度")
	if !ok {
		t.Fatalf("the settings page has no transparency slider: %v", tt.Texts())
	}
	// Drag the knob to about half way.
	fromX := slider.X + slider.W - 6
	toX := slider.X + slider.W*0.5
	mid := slider.Y + slider.H/2
	tt.Press(fromX, mid)
	tt.Move(fromX+(toX-fromX)*0.5, mid)
	tt.Move(toX, mid)
	if len(asked) == 0 {
		t.Fatal("dragging the slider did not ask the window to fade")
	}
	if p.Opacity >= 1 || p.Opacity < app.MinPanelOpacity {
		t.Errorf("the panel is %v solid mid drag, want between %v and 1", p.Opacity, app.MinPanelOpacity)
	}
	if got := h.PanelOpacity(); got != 1 {
		t.Errorf("the settings file was written mid drag (%v), want it left alone", got)
	}
	dragged := p.Opacity

	tt.Release(toX, mid)
	if got := h.PanelOpacity(); got != dragged {
		t.Errorf("after letting go the file holds %v, want %v", got, dragged)
	}
	// The next frame shows the value it settled on.
	tt = ui.NewTester(func(c *ui.Context) { p.View(c) }, DesignWidth, DesignHeight)
	if want := fmt.Sprintf("%d%%", int(dragged*100+0.5)); !tt.HasText(want) {
		t.Errorf("the row does not say %q: %v", want, tt.Texts())
	}
}

// TestThePanelCannotGoInvisible checks the slider's floor: a panel faded to
// nothing can be neither read nor found again, since it has no window frame to
// grab. The floor holds even against a saved value from an older file.
func TestThePanelCannotGoInvisible(t *testing.T) {
	if got := app.ClampOpacityForTest(0.01); got != app.MinPanelOpacity {
		t.Errorf("a barely visible panel is clamped to %v, want %v", got, app.MinPanelOpacity)
	}
	if got := app.ClampOpacityForTest(2); got != 1 {
		t.Errorf("an over solid panel is clamped to %v, want 1", got)
	}

	h, p := fixture(t)
	slider := func(tt *ui.Tester) ui.Rect {
		r, ok := tt.Find("面板不透明度")
		if !ok {
			t.Fatalf("no slider: %v", tt.Texts())
		}
		return r
	}
	p.SetSelected(SettingsPage)
	p.SetSize(Fit(1920, 1040, 1))
	tt := ui.NewTester(func(c *ui.Context) { p.View(c) }, DesignWidth, DesignHeight)
	r := slider(tt)
	mid := r.Y + r.H/2
	// Drag past the left end of the slider.
	tt.Press(r.X+r.W-6, mid)
	tt.Move(r.X+r.W/2, mid)
	tt.Move(r.X-40, mid)
	tt.Release(r.X-40, mid)
	if p.Opacity < app.MinPanelOpacity {
		t.Errorf("the panel faded to %v, below the floor %v", p.Opacity, app.MinPanelOpacity)
	}
	if got := h.PanelOpacity(); got < app.MinPanelOpacity {
		t.Errorf("the settings file holds %v, below the floor %v", got, app.MinPanelOpacity)
	}
}

// TestOpacitySurvivesARestart checks the transparency is kept in the settings
// file: a panel that forgets how faint it was at the next launch is one the
// user has to set every time.
func TestOpacitySurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	h := app.NewHost(dir)
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()
	if got := h.PanelOpacity(); got != 1 {
		t.Fatalf("a panel that never set it is %v solid, want 1", got)
	}
	h.SetPanelOpacity(0.7)

	again := app.NewHost(dir)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	again.Stop()
	if got := again.PanelOpacity(); got != 0.7 {
		t.Errorf("after a restart the panel is %v solid, want 0.7", got)
	}

	// The panel takes the value from the host once the file is read: the
	// window follows the panel, so a panel that kept its default would open
	// solid however faint the file says it should be.
	var applied []float64
	again2 := app.NewHost(dir)
	if err := again2.Load(); err != nil {
		t.Fatal(err)
	}
	again2.Stop()
	p := New(again2)
	p.OnOpacity = func(v float64) { applied = append(applied, v) }
	p.SyncOpacity()
	if p.Opacity != 0.7 {
		t.Errorf("the panel is %v solid after reading the file, want 0.7", p.Opacity)
	}
	if len(applied) == 0 || applied[len(applied)-1] != 0.7 {
		t.Errorf("the window was told %v, want 0.7", applied)
	}

	// A file from before the slider existed has no value, and means opaque.
	h2 := app.NewHost(t.TempDir())
	if err := h2.Load(); err != nil {
		t.Fatal(err)
	}
	h2.Stop()
	if got := h2.PanelOpacity(); got != 1 {
		t.Errorf("a settings file with no opacity gives %v, want 1", got)
	}
}

// TestOpacityOnlyFadesBackgroundNotTextOrIcons checks that adjusting Opacity on
// per-pixel-alpha surfaces lowers only background/card alpha while leaving
// text, icon, and semantic foreground colors completely unchanged.
func TestOpacityOnlyFadesBackgroundNotTextOrIcons(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, acrylic := range []bool{false, true} {
			var dLow, dMid, dFull dash
			tt := ui.NewTester(func(c *ui.Context) {
				if acrylic && !c.Vibrancy() {
					return
				}
				dLow = dashForSurface(c, dark, acrylic, 0.5, app.MinPanelOpacity, true)
				dMid = dashForSurface(c, dark, acrylic, 0.5, 0.7, true)
				dFull = dashForSurface(c, dark, acrylic, 0.5, 1.0, true)
			}, 120, 80)
			tt.SetVibrancy(acrylic)

			if !dLow.transparentBg || !dMid.transparentBg {
				t.Fatalf("dark=%v acrylic=%v: translucent opacity did not enable transparent root", dark, acrylic)
			}
			if !(dLow.canvasTop.A < dMid.canvasTop.A && dMid.canvasTop.A < dFull.canvasTop.A) {
				t.Errorf("dark=%v acrylic=%v: canvasTop alpha did not scale monotonically with opacity: 40%%=%d 70%%=%d 100%%=%d",
					dark, acrylic, dLow.canvasTop.A, dMid.canvasTop.A, dFull.canvasTop.A)
			}
			if !(dLow.card.A < dMid.card.A && dMid.card.A < dFull.card.A) {
				t.Errorf("dark=%v acrylic=%v: card alpha did not scale monotonically with opacity: 40%%=%d 70%%=%d 100%%=%d",
					dark, acrylic, dLow.card.A, dMid.card.A, dFull.card.A)
			}
			// Foreground text, icons, and chart colors must stay 100% untouched.
			for name, pair := range map[string][2]uint8{
				"Text":      {dLow.Text.A, dFull.Text.A},
				"Accent":    {dLow.Accent.A, dFull.Accent.A},
				"Danger":    {dLow.Danger.A, dFull.Danger.A},
				"Warning":   {dLow.Warning.A, dFull.Warning.A},
				"Success":   {dLow.Success.A, dFull.Success.A},
				"mint":      {dLow.mint.A, dFull.mint.A},
				"waveCol":   {dLow.waveCol.A, dFull.waveCol.A},
				"secondary": {dLow.secondary.A, dFull.secondary.A},
				"muted":     {dLow.muted.A, dFull.muted.A},
			} {
				if pair[0] != pair[1] {
					t.Errorf("dark=%v acrylic=%v: foreground %s alpha changed from %d to %d at 40%% opacity",
						dark, acrylic, name, pair[1], pair[0])
				}
			}
			if dLow.Text.A != 255 || dLow.Accent.A != 255 {
				t.Errorf("dark=%v acrylic=%v: primary text/accent alpha = (%d, %d), want (255, 255)",
					dark, acrylic, dLow.Text.A, dLow.Accent.A)
			}
		}
	}
}

// TestRenderedPixelsKeepTextAndIconsOpaqueOnTranslucentBackground renders the
// actual panel bitmap at 50% opacity and verifies pixel-by-pixel that the
// backdrop pixels are ~50% alpha while text pixels stay at 255 alpha.
func TestRenderedPixelsKeepTextAndIconsOpaqueOnTranslucentBackground(t *testing.T) {
	h, p := dashFixture(t)
	h.SetAppearance("dark")
	p.Acrylic = false
	p.PerPixelAlpha = true
	p.Opacity = 0.5
	size := Fit(1706, 912, 1.5)
	p.SetSize(size)

	tt := ui.NewTester(p.View, size.Width, size.Height)
	tempRect, ok := tt.Find("18°")
	if !ok {
		t.Fatalf("missing temperature text in dashboard")
	}

	img := ui.Render(p.View, size.Width, size.Height, 1)

	// Sample open background pixel in the header gap between weather and toolbar.
	bgX := int(tempRect.X + tempRect.W + 90)
	bgY := int(tempRect.Y + 4)
	_, _, _, bgA16 := img.At(bgX, bgY).RGBA()
	bgA := uint8(bgA16 >> 8)
	if bgA < 110 || bgA > 145 {
		t.Errorf("background pixel at (%d,%d) alpha = %d, want ~128 for 50%% opacity", bgX, bgY, bgA)
	}

	// Sample max pixel alpha inside the large temperature glyph box: solid
	// strokes must stay fully opaque (255) despite the 50% translucent backdrop.
	maxTextA := uint8(0)
	x0, y0 := max(int(tempRect.X), 0), max(int(tempRect.Y), 0)
	x1, y1 := min(int(tempRect.X+tempRect.W), size.Width-1), min(int(tempRect.Y+tempRect.H), size.Height-1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			_, _, _, a16 := img.At(x, y).RGBA()
			if a := uint8(a16 >> 8); a > maxTextA {
				maxTextA = a
			}
		}
	}
	if maxTextA < 250 {
		t.Errorf("text pixel max alpha inside %q = %d, want >=250 (text faded with background)", "18°", maxTextA)
	}

	// Sample max pixel alpha inside the settings gear icon button: icon strokes
	// use secondary foreground (~0.80 alpha over 0.50 backdrop -> ~0.90 / ~230),
	// well above a whole-window 50% alpha ceiling (~128).
	gearRect, ok := tt.Find("打开设置")
	if !ok {
		t.Fatalf("missing settings icon button in dashboard")
	}
	maxIconA := uint8(0)
	ix0, iy0 := max(int(gearRect.X), 0), max(int(gearRect.Y), 0)
	ix1, iy1 := min(int(gearRect.X+gearRect.W), size.Width-1), min(int(gearRect.Y+gearRect.H), size.Height-1)
	for y := iy0; y <= iy1; y++ {
		for x := ix0; x <= ix1; x++ {
			_, _, _, a16 := img.At(x, y).RGBA()
			if a := uint8(a16 >> 8); a > maxIconA {
				maxIconA = a
			}
		}
	}
	if maxIconA < 200 {
		t.Errorf("icon pixel max alpha inside settings button = %d, want >=200 (icon faded with background)", maxIconA)
	}
}
