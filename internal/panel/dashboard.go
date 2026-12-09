package panel

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

// The dashboard follows a translucent Win11 Acrylic + dual-column waveform
// language:
//
//   1. Quiet ambient header: weather + compact health score + borderless
//      toolbar actions + a hairline-separated hardware spec strip.
//   2. Unified 2-column metric tracks: dynamic metrics (CPU, GPU, Memory,
//      Network, Thermal) render honest-scale 60-bar waveforms; steady metrics
//      (Disk, Battery, Mouse/Bluetooth) render quiet 25%-ticked meters; badges
//      and key sub-details sit cleanly on the second line below each track.
//   3. Top 6 processes table anchored at the foot with sortable columns and
//      subtle usage bars.
//
// Everything fits cleanly inside one 440×740 DIP viewport at 150% scaling with
// breathing room for optional peripherals.
const (
	dashGutter = Gutter
	dashGap    = 10
	dashBottom = 14

	dashTrackH   = 76
	dashCardPad  = 14
	dashCardPadY = 10
	dashCardR    = cardRadius
	dashChartH   = 26

	dashProcMin   = 5
	dashProcMax   = 12
	dashProcRowH  = 23
	dashProcPad   = 8

	dashValueSize  = 20
	dashUnitSize   = 11
	dashBadgeSize  = 10.5
	dashLabelSize  = 12.5
	dashDetailSZ   = 10.5
	dashProcSize   = 12
	dashScoreSize  = 42
	dashNoteSize   = 12.5
	dashActionSize = 14.5
)

const (
	dashPinButtonWidth        = 400
	dashPhoneAudioButtonWidth = 340
	dashAwakeButtonWidth      = 300
)

var dashTrackOrder = []string{"cpu", "gpu", "mem", "net", "temp", "disk"}
var dashFolded = map[string]bool{"vram": true, "uptime": true, "battery": true}

// dash holds the active light or dark glass-and-waveform tokens.
type dash struct {
	*ui.Theme

	vibrancy             bool
	transparentBg        bool
	canvasTop, canvasBot ui.Color
	glassBorder          ui.Color
	card, cardHover      ui.Color
	cardBorder           ui.Color
	well, wellHover      ui.Color
	pill, pillHover      ui.Color
	hairline             ui.Color
	shadow               ui.Color
	thumbBg, thumbShadow ui.Color
	rowHover             ui.Color
	badgeText, pillText  ui.Color
	secondary, muted     ui.Color
	// Semantic & waveform tokens.
	mint, mintText          ui.Color
	teal, amber, gold, blue ui.Color
	track                   ui.Color
	waveCol, wavePeak       ui.Color
	waveBase, waveMid       ui.Color
	meterFill, tickCut      ui.Color
	procBar                 ui.Color
}

// effectiveDark resolves whether the panel currently renders in dark mode:
// explicit user override ("light"/"dark") wins; "auto" follows Windows.
func (a *App) effectiveDark(c *ui.Context) bool {
	if a.Host != nil {
		switch a.Host.Appearance() {
		case app.AppearanceLight:
			return false
		case app.AppearanceDark:
			return true
		}
	}
	if a.SystemDark != nil {
		return a.SystemDark()
	}
	return c.Theme().Dark
}

func dashFor(c *ui.Context) dash {
	return dashForMode(c, c.Theme().Dark)
}

func dashForMode(c *ui.Context, dark bool) dash {
	return dashForBackdrop(c, dark, true, app.DefaultAcrylicStrength)
}

// dashForBackdrop installs the active light or dark glass theme onto the MyGo
// UI context at full background opacity.
func dashForBackdrop(c *ui.Context, dark, acrylic bool, strength float64) dash {
	return dashForSurface(c, dark, acrylic, strength, 1, false)
}

// dashForSurface installs the active light or dark glass theme onto the MyGo
// UI context. When Windows 11 Acrylic vibrancy is active and enabled, surfaces
// turn translucent with tint density scaled by strength and opacity; when
// per-pixel window compositing is available without Acrylic, opacity fades
// only background and card surfaces while foreground text, icons, and charts
// stay 100% opaque.
func dashForSurface(c *ui.Context, dark, acrylic bool, strength, opacity float64, perPixel bool) dash {
	vib := c.Vibrancy() && acrylic
	s := float32(clamp01(strength))
	op := float32(clamp01(opacity))
	if op <= 0 {
		op = 1
	}
	transparentBg := vib || (perPixel && op < 0.999)
	// Map Opacity [MinPanelOpacity, 1] onto a wider tint multiplier when
	// Acrylic is on so dragging the opacity slider visibly clears the tint
	// layer without dimming foreground text or icons.
	acrylicScale := float32(1)
	if op < 0.999 {
		t := clamp01((float64(op) - app.MinPanelOpacity) / (1 - app.MinPanelOpacity))
		acrylicScale = float32(0.06 + 0.94*t)
	}

	base := *c.Theme()
	base.Dark = dark
	base.Radius = controlRadius
	base.Spacing = 4
	base.ScrollbarWidth = 5

	if dark {
		base.Background = ui.Hex("#182030")
		base.Surface = ui.RGBA(255, 255, 255, 0.09)
		base.SurfaceHover = ui.RGBA(255, 255, 255, 0.14)
		base.SurfacePressed = ui.RGBA(255, 255, 255, 0.18)
		base.Border = ui.RGBA(255, 255, 255, 0.12)
		base.Text = ui.Hex("#f7f9fc")
		base.TextMuted = ui.RGBA(220, 232, 250, 0.62)
		base.Accent = ui.Hex("#82c8ff")
		base.AccentHover = ui.Hex("#a3d8ff")
		base.AccentPressed = ui.Hex("#5eb3f7")
		base.AccentText = ui.Hex("#0d1522")
		base.Danger = ui.Hex("#ff5c5c")
		base.Warning = ui.Hex("#ffb429")
		base.Success = ui.Hex("#38e2ac")
		base.Selection = ui.RGBA(130, 200, 255, 0.28)
		base.Focus = ui.Hex("#82c8ff")
		base.Inverse = ui.Hex("#2e394d")
		base.InverseText = ui.Hex("#f7f9fc")
		base.Scrollbar = ui.RGBA(255, 255, 255, 0.24)
		c.SetTheme(&base)

		cTop, cBot := ui.Hex("#20293b"), ui.Hex("#141a26")
		cardBg, cardHov := ui.RGBA(255, 255, 255, 0.075), ui.RGBA(255, 255, 255, 0.12)
		rowHov := ui.RGBA(255, 255, 255, 0.095)
		switch {
		case vib:
			// System Acrylic supplies the blurred dark backdrop; strength scales
			// our cool slate frost from 0 (0.06/0.04, ultra clear) to 1 (0.56/0.52),
			// and opacity further scales only the background tint & card surfaces.
			cTop = ui.RGBA(54, 70, 98, (0.06+0.50*s)*acrylicScale)
			cBot = ui.RGBA(24, 34, 52, (0.04+0.48*s)*acrylicScale)
			cardBg = ui.RGBA(255, 255, 255, (0.055+0.03*s)*acrylicScale)
			cardHov = ui.RGBA(255, 255, 255, (0.10+0.03*s)*acrylicScale)
			rowHov = ui.RGBA(255, 255, 255, (0.09+0.03*s)*acrylicScale)
		case transparentBg:
			cTop = ui.RGBA(32, 41, 59, op)
			cBot = ui.RGBA(20, 26, 38, op)
			cardBg = ui.RGBA(255, 255, 255, 0.04+0.035*op)
			cardHov = ui.RGBA(255, 255, 255, 0.08+0.04*op)
			rowHov = ui.RGBA(255, 255, 255, 0.065+0.03*op)
		}

		return dash{
			Theme:         &base,
			vibrancy:      vib,
			transparentBg: transparentBg,
			canvasTop:     cTop,
			canvasBot:     cBot,
			glassBorder:   ui.RGBA(255, 255, 255, 0.18),
			card:          cardBg,
			cardHover:     cardHov,
			cardBorder:    ui.RGBA(255, 255, 255, 0.11),
			well:          ui.RGBA(255, 255, 255, 0.06),
			wellHover:     ui.RGBA(255, 255, 255, 0.12),
			pill:          ui.RGBA(255, 255, 255, 0.10),
			pillHover:     ui.RGBA(255, 255, 255, 0.16),
			hairline:      ui.RGBA(255, 255, 255, 0.10),
			shadow:        ui.RGBA(0, 0, 0, 0.22),
			thumbBg:       ui.Hex("#39465e"),
			thumbShadow:   ui.RGBA(0, 0, 0, 0.30),
			rowHover:      rowHov,
			badgeText:     ui.RGBA(220, 232, 250, 0.62),
			pillText:      ui.RGBA(240, 245, 255, 0.78),
			secondary:     ui.RGBA(240, 245, 255, 0.80),
			muted:         ui.RGBA(220, 232, 250, 0.62),
			mint:          ui.Hex("#38e2ac"),
			mintText:      ui.Hex("#38e2ac"),
			teal:          ui.Hex("#82c8ff"),
			amber:         ui.Hex("#ffb429"),
			gold:          ui.Hex("#ffd166"),
			blue:          ui.Hex("#82c8ff"),
			track:         ui.RGBA(255, 255, 255, 0.15),
			waveCol:       ui.Hex("#82c8ff"),
			wavePeak:      ui.Hex("#d6eeff"),
			waveBase:      ui.RGBA(166, 214, 255, 0.28),
			waveMid:       ui.RGBA(255, 255, 255, 0.14),
			meterFill:     ui.Hex("#8ac8ff"),
			tickCut:       ui.RGBA(24, 30, 42, 0.74),
			procBar:       ui.RGBA(110, 192, 255, 0.17),
		}
	}

	// Light airy glass palette.
	base.Background = ui.Hex("#eef2f8")
	base.Surface = ui.RGBA(18, 21, 27, 0.055)
	base.SurfaceHover = ui.RGBA(18, 21, 27, 0.095)
	base.SurfacePressed = ui.RGBA(18, 21, 27, 0.13)
	base.Border = ui.RGBA(18, 21, 27, 0.10)
	base.Text = ui.Hex("#12151b")
	base.TextMuted = ui.RGBA(18, 21, 27, 0.56)
	base.Accent = ui.Hex("#0f6cbd")
	base.AccentHover = ui.Hex("#0c5ca3")
	base.AccentPressed = ui.Hex("#094b86")
	base.AccentText = ui.Hex("#ffffff")
	base.Danger = ui.Hex("#d13438")
	base.Warning = ui.Hex("#d97b00")
	base.Success = ui.Hex("#12a678")
	base.Selection = ui.RGBA(15, 108, 189, 0.20)
	base.Focus = ui.Hex("#0f6cbd")
	base.Inverse = ui.Hex("#12151b")
	base.InverseText = ui.Hex("#ffffff")
	base.Scrollbar = ui.RGBA(18, 21, 27, 0.22)
	c.SetTheme(&base)

	cTop, cBot := ui.Hex("#f5f7fb"), ui.Hex("#eaf0f8")
	cardBg, cardHov := ui.RGBA(255, 255, 255, 0.76), ui.RGBA(255, 255, 255, 0.92)
	rowHov := ui.RGBA(255, 255, 255, 0.72)
	switch {
	case vib:
		// Let Windows 11 native Acrylic show through; strength scales the frosted
		// white sheen from 0 (0.04/0.02, clearest glass) to 1 (0.60/0.54, thick frost),
		// and opacity further scales only the background sheen & card surfaces.
		cTop = ui.RGBA(255, 255, 255, (0.04+0.56*s)*acrylicScale)
		cBot = ui.RGBA(244, 248, 255, (0.02+0.52*s)*acrylicScale)
		cardBg = ui.RGBA(255, 255, 255, (0.22+0.36*s)*acrylicScale)
		cardHov = ui.RGBA(255, 255, 255, (0.36+0.32*s)*acrylicScale)
		rowHov = ui.RGBA(255, 255, 255, (0.30+0.26*s)*acrylicScale)
	case transparentBg:
		cTop = ui.RGBA(245, 247, 251, op)
		cBot = ui.RGBA(234, 240, 248, op)
		cardBg = ui.RGBA(255, 255, 255, 0.76*op)
		cardHov = ui.RGBA(255, 255, 255, 0.92*op)
		rowHov = ui.RGBA(255, 255, 255, 0.72*op)
	}

	return dash{
		Theme:         &base,
		vibrancy:      vib,
		transparentBg: transparentBg,
		canvasTop:     cTop,
		canvasBot:     cBot,
		glassBorder:   ui.RGBA(255, 255, 255, 0.72),
		card:          cardBg,
		cardHover:     cardHov,
		cardBorder:    ui.RGBA(18, 21, 27, 0.06),
		well:          ui.RGBA(18, 21, 27, 0.05),
		wellHover:     ui.RGBA(18, 21, 27, 0.09),
		pill:          ui.RGBA(18, 21, 27, 0.065),
		pillHover:     ui.RGBA(18, 21, 27, 0.115),
		hairline:      ui.RGBA(18, 21, 27, 0.09),
		shadow:        ui.RGBA(14, 24, 44, 0.045),
		thumbBg:       ui.Hex("#ffffff"),
		thumbShadow:   ui.RGBA(0, 0, 0, 0.11),
		rowHover:      rowHov,
		badgeText:     ui.RGBA(18, 21, 27, 0.56),
		pillText:      ui.RGBA(18, 21, 27, 0.68),
		secondary:     ui.RGBA(18, 21, 27, 0.70),
		muted:         ui.RGBA(18, 21, 27, 0.56),
		mint:          ui.Hex("#12a678"),
		mintText:      ui.Hex("#0e8761"),
		teal:          ui.Hex("#0f6cbd"),
		amber:         ui.Hex("#d97b00"),
		gold:          ui.Hex("#e09100"),
		blue:          ui.Hex("#0f6cbd"),
		track:         ui.RGBA(18, 21, 27, 0.10),
		waveCol:       ui.Hex("#12151b"),
		wavePeak:      ui.Hex("#12151b"),
		waveBase:      ui.RGBA(18, 21, 27, 0.16),
		waveMid:       ui.RGBA(18, 21, 27, 0.11),
		meterFill:     ui.RGBA(18, 21, 27, 0.58),
		tickCut:       ui.RGBA(255, 255, 255, 0.80),
		procBar:       ui.RGBA(15, 108, 189, 0.095),
	}
}

func (d dash) palette() palette {
	return palette{
		Theme:      d.Theme,
		Card:       d.card,
		CardBorder: d.cardBorder,
		Well:       d.well,
		Hairline:   d.hairline,
		Shadow:     d.shadow,
		RowHover:   d.rowHover,
		OK:         d.mint,
		Warn:       d.Warning,
		Critical:   d.Danger,
		Offline:    d.muted,
		Track:      d.track,
	}
}

// dashSurface renders an airy Apple grouped card: clean surface + soft ambient
// shadow, with no hard outline clutter.
func dashSurface(c *ui.Context, d dash) ui.Element {
	el := ui.Column(c).Shrink(0).Radius(dashCardR).
		Background(d.card).
		Shadow(0, 2, 10, 0, d.shadow)
	if d.cardBorder != ui.Transparent {
		el.Border(1, d.cardBorder)
	}
	return el
}

func (a *App) dashboard(c *ui.Context) {
	d := dashForSurface(c, a.effectiveDark(c), a.Acrylic, a.AcrylicStrength, a.Opacity, a.PerPixelAlpha)
	if d.transparentBg {
		c.Root().Background(ui.Transparent)
	}
	instances := a.sorted(a.Host.Instances())
	if a.Mini {
		a.miniBar(c, d, instances)
		return
	}

	root := ui.Column(c).Fill().Gradient(d.canvasTop, d.canvasBot, 165)
	if d.transparentBg {
		root.Border(1, d.glassBorder)
	}
	root.Children(func() {
		if a.Selected() == SettingsPage {
			a.dashSettingsHeader(c, d)
			a.dashPage(c, func() {
				a.settings(c, d.palette(), instances)
			})
			return
		}
		if len(instances) == 0 {
			a.dashHeader(c, d, core.Snapshot{}, nil)
			a.dashPage(c, func() { a.emptyDetail(c, d.palette()) })
			return
		}
		machine, devices := dashSplit(instances)
		var snap core.Snapshot
		if machine != nil {
			snap = machine.Snapshot()
		}
		if a.detailTarget != "" {
			a.dashDetailView(c, d, machine, snap, devices)
			return
		}
		a.dashHeader(c, d, snap, devices)
		a.dashPage(c, func() { a.dashBody(c, d, machine, snap, devices) })
	})
}

func dashSplit(instances []*app.Instance) (machine *app.Instance, devices []*app.Instance) {
	for _, in := range instances {
		if machine == nil && !in.Manifest().Combined {
			machine = in
			continue
		}
		devices = append(devices, in)
	}
	return machine, devices
}

func (a *App) dashPage(c *ui.Context, page func()) {
	ui.Column(c).Grow(1).Shrink(1).Basis(0).Justify(ui.Start).Clip().Children(page)
}

// dashHeader renders the airy glass header: weather or large health score on
// the left, compact score + borderless icon toolbar on the right, and a
// hairline-separated hardware spec strip directly beneath.
func (a *App) dashHeader(c *ui.Context, d dash, snap core.Snapshot, devices []*app.Instance) {
	ui.Column(c).Shrink(0).Padding(12, dashGutter, 0, dashGutter).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).Shrink(1).Basis(0).Gap(9).AlignItems(ui.Center).Children(func() {
				if w := snap.Weather; w != nil {
					dashWeather(c, d, *w)
					return
				}
				dashScore(c, d, snap)
			})
			ui.Column(c).Shrink(0).AlignItems(ui.End).Gap(6).Children(func() {
				if snap.Weather != nil && snap.Health > 0 {
					dashScorePill(c, d, snap.Health, snap.HealthNote, snap.HealthDetail)
				}
				ui.Row(c).Shrink(0).Gap(3).AlignItems(ui.Center).Children(func() {
					if dashIconButton(c, d, "刷新", "刷新全部（Ctrl+R）", iconRefresh, false).Clicked() {
						a.Host.Refresh()
					}
					if phone := dashPhoneAudioInstance(devices); phone != nil && a.Size.Width >= dashPhoneAudioButtonWidth {
						on, tip := phoneAudioButtonState(phone.Snapshot())
						if dashIconButton(c, d, phoneAudioLabel, tip, iconPhoneAudio, on).Clicked() {
							a.OpenDetail("device:" + phone.ID)
						}
					}
					if a.Size.Width >= dashAwakeButtonWidth {
						on, since, until := a.awakeState()
						if dashIconButton(c, d, keepAwakeLabel, keepAwakeNote(on, since, until), iconAwake, on).Clicked() {
							a.toggleKeepAwake(c)
						}
					}
					if a.Size.Width >= dashPinButtonWidth {
						if dashIconButton(c, d, pinLabel, pinNote(a.Pinned), iconPin, a.Pinned).Clicked() {
							a.togglePin()
						}
					}
					if a.Size.Width >= dashMiniButtonWidth {
						if dashIconButton(c, d, miniLabel, "收起为迷你悬浮条（Ctrl+M）", iconMini, false).Clicked() {
							a.SetMini(true)
						}
					}
					if dashIconButton(c, d, "打开设置", "设置", iconGear, false).Clicked() {
						a.SetSelected(SettingsPage)
					}
				})
			})
		})
		if len(snap.Facts) > 0 {
			caps := factCaps(c, a.Size.Width, snap.Facts)
			row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Padding(2, 0, 7, 0).
				Label("复制配置摘要").Tooltip("点击复制本机配置摘要")
			hovered := row.Hovered()
			row.Children(func() {
				for i, f := range snap.Facts {
					if i > 0 {
						ui.Text(c, "·").FontSize(11).TextColor(d.muted.Alpha(0.55)).Padding(0, 7).NoWrap()
					}
					var cap float32
					if i < len(caps) {
						cap = caps[i]
					}
					dashFact(c, d, f.Text(), cap, hovered)
				}
			})
			if row.Clicked() && a.OnCopy != nil {
				a.OnCopy(formatFactsSummary(snap.Facts))
				c.Toast("已复制配置摘要")
			}
		}
		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
	})
}

func dashWeather(c *ui.Context, d dash, w core.Weather) {
	ui.Icon(c, weatherIcon(w.Kind)).FontSize(22).TextColor(dashSkyColor(d, w.Kind))
	ui.Text(c, fmt.Sprintf("%.0f°", w.TempC)).FontSize(dashScoreSize).FontWeight(400).
		LetterSpacing(-1.2).FontFeatures("tnum").
		TextColor(d.Text).NoWrap().Tooltip(weatherTooltip(w))

	if w.Text == "" && w.Place == "" {
		return
	}
	ui.Column(c).Shrink(1).Gap(1).Children(func() {
		if w.Text != "" {
			ui.Text(c, w.Text).FontSize(12.5).FontWeight(600).TextColor(d.Text).MaxLines(1)
		}
		if w.Place != "" {
			ui.Text(c, w.Place).FontSize(11.5).TextColor(d.secondary).MaxLines(1)
		}
	})
}

func weatherTooltip(w core.Weather) string {
	var parts []string
	if w.HasRange {
		parts = append(parts, fmt.Sprintf("今日 %.0f°–%.0f°", w.LowC, w.HighC))
	}
	if w.HasFeelsLike {
		parts = append(parts, fmt.Sprintf("体感 %.0f°", w.FeelsLikeC))
	}
	if w.HasHumidity {
		parts = append(parts, fmt.Sprintf("湿度 %d%%", w.Humidity))
	}
	if !w.At.IsZero() {
		parts = append(parts, fmt.Sprintf("天气 %s 更新", w.At.Format("15:04")))
	}
	return strings.Join(parts, " · ")
}

func dashSkyColor(d dash, kind string) ui.Color {
	switch kind {
	case "sun", "partly":
		return d.gold
	case "rain", "snow":
		return d.blue
	case "thunder":
		return d.amber
	}
	return d.muted
}

func dashScoreColor(d dash, health int) ui.Color {
	switch {
	case health < 60:
		return d.Danger
	case health < 75:
		return d.Warning
	default:
		return d.mint
	}
}

func dashScoreTextColor(d dash, health int) ui.Color {
	switch {
	case health < 60:
		return d.Danger
	case health < 75:
		return d.Warning
	default:
		if d.mintText != ui.Transparent {
			return d.mintText
		}
		return d.mint
	}
}

func dashScorePill(c *ui.Context, d dash, health int, note, detail string) {
	text := fmt.Sprintf("%d", health)
	if note != "" {
		text += " " + note
	}
	dotCol := dashScoreColor(d, health)
	pill := ui.Row(c).Shrink(0).Gap(5).AlignItems(ui.Center)
	if detail != "" {
		pill.Tooltip(detail)
	}
	pill.Children(func() {
		ui.Box(c).Shrink(0).Size(6, 6).Radius(3).Background(dotCol)
		ui.Text(c, text).FontSize(12.5).FontWeight(600).
			FontFeatures("tnum").TextColor(d.Text).MaxLines(1)
	})
}

func dashScore(c *ui.Context, d dash, snap core.Snapshot) {
	if snap.Health > 0 {
		ui.Box(c).Shrink(0).Size(8, 8).Radius(4).Background(dashScoreColor(d, snap.Health))
		num := ui.Text(c, fmt.Sprintf("%d", snap.Health)).FontSize(40).FontWeight(400).
			LetterSpacing(-1.2).FontFeatures("tnum").TextColor(d.Text).NoWrap()
		if snap.HealthDetail != "" {
			num.Tooltip(snap.HealthDetail)
		}
		if note := snap.HealthNote; note != "" {
			ui.Text(c, note).FontSize(dashNoteSize).FontWeight(600).TextColor(d.secondary).NoWrap()
		}
		return
	}
	ui.Column(c).Grow(1).Gap(1).Children(func() {
		title := snap.Title
		if title == "" {
			title = "SeeAll"
		}
		ui.Text(c, title).FontSize(20).FontWeight(600).TextColor(d.Text).MaxLines(1)
		if snap.Subtitle != "" {
			ui.Text(c, snap.Subtitle).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1)
		}
	})
}

// dashNavHeader renders the clean macOS-style navigation bar for Settings and
// all Detail drill-down screens: borderless soft back button, crisp title,
// optional right metadata, and a whisper hairline divider.
func (a *App) dashNavHeader(c *ui.Context, d dash, icon *ui.SVG, accent ui.Color, title, badge string, sev core.Severity, onBack func()) {
	ui.Column(c).Shrink(0).Children(func() {
		ui.Row(c).Shrink(0).Padding(10, dashGutter, 10, dashGutter).Gap(8).AlignItems(ui.Center).Children(func() {
			if dashBackButton(c, d).Clicked() {
				onBack()
			}
			if icon != nil {
				iconTint := d.muted
				if sev == core.SeverityCritical || sev == core.SeverityWarn {
					iconTint = accent
				}
				ui.Icon(c, icon).FontSize(15).TextColor(iconTint)
			}
			ui.Text(c, title).FontSize(16.5).FontWeight(700).LetterSpacing(-0.2).
				TextColor(d.Text).Grow(1).MaxLines(1)
			if badge != "" {
				dashBadge(c, d, badge, float32(a.Size.Width), sev)
			}
		})
		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
	})
}

func dashBackButton(c *ui.Context, d dash) ui.Element {
	btn := ui.ButtonBase(c).Label("返回").Description("返回面板").Tooltip("返回").
		Size(28, 28).Radius(14).Center()
	tint := d.secondary
	if btn.Hovered() {
		btn.Background(d.pill)
		tint = d.Text
	}
	btn.Children(func() {
		ui.Icon(c, iconBack).FontSize(15).TextColor(tint)
	})
	return btn
}

func (a *App) dashSettingsHeader(c *ui.Context, d dash) {
	a.dashNavHeader(c, d, nil, d.Accent, "设置", "", core.SeverityNone, a.dashBack)
}

func (a *App) dashBack() {
	target := a.Host.LastInstance()
	if a.Host.Instance(target) == nil {
		target = ""
		if instances := a.sorted(a.Host.Instances()); len(instances) > 0 {
			target = instances[0].ID
		}
	}
	if target == "" {
		return
	}
	a.SetSelected(target)
}

// dashIconButton is an airy borderless icon control with a crisp 26×26 hit
// target. Hover reveals a light glass tile; active toggles illuminate cleanly.
func dashIconButton(c *ui.Context, d dash, label, tooltip string, icon *ui.SVG, on bool) ui.Element {
	button := ui.ButtonBase(c).Label(label).Description(tooltip).Tooltip(tooltip).
		Size(26, 26).Radius(7).Center()
	tint := d.secondary
	activeAlpha := float32(0.15)
	if d.Dark {
		activeAlpha = 0.24
	}
	switch {
	case on && button.Hovered():
		button.Background(d.Accent.Alpha(activeAlpha + 0.08))
		tint = d.Accent
	case on:
		button.Background(d.Accent.Alpha(activeAlpha))
		tint = d.Accent
	case button.Hovered():
		button.Background(d.rowHover)
		tint = d.Text
	}
	button.Children(func() {
		ui.Icon(c, icon).FontSize(dashActionSize).TextColor(tint)
	})
	return button
}

const (
	phoneAudioLabel = "手机音频"
	keepAwakeLabel  = "保持屏幕常亮"
	pinLabel        = "固定面板"
)

func dashPhoneAudioInstance(devices []*app.Instance) *app.Instance {
	for _, in := range devices {
		if in.PluginID != "phoneaudio" {
			continue
		}
		if in.Manifest().HideWhenOffline && len(in.Snapshot().Readings) == 0 {
			return nil
		}
		return in
	}
	return nil
}

func phoneAudioButtonState(snap core.Snapshot) (active bool, tooltip string) {
	primary, _ := snap.Lead()
	var activeDev, connectingDev *core.AudioDevice
	for i := range snap.AudioDevices {
		if snap.AudioDevices[i].Connected {
			activeDev = &snap.AudioDevices[i]
			break
		}
		if snap.AudioDevices[i].Connecting && connectingDev == nil {
			connectingDev = &snap.AudioDevices[i]
		}
	}

	switch {
	case activeDev != nil || primary.Severity == core.SeverityOK:
		name := snap.Title
		if activeDev != nil && activeDev.Name != "" {
			name = activeDev.Name
		} else if name == "" {
			name = primary.Detail
		}
		if name != "" {
			return true, fmt.Sprintf("手机音频：播放中（%s）\n点击管理或断开连接", name)
		}
		return true, "手机音频：播放中\n点击管理或断开连接"
	case connectingDev != nil || primary.Severity == core.SeverityInfo:
		name := snap.Title
		if connectingDev != nil && connectingDev.Name != "" {
			name = connectingDev.Name
		} else if name == "" {
			name = primary.Detail
		}
		if name != "" {
			return true, fmt.Sprintf("手机音频：正在连接 %s\n点击查看详情", name)
		}
		return true, "手机音频：连接中\n点击查看详情"
	case snap.Status == core.StatusError || primary.Severity == core.SeverityWarn:
		if snap.Err != "" {
			return false, fmt.Sprintf("手机音频：不可用（%s）\n点击查看详情", snap.Err)
		}
		return false, "手机音频：不可用\n点击查看详情"
	case len(snap.AudioDevices) == 0 && primary.Text == "未配对":
		return false, "手机音频：未发现已配对手机\n点击前往配对"
	default:
		if tip := strings.TrimSpace(primary.Tooltip); tip != "" {
			return false, "手机音频：就绪\n" + tip + "\n点击选择设备播放"
		}
		name := primary.Detail
		if len(snap.AudioDevices) > 0 && snap.AudioDevices[0].Name != "" {
			name = snap.AudioDevices[0].Name
		} else if name == "" {
			name = snap.Title
		}
		if name != "" {
			return false, fmt.Sprintf("手机音频：就绪（%s）\n点击选择设备播放", name)
		}
		return false, "手机音频：就绪\n点击选择设备播放"
	}
}

func pinNote(pinned bool) string {
	if pinned {
		return "已固定在屏幕角落（Ctrl+P 取消固定）"
	}
	return "固定面板，切到其他窗口时不自动收起（Ctrl+P）"
}

func (a *App) awakeState() (on bool, since, until time.Time) {
	if a.KeepAwakeInfo != nil {
		return a.KeepAwakeInfo()
	}
	return a.KeepAwake, time.Time{}, time.Time{}
}

func keepAwakeNote(on bool, since, until time.Time) string {
	if !on {
		return "让屏幕常亮、电脑不进入睡眠（托盘菜单可设定时）"
	}
	now := time.Now()
	if !until.IsZero() {
		rem := until.Sub(now)
		if rem < time.Minute {
			return "屏幕常亮中（剩余不足 1 分钟），点一下交还给系统"
		}
		return fmt.Sprintf("屏幕常亮中（剩余 %s），点一下交还给系统", core.FormatSpan(rem))
	}
	if !since.IsZero() {
		elapsed := now.Sub(since)
		if elapsed >= time.Minute {
			return fmt.Sprintf("屏幕常亮中（已持续 %s），点一下交还给系统", core.FormatSpan(elapsed))
		}
	}
	return "屏幕常亮、电脑不睡，点一下交还给系统"
}

func formatFactsSummary(facts []core.Fact) string {
	parts := make([]string, 0, len(facts))
	for _, f := range facts {
		if t := strings.TrimSpace(f.Text()); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " · ")
}

func diskDriveRoot(badge string) string {
	s := strings.TrimSpace(badge)
	if len(s) >= 2 && s[1] == ':' && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) {
		return strings.ToUpper(s[:2]) + `\`
	}
	return ""
}

func (a *App) toggleKeepAwake(c *ui.Context) {
	on := !a.KeepAwake
	if err := a.OnKeepAwake(on); err != nil {
		c.Toast("改不了屏幕常亮：" + err.Error())
		return
	}
	a.KeepAwake = on
}

const (
	dashFactGap  = 16
	dashFactPadX = 0
)

func factCaps(c *ui.Context, width int, facts []core.Fact) []float32 {
	if len(facts) < 2 {
		return nil
	}
	room := float32(width-2*dashGutter) - float32(len(facts)-1)*dashFactGap
	need := make([]float32, len(facts))
	total := float32(0)
	for i, f := range facts {
		w, _ := c.MeasureText(0, ui.Span{Text: f.Text(), Size: 11})
		need[i] = w + 2*dashFactPadX
		total += need[i]
	}
	if total <= room {
		return nil
	}
	caps := make([]float32, len(facts))
	fixed := make([]bool, len(facts))
	for left, count := room, len(facts); count > 0; {
		share := left / float32(count)
		grew := false
		for i := range need {
			if !fixed[i] && need[i] <= share {
				fixed[i], grew = true, true
				left -= need[i]
				count--
			}
		}
		if grew {
			continue
		}
		for i := range need {
			if !fixed[i] {
				caps[i] = share
			}
		}
		break
	}
	return caps
}

func dashFact(c *ui.Context, d dash, text string, cap float32, hovered bool) ui.Element {
	fg := d.secondary
	if hovered {
		fg = d.Text
	}
	lbl := ui.Text(c, text).FontSize(11).TextColor(fg).MaxLines(1)
	if cap > 0 {
		lbl.MaxWidth(cap)
	}
	return lbl
}

// dashBody composes the dashboard into clean glass sections: the unified
// 2-column core tracks, the merged device power card, optional service tracks,
// and the top processes list anchored at the foot.
func (a *App) dashBody(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	coreItems := dashCoreTrackItems(snap)
	powerEntries := collectPowerEntries(snap, devices)
	extraItems := dashExtraTrackItems(devices)

	coreRows := (len(coreItems) + 1) / 2
	extraRows := (len(extraItems) + 1) / 2
	powerH := dashPowerCardHeight(len(powerEntries))

	extraH := 0
	if powerH > 0 {
		extraH += powerH
		if coreRows > 0 {
			extraH += dashGap
		}
	}
	if extraRows > 0 && (coreRows > 0 || powerH > 0) {
		extraH += dashGap
	}
	procLimit := dashProcRowsFor(a.Size.Height, len(snap.Facts) > 0, coreRows+extraRows, extraH)
	fullW := float32(a.Size.Width - 2*dashGutter)

	ui.Scroll(c).Fill().Padding(4, dashGutter, dashBottom, dashGutter).Gap(10).Children(func() {
		if len(coreItems) > 0 {
			a.dashBentoItems(c, d, machine, snap, coreItems)
		}
		if len(powerEntries) > 0 {
			a.dashPowerCard(c, d, powerEntries, fullW)
		}
		if len(extraItems) > 0 {
			a.dashBentoItems(c, d, machine, snap, extraItems)
		}
		if len(snap.Processes) > 0 {
			a.dashProcesses(c, d, snap.Processes, procLimit)
		}
	})
}

// dashProcRows computes how many process rows fit cleanly in the remaining
// viewport height below the header and metric tracks without leaving an empty
// gap at the bottom or overflowing the viewport.
func dashProcRows(viewH int, hasFacts bool, trackRows int) int {
	return dashProcRowsFor(viewH, hasFacts, trackRows, 0)
}

func dashProcRowsFor(viewH int, hasFacts bool, trackRows, extraH int) int {
	headerH := 74
	if hasFacts {
		headerH = 104
	}
	used := headerH + trackRows*dashTrackH + extraH + 4 + dashGap + dashBottom + 29
	avail := viewH - used
	const rowStep = dashProcRowH + 2
	rows := (avail + 2) / rowStep
	if rows < dashProcMin {
		return dashProcMin
	}
	if rows > dashProcMax {
		return dashProcMax
	}
	return rows
}

type dashItem struct {
	reading core.Reading
	device  *app.Instance
}

func (a *App) dashBentoItems(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, items []dashItem) {
	if len(items) == 0 {
		return
	}
	fullW := float32(a.Size.Width - 2*dashGutter)
	halfW := (fullW - dashGap) / 2

	ui.Column(c).Shrink(0).Children(func() {
		for i := 0; i < len(items); i += 2 {
			row := items[i:min(i+2, len(items))]
			ui.Row(c).Shrink(0).Gap(dashGap).AlignItems(ui.Stretch).Children(func() {
				if len(row) == 1 {
					a.dashTrackItem(c, d, machine, snap, row[0], fullW)
					return
				}
				a.dashTrackItem(c, d, machine, snap, row[0], halfW)
				a.dashTrackItem(c, d, machine, snap, row[1], halfW)
			})
		}
	})
}

func dashCoreTrackItems(snap core.Snapshot) []dashItem {
	var out []dashItem
	used := map[string]bool{}
	for _, id := range dashTrackOrder {
		if r, ok := snap.Reading(id); ok {
			out = append(out, dashItem{reading: r})
			used[id] = true
		}
	}
	for _, r := range snap.Readings {
		if used[r.ID] || dashFolded[r.ID] {
			continue
		}
		out = append(out, dashItem{reading: r})
	}
	return out
}

func dashExtraTrackItems(devices []*app.Instance) []dashItem {
	var out []dashItem
	for _, in := range devices {
		if in.PluginID == "phoneaudio" || isPowerPlugin(in.PluginID) {
			continue
		}
		if in.Manifest().HideWhenOffline && len(in.Snapshot().Readings) == 0 {
			continue
		}
		out = append(out, dashItem{device: in})
	}
	return out
}

func (a *App) dashTrackItem(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, it dashItem, width float32) {
	if it.device != nil {
		a.dashDeviceCell(c, d, it.device, width)
		return
	}
	a.dashTrackCell(c, d, machine, snap, it.reading, width)
}

func (a *App) dashTrackCell(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, r core.Reading, width float32) {
	color := dashColor(d, r)
	warn := r.Severity == core.SeverityWarn || r.Severity == core.SeverityCritical
	labelCol, valCol := d.Text, d.Text
	if r.Severity == core.SeverityCritical {
		labelCol, valCol = d.Danger, d.Danger
	} else if r.Severity == core.SeverityWarn {
		labelCol, valCol = d.Warning, d.Warning
	}

	cell := ui.Column(c).Shrink(0).Width(width).Height(dashTrackH).MaxHeight(dashTrackH).
		Padding(6, 6, 0, 6).Radius(8).
		Label("查看" + r.Label + "详情")
	hovered := cell.Hovered()
	if hovered {
		cell.Background(d.rowHover)
	}
	tip := r.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + r.Label + "详情"
	}
	cell.Tooltip(tip)
	innerW := max32(width-12, 16)
	cell.Children(func() {
		ui.Row(c).Shrink(0).Height(21).AlignItems(ui.Baseline).Justify(ui.SpaceBetween).Gap(4).Children(func() {
			ui.Row(c).Shrink(1).AlignItems(ui.Center).Gap(3).Children(func() {
				ui.Text(c, r.Label).FontSize(dashLabelSize).FontWeight(600).TextColor(labelCol).MaxLines(1)
				if hovered || warn {
					chevCol := d.muted
					if warn {
						chevCol = labelCol.Alpha(0.75)
					}
					if hovered {
						ui.Icon(c, iconChevron).FontSize(10).TextColor(chevCol)
					}
				}
			})
			val, unit := dashValue(r)
			dashBigPairColor(c, d, dashValueSize, val, unit, valCol)
		})
		dashChart(c, d, in, r, color, dashChartH)
		dashTrackSubRow(c, d, r.Badge, dashDetail(snap, r), innerW)
		ui.Box(c).Grow(1)
		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
	})
	if cell.Clicked() {
		a.OpenDetail("reading:" + r.ID)
	}
}

func (a *App) dashDeviceCell(c *ui.Context, d dash, in *app.Instance, width float32) {
	snap := in.Snapshot()
	primary, reported := snap.Lead()
	value, unit := "—", ""
	if reported {
		value, unit = dashValue(primary)
	}
	aside, detail := dashDeviceLines(snap, primary, reported)
	badge := dashDeviceBadge(snap)
	color := dashColor(d, primary)
	labelCol, valCol := d.Text, d.Text
	if !reported || snap.Status == core.StatusOffline {
		color = d.muted
		valCol = d.muted
	} else if primary.Severity == core.SeverityCritical {
		labelCol, valCol = d.Danger, d.Danger
	} else if primary.Severity == core.SeverityWarn {
		labelCol, valCol = d.Warning, d.Warning
	}

	cell := ui.Column(c).Shrink(0).Width(width).Height(dashTrackH).MaxHeight(dashTrackH).
		Padding(6, 6, 0, 6).Radius(8).
		Label("查看" + in.Name + "详情")
	hovered := cell.Hovered()
	if hovered {
		cell.Background(d.rowHover)
	}
	tip := primary.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + in.Name + "详情"
	}
	cell.Tooltip(tip)
	innerW := max32(width-12, 16)
	cell.Children(func() {
		isWordValue := reported && primary.Text != "" && unit == "" && !isNumericText(value)
		row := ui.Row(c).Shrink(0).Height(21).AlignItems(ui.Baseline).Justify(ui.SpaceBetween).Gap(4)
		if isWordValue {
			row.AlignItems(ui.End).Padding(0, 0, 1, 0)
		}
		row.Children(func() {
			ui.Row(c).Shrink(1).AlignItems(ui.Center).Gap(3).Children(func() {
				ui.Text(c, in.Name).FontSize(dashLabelSize).FontWeight(600).TextColor(labelCol).MaxLines(1)
				if hovered {
					ui.Icon(c, iconChevron).FontSize(10).TextColor(d.muted)
				}
			})
			if isWordValue {
				dashStatusWord(c, d, value, primary.Severity)
			} else {
				dashBigPairColor(c, d, dashValueSize, value, unit, valCol)
			}
		})
		dashChart(c, d, in, primary, color, dashChartH)
		dashDeviceSubRow(c, d, badge, aside, detail, innerW)
		ui.Box(c).Grow(1)
		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
	})
	if cell.Clicked() {
		a.OpenDetail("device:" + in.ID)
	}
}

func dashDeviceSubRow(c *ui.Context, d dash, badge, aside, detail string, innerW float32) {
	ui.Row(c).Shrink(0).Padding(3, 0, 0, 0).Gap(6).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		if badge != "" || aside != "" {
			leftMax := innerW
			if detail != "" {
				leftMax = innerW * 0.56
			}
			ui.Row(c).Shrink(1).MaxWidth(leftMax).Gap(4).AlignItems(ui.Center).Children(func() {
				if badge != "" {
					ui.Text(c, fitBadge(c, badge, leftMax)).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1)
				}
				if badge != "" && aside != "" {
					ui.Text(c, "·").FontSize(dashDetailSZ).TextColor(d.muted.Alpha(0.55)).NoWrap()
				}
				if aside != "" {
					ui.Text(c, aside).FontSize(dashDetailSZ).FontFeatures("tnum").TextColor(d.muted).MaxLines(1)
				}
			})
		}
		if detail != "" {
			rightMax := innerW
			if badge != "" || aside != "" {
				rightMax = innerW * 0.42
			}
			ui.Text(c, detail).FontSize(dashDetailSZ).TextColor(d.muted).
				MaxLines(1).MaxWidth(rightMax).TextAlign(ui.End)
		}
	})
}

func dashTrackSubRow(c *ui.Context, d dash, left, right string, innerW float32) {
	ui.Row(c).Shrink(0).Padding(3, 0, 0, 0).Gap(6).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		switch {
		case left != "" && right != "":
			leftMax := innerW * 0.46
			rightMax := innerW - leftMax - 6
			shown := fitBadge(c, left, leftMax)
			lbl := ui.Text(c, shown).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1).MaxWidth(leftMax)
			if shown != left {
				lbl.Description(left)
			}
			ui.Text(c, right).FontSize(dashDetailSZ).FontFeatures("tnum").TextColor(d.muted).
				MaxLines(1).MaxWidth(rightMax).TextAlign(ui.End)
		case left != "":
			shown := fitBadge(c, left, innerW*0.6)
			lbl := ui.Text(c, shown).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1).MaxWidth(innerW)
			if shown != left {
				lbl.Description(left)
			}
		case right != "":
			ui.Text(c, right).FontSize(dashDetailSZ).FontFeatures("tnum").TextColor(d.muted).
				MaxLines(1).MaxWidth(innerW)
		}
	})
}

// dashIconTint keeps normal metric icons calm monochrome muted ink (like Apple
// SF Symbols), letting green appear only on batteries and orange/red on alerts.
func dashIconTint(d dash, r core.Reading, color ui.Color) ui.Color {
	if r.Severity == core.SeverityCritical || r.Severity == core.SeverityWarn {
		return color
	}
	if r.ID == "battery" {
		return color
	}
	return d.muted
}

func dashDeviceBadge(snap core.Snapshot) string {
	if len(snap.Readings) == 0 || snap.Status == core.StatusOffline {
		return "未连接"
	}
	if link, ok := snap.Reading("link"); ok {
		if text := link.Format(); text != "" {
			return text
		}
	}
	if snap.Status == core.StatusOK {
		return ""
	}
	return snap.Status.String()
}

func dashDeviceLines(snap core.Snapshot, primary core.Reading, reported bool) (aside, detail string) {
	parts := make([]string, 0, len(snap.Readings)+1)
	if snap.Title != "" {
		parts = append(parts, snap.Title)
	}
	for _, r := range snap.Readings {
		if r.ID == "link" || reported && r.ID == primary.ID {
			continue
		}
		text := r.Format()
		if text == "" {
			continue
		}
		if r.Label != "" {
			text = r.Label + " " + text
		}
		if aside == "" {
			aside = text
			continue
		}
		parts = append(parts, text)
	}
	return aside, strings.Join(parts, " · ")
}

func dashStatusWord(c *ui.Context, d dash, text string, sev core.Severity) {
	var dot ui.Color
	fg := d.secondary
	showDot := false
	switch sev {
	case core.SeverityOK:
		dot, fg, showDot = d.mint, d.mintText, true
	case core.SeverityInfo:
		dot, fg, showDot = d.Accent, d.Accent, true
	case core.SeverityWarn:
		dot, fg, showDot = d.Warning, d.Warning, true
	case core.SeverityCritical:
		dot, fg, showDot = d.Danger, d.Danger, true
	case core.SeverityOffline:
		fg = d.muted
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(5).Children(func() {
		if showDot {
			ui.Box(c).Shrink(0).Size(5.5, 5.5).Radius(3).Background(dot)
		}
		ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(fg).NoWrap().MaxLines(1)
	})
}

func dashBigPairColor(c *ui.Context, d dash, size float32, value, unit string, valCol ui.Color) {
	gap := float32(1)
	if unit != "" && unit != "%" && !strings.HasPrefix(unit, "°") {
		gap = 2
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(gap).Children(func() {
		ui.Text(c, value).FontSize(size).FontWeight(400).
			LetterSpacing(-0.5).FontFeatures("tnum").
			TextColor(valCol).NoWrap().MaxLines(1)
		if unit != "" {
			ui.Text(c, unit).FontSize(dashUnitSize).FontWeight(400).TextColor(d.muted).NoWrap()
		}
	})
}

// dashBadge renders quiet right-aligned card metadata. Normal states stay clean
// borderless text (zero box clutter); warnings and critical states get a subtle
// soft semantic pill so anomalies stand out immediately.
func dashBadge(c *ui.Context, d dash, text string, cardWidth float32, severity core.Severity) ui.Element {
	padX, padY := float32(0), float32(0)
	bg, fg := ui.Transparent, d.badgeText
	switch severity {
	case core.SeverityCritical:
		padX, padY = 6, 1.5
		bg, fg = d.Danger.Alpha(0.13), d.Danger
	case core.SeverityWarn:
		padX, padY = 6, 1.5
		bg, fg = d.Warning.Alpha(0.14), d.Warning
	}
	max := float32(0)
	if cardWidth > 0 {
		if room := cardWidth*0.5 - dashCardPad; room > 0 {
			max = room
		}
	}
	badge := ui.Row(c).Shrink(0).Padding(padY, padX).Radius(7)
	if bg != ui.Transparent {
		badge.Background(bg)
	}
	shown := text
	if max > 0 {
		badge.MaxWidth(max)
		shown = fitBadge(c, text, max-2*padX)
	}
	badge.Children(func() {
		lbl := ui.Text(c, shown).FontSize(dashBadgeSize).TextColor(fg).MaxLines(1)
		if severity == core.SeverityCritical || severity == core.SeverityWarn {
			lbl.FontWeight(600)
		}
		if max > 2*padX {
			lbl.MaxWidth(max - 2*padX)
		}
		if shown != text {
			lbl.Description(text)
		}
	})
	return badge
}

func fitBadge(c *ui.Context, text string, max float32) string {
	if max <= 0 {
		return text
	}
	fits := func(s string) bool {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: dashBadgeSize})
		return w <= max
	}
	if fits(text) {
		return text
	}
	for _, r := range text {
		if r > 0x7F {
			return text
		}
	}
	words := strings.Fields(text)
	for len(words) > 1 {
		words = words[:len(words)-1]
		if candidate := strings.Join(words, " ") + "…"; fits(candidate) {
			return candidate
		}
	}
	return text
}

func procSortValue(p core.Process, mode procSortMode) float64 {
	switch mode {
	case procSortCPU:
		return p.CPU
	case procSortGPU:
		return p.GPU
	default:
		return p.Mem
	}
}

func sortProcesses(procs []core.Process, mode procSortMode) []core.Process {
	sorted := append([]core.Process(nil), procs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		switch mode {
		case procSortCPU:
			if sorted[i].CPU != sorted[j].CPU {
				return sorted[i].CPU > sorted[j].CPU
			}
			if sorted[i].Mem != sorted[j].Mem {
				return sorted[i].Mem > sorted[j].Mem
			}
		case procSortGPU:
			if sorted[i].GPU != sorted[j].GPU {
				return sorted[i].GPU > sorted[j].GPU
			}
			if sorted[i].Mem != sorted[j].Mem {
				return sorted[i].Mem > sorted[j].Mem
			}
		default:
			if sorted[i].Mem != sorted[j].Mem {
				return sorted[i].Mem > sorted[j].Mem
			}
			if sorted[i].CPU != sorted[j].CPU {
				return sorted[i].CPU > sorted[j].CPU
			}
		}
		return sorted[i].Name < sorted[j].Name
	})
	return sorted
}

// orderProcesses stabilizes process ordering when frozenNames is non-empty:
// still-running entries keep their exact frozen slots with live Mem/CPU/GPU
// values, and any newly appearing processes follow in normal sorted order.
func orderProcesses(procs []core.Process, mode procSortMode, frozenNames []string) []core.Process {
	sorted := sortProcesses(procs, mode)
	if len(frozenNames) == 0 {
		return sorted
	}
	byName := make(map[string]core.Process, len(sorted))
	for _, p := range sorted {
		byName[p.Name] = p
	}
	used := make(map[string]bool, len(frozenNames))
	out := make([]core.Process, 0, len(sorted))
	for _, name := range frozenNames {
		if p, ok := byName[name]; ok {
			out = append(out, p)
			used[name] = true
		}
	}
	for _, p := range sorted {
		if !used[p.Name] {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) stabilizedProcesses(procs []core.Process, limit int) []core.Process {
	freeze := a.procListHovered || a.confirmKill != ""
	if !freeze {
		a.frozenProcOrder = nil
	}
	ordered := orderProcesses(procs, a.procSort, a.frozenProcOrder)
	if limit > 0 && len(ordered) > limit {
		ordered = ordered[:limit]
	}
	if freeze && len(a.frozenProcOrder) == 0 && len(ordered) > 0 {
		names := make([]string, len(ordered))
		for i, p := range ordered {
			names[i] = p.Name
		}
		a.frozenProcOrder = names
	}
	return ordered
}

func (a *App) dashProcesses(c *ui.Context, d dash, procs []core.Process, limit int) {
	if a.confirmKill != "" && !a.confirmKillAt.IsZero() && time.Since(a.confirmKillAt) > 4*time.Second {
		a.confirmKill = ""
	}
	sorted := a.stabilizedProcesses(procs, limit)

	maxMetric := 0.0
	for _, p := range sorted {
		if v := procSortValue(p, a.procSort); v > maxMetric {
			maxMetric = v
		}
	}

	const (
		colMem   = 64
		colCPU   = 42
		colGPU   = 42
		colGap   = 6
		colGaps3 = 3 * colGap
	)
	room := float32(a.Size.Width - 2*dashGutter - 12)
	if room < 1 {
		room = 1
	}
	memW := min32(colMem, room*0.24)
	cpuW := min32(colCPU, room*0.16)
	gpuW := min32(colGPU, room*0.16)
	nameW := room - memW - cpuW - gpuW - colGaps3
	if nameW < 0 {
		nameW = 0
	}
	sortCol := func(text, label string, w float32, active bool) bool {
		btn := ui.ButtonBase(c).Label(label).Tooltip("点击按" + text + "排序").Width(w).Shrink(0).Justify(ui.End)
		col := d.muted
		if active {
			col = d.Accent
		} else if btn.Hovered() {
			col = d.Text
		}
		btn.Children(func() {
			txt := ui.Text(c, text).FontSize(11.5).TextColor(col).Width(w).TextAlign(ui.End).NoWrap()
			if active {
				txt.FontWeight(600)
			}
		})
		return btn.Clicked()
	}
	card := ui.Column(c).Shrink(0).Padding(2, 0, 0, 0).Gap(2)
	a.procListHovered = card.Hovered()
	card.Children(func() {
		ui.Row(c).Shrink(0).Gap(colGap).AlignItems(ui.Center).Padding(0, 6, 3, 6).Children(func() {
			ui.Row(c).Grow(1).Shrink(1).Basis(0).Gap(6).AlignItems(ui.Center).Children(func() {
				titleBtn := ui.ButtonBase(c).Label("打开任务管理器").Tooltip("点击打开任务管理器").Shrink(0)
				titleColor := d.Text
				if titleBtn.Hovered() {
					titleColor = d.Accent
				}
				titleBtn.Children(func() {
					ui.Row(c).Shrink(0).Gap(3).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "高占用进程").FontSize(12.5).FontWeight(600).TextColor(titleColor).NoWrap()
						ui.Icon(c, iconChevron).FontSize(11).TextColor(d.muted)
					})
				})
				if titleBtn.Clicked() && a.OnOpen != nil {
					if err := a.OnOpen("taskmgr.exe"); err != nil {
						c.Toast("打不开任务管理器：" + err.Error())
					}
				}
				if len(procs) > dashProcMin {
					allBtn := ui.ButtonBase(c).Label("查看全部进程").Tooltip("在面板内展开并筛选全部进程").
						Padding(2, 7).Radius(7).Background(d.pill).Shrink(0)
					allCol := d.secondary
					if allBtn.Hovered() {
						allBtn.Background(d.pillHover)
						allCol = d.Text
					}
					allBtn.Children(func() {
						ui.Text(c, "全部").FontSize(11).FontWeight(500).TextColor(allCol).NoWrap()
					})
					if allBtn.Clicked() {
						a.OpenDetail("procs")
					}
				}
			})
			if sortCol("内存", "按内存排序", memW, a.procSort == procSortMem) {
				a.procSort = procSortMem
				a.frozenProcOrder = nil
			}
			if sortCol("CPU%", "按 CPU 排序", cpuW, a.procSort == procSortCPU) {
				a.procSort = procSortCPU
				a.frozenProcOrder = nil
			}
			if sortCol("GPU%", "按 GPU 排序", gpuW, a.procSort == procSortGPU) {
				a.procSort = procSortGPU
				a.frozenProcOrder = nil
			}
		})

		actionsW := memW + cpuW + gpuW + 2*colGap
		for _, p := range sorted {
			canReveal := p.Path != "" && a.OnReveal != nil
			canKill := !core.IsProtectedProcess(p.Name) && len(p.PIDs) > 0 && a.OnKillProcess != nil
			confirming := a.confirmKill == p.Name && canKill

			frac := 0.0
			if maxMetric > 0 {
				frac = clamp01(procSortValue(p, a.procSort) / maxMetric)
			}

			row := ui.Row(c).Shrink(0).Height(dashProcRowH).Gap(colGap).AlignItems(ui.Center).
				Radius(6).Padding(0, 6)
			if tip := processTooltip(p); tip != "" {
				row.Tooltip(tip)
			}
			hovered := row.Hovered()
			if hovered || confirming {
				row.Background(d.rowHover)
			} else if frac > 0.02 {
				barFrac := float32(frac) * 0.78
				barCol := d.procBar
				row.Draw(func(pt *ui.Painter, rect ui.Rect) {
					w := rect.W * barFrac
					if w > 2 {
						pt.Fill(ui.Rect{X: rect.X, Y: rect.Y + 1, W: w, H: rect.H - 2}, barCol, 5)
					}
				})
			}
			row.Children(func() {
				if p.Count > 1 {
					nameBox := ui.RichText(c,
						ui.Span{Text: p.Name, Size: dashProcSize, Color: d.Text},
						ui.Span{Text: fmt.Sprintf(" · %d", p.Count), Size: 11, Color: d.muted},
					).MaxLines(1).Grow(1)
					if nameW > 0 {
						nameBox.MaxWidth(nameW)
					}
				} else {
					name := ui.Text(c, p.Name).FontSize(dashProcSize).TextColor(d.Text).
						MaxLines(1).Grow(1)
					if nameW > 0 {
						name.MaxWidth(nameW)
					}
				}

				switch {
				case confirming:
					ui.Row(c).Shrink(0).Width(actionsW).Gap(6).AlignItems(ui.Center).Justify(ui.End).Children(func() {
						confirmBtn := ui.ButtonBase(c).Label("确认结束 " + p.Name).
							Tooltip("再次点击以立即结束 " + p.Name).
							Padding(1, 7).Radius(6).Background(d.Danger.Alpha(0.14))
						confirmBtn.Children(func() {
							ui.Text(c, "确认结束").FontSize(11).FontWeight(600).TextColor(d.Danger).NoWrap()
						})
						if confirmBtn.Clicked() {
							a.confirmKill = ""
							if err := a.OnKillProcess(p); err != nil {
								c.Toast("结束 " + p.Name + " 失败：" + err.Error())
							} else {
								c.Toast("已结束 " + p.Name)
								a.Host.Refresh()
							}
						}
						cancelBtn := ui.ButtonBase(c).Label("取消结束 " + p.Name).
							Padding(1, 4).Radius(6)
						cancelBtn.Children(func() {
							ui.Text(c, "取消").FontSize(11).TextColor(d.muted).NoWrap()
						})
						if cancelBtn.Clicked() {
							a.confirmKill = ""
						}
					})
				case hovered && (canReveal || canKill):
					ui.Row(c).Shrink(0).Width(actionsW).Gap(6).AlignItems(ui.Center).Justify(ui.End).Children(func() {
						if canReveal {
							btn := ui.ButtonBase(c).Label("打开目录 " + p.Name).
								Tooltip("打开 " + p.Name + " 所在目录").
								Padding(2, 5).Radius(6)
							col := d.muted
							if btn.Hovered() {
								btn.Background(d.pill)
								col = d.Text
							}
							btn.Children(func() {
								ui.Icon(c, iconFolder).FontSize(12.5).TextColor(col)
							})
							if btn.Clicked() {
								a.OnReveal(p.Path)
							}
						}
						if canKill {
							btn := ui.ButtonBase(c).Label("结束进程 " + p.Name).
								Tooltip("结束 " + p.Name + "（需二次确认）").
								Padding(2, 5).Radius(6)
							col := d.muted
							if btn.Hovered() {
								btn.Background(d.Danger.Alpha(0.12))
								col = d.Danger
							}
							btn.Children(func() {
								ui.Icon(c, iconClose).FontSize(12.5).TextColor(col)
							})
							if btn.Clicked() {
								a.confirmKill = p.Name
								a.confirmKillAt = time.Now()
							}
						}
					})
				default:
					memCol, cpuCol, gpuCol := d.muted, d.muted, d.muted
					switch a.procSort {
					case procSortCPU:
						cpuCol = d.Text
					case procSortGPU:
						gpuCol = d.Text
					default:
						memCol = d.Text
					}
					ui.Text(c, core.FormatBytes(p.Mem)).FontSize(12).FontFeatures("tnum").TextColor(memCol).
						Width(memW).TextAlign(ui.End).NoWrap()
					ui.Text(c, fmt.Sprintf("%.1f", p.CPU)).FontSize(12).FontFeatures("tnum").TextColor(cpuCol).
						Width(cpuW).TextAlign(ui.End).NoWrap()
					ui.Text(c, fmt.Sprintf("%.1f", p.GPU)).FontSize(12).FontFeatures("tnum").TextColor(gpuCol).
						Width(gpuW).TextAlign(ui.End).NoWrap()
				}
			})
		}
	})
}

func processTooltip(p core.Process) string {
	var parts []string
	if p.Count > 1 {
		parts = append(parts, fmt.Sprintf("共 %d 个进程", p.Count))
	}
	if p.PID != 0 {
		parts = append(parts, fmt.Sprintf("主 PID %d", p.PID))
	}
	if p.GPU >= 0.1 {
		parts = append(parts, fmt.Sprintf("GPU %.1f%%", p.GPU))
	}
	if p.Path != "" {
		parts = append(parts, p.Path)
	}
	if core.IsProtectedProcess(p.Name) {
		parts = append(parts, "系统关键进程（受保护）")
	}
	return strings.Join(parts, "\n")
}
