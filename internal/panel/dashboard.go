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

// The dashboard follows an Apple-native airy Bento hierarchy:
//
//   1. Quiet ambient header: weather + status pill + borderless native actions
//      and a clean system spec strip.
//   2. Hero compute pair: CPU & GPU as two generous primary cards.
//   3. Unified 2×2 resources card: Memory, Disk, Network, and Thermal arranged
//      inside one clean grouped card separated by whisper hairlines.
//   4. Unified power & devices card: Battery and wireless peripherals (mouse,
//      Bluetooth, remote servers, services) grouped side by side.
//   5. Top processes inset table anchored at the foot.
//
// Everything fits cleanly inside one 440×740 DIP viewport at 150% scaling with
// generous breathing room and zero border clutter.
const (
	dashGutter = Gutter
	dashGap    = CardGap
	dashBottom = 16

	dashHeroH    = 112
	dashCellH    = 95
	dashDevCellH = 96
	dashCardPad  = 14
	dashCardPadY = 11
	dashCardR    = cardRadius
	dashChartH   = 20

	dashProcRowH = 20
	dashProcPad  = 11

	dashValueSize  = 27
	dashCellValSZ  = 22
	dashUnitSize   = 13
	dashBadgeSize  = 11.5
	dashLabelSize  = 13
	dashDetailSZ   = 11.5
	dashProcSize   = 12.5
	dashScoreSize  = 40
	dashNoteSize   = 13
	dashActionSize = 15
)

const (
	dashPinButtonWidth   = 400
	dashAwakeButtonWidth = 300
)

var dashHeroIDs = []string{"cpu", "gpu"}
var dashResourceIDs = []string{"mem", "disk", "net", "temp"}
var dashFolded = map[string]bool{"vram": true, "uptime": true, "battery": true}

// dash holds the active light or dark Apple-native surface and semantic tokens.
type dash struct {
	*ui.Theme

	canvasTop, canvasBot ui.Color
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
	// Restrained semantic colors: blue/teal carry calm telemetry, mint carries
	// healthy scores & battery, gold carries sun weather, amber/Danger carry
	// warnings and critical states.
	mint, mintText          ui.Color
	teal, amber, gold, blue ui.Color
	track                   ui.Color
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

// dashForMode installs the active light or dark Apple-native theme onto the MyGo
// UI context so native controls (Switch, Select, Slider, TextInput, Scrollbar)
// seamlessly match the panel surface.
func dashForMode(c *ui.Context, dark bool) dash {
	base := *c.Theme()
	base.Dark = dark
	base.Radius = controlRadius
	base.Spacing = 4
	base.ScrollbarWidth = 5

	if dark {
		base.Background = ui.Hex("#1c1c1e")
		base.Surface = ui.Hex("#3a3a3c")
		base.SurfaceHover = ui.Hex("#48484a")
		base.SurfacePressed = ui.Hex("#545458")
		base.Border = ui.RGBA(255, 255, 255, 0.10)
		base.Text = ui.Hex("#f5f5f7")
		base.TextMuted = ui.Hex("#98989d")
		base.Accent = ui.Hex("#0a84ff")
		base.AccentHover = ui.Hex("#409cff")
		base.AccentPressed = ui.Hex("#0071e3")
		base.AccentText = ui.Hex("#ffffff")
		base.Danger = ui.Hex("#ff453a")
		base.Warning = ui.Hex("#ff9f0a")
		base.Success = ui.Hex("#30d158")
		base.Selection = ui.RGBA(10, 132, 255, 0.30)
		base.Focus = ui.Hex("#0a84ff")
		base.Inverse = ui.Hex("#3a3a3c")
		base.InverseText = ui.Hex("#f5f5f7")
		base.Scrollbar = ui.RGBA(255, 255, 255, 0.22)
		c.SetTheme(&base)

		return dash{
			Theme:       &base,
			canvasTop:   ui.Hex("#1e1e20"),
			canvasBot:   ui.Hex("#18181a"),
			card:        ui.Hex("#2c2c2e"),
			cardHover:   ui.Hex("#343437"),
			cardBorder:  ui.RGBA(255, 255, 255, 0.06),
			well:        ui.Hex("#202022"),
			wellHover:   ui.Hex("#3a3a3c"),
			pill:        ui.RGBA(255, 255, 255, 0.075),
			pillHover:   ui.RGBA(255, 255, 255, 0.13),
			hairline:    ui.RGBA(255, 255, 255, 0.08),
			shadow:      ui.RGBA(0, 0, 0, 0.24),
			thumbBg:     ui.Hex("#3a3a3c"),
			thumbShadow: ui.RGBA(0, 0, 0, 0.28),
			rowHover:    ui.RGBA(255, 255, 255, 0.055),
			badgeText:   ui.Hex("#98989d"),
			pillText:    ui.Hex("#aeaeb2"),
			secondary:   ui.Hex("#c7c7cc"),
			muted:       ui.Hex("#98989d"),
			mint:        ui.Hex("#30d158"),
			mintText:    ui.Hex("#30d158"),
			teal:        ui.Hex("#0a84ff"),
			amber:       ui.Hex("#ff9f0a"),
			gold:        ui.Hex("#ffd60a"),
			blue:        ui.Hex("#0a84ff"),
			track:       ui.RGBA(255, 255, 255, 0.11),
		}
	}

	// Light Apple-native palette (macOS Control Center / iOS Grouped).
	base.Background = ui.Hex("#f2f2f7")
	base.Surface = ui.Hex("#f2f2f7")
	base.SurfaceHover = ui.Hex("#e5e5ea")
	base.SurfacePressed = ui.Hex("#dcdce2")
	base.Border = ui.RGBA(60, 60, 67, 0.13)
	base.Text = ui.Hex("#1c1c1e")
	base.TextMuted = ui.Hex("#6e6e73")
	base.Accent = ui.Hex("#007aff")
	base.AccentHover = ui.Hex("#0066d6")
	base.AccentPressed = ui.Hex("#0055b3")
	base.AccentText = ui.Hex("#ffffff")
	base.Danger = ui.Hex("#ff3b30")
	base.Warning = ui.Hex("#ff9500")
	base.Success = ui.Hex("#34c759")
	base.Selection = ui.RGBA(0, 122, 255, 0.20)
	base.Focus = ui.Hex("#007aff")
	base.Inverse = ui.Hex("#1c1c1e")
	base.InverseText = ui.Hex("#ffffff")
	base.Scrollbar = ui.RGBA(60, 60, 67, 0.22)
	c.SetTheme(&base)

	return dash{
		Theme:       &base,
		canvasTop:   ui.Hex("#f4f4f8"),
		canvasBot:   ui.Hex("#ededf2"),
		card:        ui.Hex("#ffffff"),
		cardHover:   ui.Hex("#f8f8fb"),
		cardBorder:  ui.Transparent,
		well:        ui.Hex("#ebebf0"),
		wellHover:   ui.Hex("#e2e2e8"),
		pill:        ui.RGBA(118, 118, 128, 0.10),
		pillHover:   ui.RGBA(118, 118, 128, 0.16),
		hairline:    ui.RGBA(60, 60, 67, 0.09),
		shadow:      ui.RGBA(0, 0, 0, 0.055),
		thumbBg:     ui.Hex("#ffffff"),
		thumbShadow: ui.RGBA(0, 0, 0, 0.11),
		rowHover:    ui.RGBA(60, 60, 67, 0.045),
		badgeText:   ui.Hex("#6e6e73"),
		pillText:    ui.Hex("#58585e"),
		secondary:   ui.Hex("#48484a"),
		muted:       ui.Hex("#6e6e73"),
		mint:        ui.Hex("#34c759"),
		mintText:    ui.Hex("#1e8e3e"),
		teal:        ui.Hex("#007aff"),
		amber:       ui.Hex("#ff9500"),
		gold:        ui.Hex("#f5a623"),
		blue:        ui.Hex("#007aff"),
		track:       ui.RGBA(118, 118, 128, 0.15),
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
	d := dashForMode(c, a.effectiveDark(c))
	instances := a.sorted(a.Host.Instances())
	if a.Mini {
		a.miniBar(c, d, instances)
		return
	}

	ui.Column(c).Fill().Gradient(d.canvasTop, d.canvasBot, 180).Children(func() {
		if a.Selected() == SettingsPage {
			a.dashSettingsHeader(c, d)
			a.dashPage(c, func() {
				a.settings(c, d.palette(), instances)
			})
			return
		}
		if len(instances) == 0 {
			a.dashHeader(c, d, core.Snapshot{})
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
		a.dashHeader(c, d, snap)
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

// dashHeader is a clean, borderless macOS header: weather/score on the left,
// subtle tonal score pill + bare SF-style action icons on the right, and soft
// borderless spec pills directly beneath.
func (a *App) dashHeader(c *ui.Context, d dash, snap core.Snapshot) {
	ui.Column(c).Shrink(0).Padding(12, dashGutter, 8, dashGutter).Gap(7).Children(func() {
		ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).Shrink(1).Basis(0).Gap(7).AlignItems(ui.Baseline).Children(func() {
				if w := snap.Weather; w != nil {
					dashWeather(c, d, *w)
					return
				}
				dashScore(c, d, snap)
			})
			if snap.Weather != nil && snap.Health > 0 {
				dashScorePill(c, d, snap.Health, snap.HealthNote, snap.HealthDetail)
			}
			ui.Row(c).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
				if dashIconButton(c, d, "刷新", "刷新全部（Ctrl+R）", iconRefresh, false).Clicked() {
					a.Host.Refresh()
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
		if len(snap.Facts) > 0 {
			caps := factCaps(c, a.Size.Width, snap.Facts)
			row := ui.Row(c).Shrink(0).Gap(dashFactGap).Label("复制配置摘要").Tooltip("点击复制本机配置摘要")
			hovered := row.Hovered()
			row.Children(func() {
				for i, f := range snap.Facts {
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
	})
}

func dashWeather(c *ui.Context, d dash, w core.Weather) {
	ui.Icon(c, weatherIcon(w.Kind)).FontSize(20).TextColor(dashSkyColor(d, w.Kind))
	ui.Text(c, fmt.Sprintf("%.0f°", w.TempC)).FontSize(dashScoreSize).FontWeight(700).
		LetterSpacing(-1.1).FontFeatures("tnum").
		TextColor(d.Text).NoWrap().Tooltip(weatherTooltip(w))

	spans := make([]ui.Span, 0, 3)
	if w.Text != "" {
		spans = append(spans, ui.Span{Text: w.Text, Size: dashNoteSize, Color: d.secondary})
	}
	if w.Place != "" {
		if len(spans) > 0 {
			spans = append(spans, ui.Span{Text: " · ", Size: dashNoteSize, Color: d.muted})
		}
		spans = append(spans, ui.Span{Text: w.Place, Size: dashNoteSize, Color: d.muted})
	}
	if len(spans) == 0 {
		return
	}
	ui.RichText(c, spans...).MaxLines(1)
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
	fg := dashScoreTextColor(d, health)
	pill := ui.Row(c).Shrink(0).Padding(4, 9).Gap(5).Radius(12).AlignItems(ui.Center).
		Background(dotCol.Alpha(0.12))
	if detail != "" {
		pill.Tooltip(detail)
	}
	pill.Children(func() {
		ui.Box(c).Shrink(0).Size(6, 6).Radius(3).Background(dotCol)
		ui.Text(c, text).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(fg).MaxLines(1)
	})
}

func dashScore(c *ui.Context, d dash, snap core.Snapshot) {
	if snap.Health > 0 {
		ui.Icon(c, iconLogo).FontSize(20).TextColor(dashScoreColor(d, snap.Health))
		num := ui.Text(c, fmt.Sprintf("%d", snap.Health)).FontSize(dashScoreSize).FontWeight(700).
			LetterSpacing(-1.1).FontFeatures("tnum").TextColor(d.Text).NoWrap()
		if snap.HealthDetail != "" {
			num.Tooltip(snap.HealthDetail)
		}
		if note := snap.HealthNote; note != "" {
			ui.Text(c, note).FontSize(dashNoteSize).TextColor(d.secondary).NoWrap()
		}
		return
	}
	ui.Column(c).Grow(1).Gap(1).Children(func() {
		title := snap.Title
		if title == "" {
			title = "SeeAll"
		}
		ui.Text(c, title).FontSize(20).FontWeight(700).TextColor(d.Text).MaxLines(1)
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

// dashIconButton is an airy borderless macOS icon control. Hover reveals a soft
// circular tint; active toggles illuminate cleanly in Apple System Blue.
func dashIconButton(c *ui.Context, d dash, label, tooltip string, icon *ui.SVG, on bool) ui.Element {
	button := ui.ButtonBase(c).Label(label).Description(tooltip).Tooltip(tooltip).
		Size(28, 28).Radius(14).Center()
	tint := d.muted
	switch {
	case on && button.Hovered():
		button.Background(d.Accent.Alpha(0.22))
		tint = d.Accent
	case on:
		button.Background(d.Accent.Alpha(0.14))
		tint = d.Accent
	case button.Hovered():
		button.Background(d.pill)
		tint = d.Text
	}
	button.Children(func() {
		ui.Icon(c, icon).FontSize(dashActionSize).TextColor(tint)
	})
	return button
}

const keepAwakeLabel = "保持屏幕常亮"
const pinLabel = "固定面板"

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
	dashFactGap  = 6
	dashFactPadX = 7
)

func factCaps(c *ui.Context, width int, facts []core.Fact) []float32 {
	if len(facts) < 2 {
		return nil
	}
	room := float32(width-2*dashGutter) - float32(len(facts)-1)*dashFactGap
	need := make([]float32, len(facts))
	total := float32(0)
	for i, f := range facts {
		w, _ := c.MeasureText(0, ui.Span{Text: f.Text(), Size: 12})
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
	bg, fg := d.pill, d.pillText
	if hovered {
		bg, fg = d.pillHover, d.Text
	}
	pill := ui.Row(c).Shrink(1).Padding(3, dashFactPadX).Radius(8).Background(bg)
	if cap > 0 {
		pill.MaxWidth(cap)
	}
	pill.Children(func() {
		lbl := ui.Text(c, text).FontSize(12).TextColor(fg).MaxLines(1)
		if cap > 2*dashFactPadX {
			lbl.MaxWidth(cap - 2*dashFactPadX)
		}
	})
	return pill
}

// dashBody composes the dashboard into four calm Apple-native modules:
// Hero Compute Pair (CPU/GPU) → Unified 2×2 Resources Card → Unified Power &
// Devices Card → Top Processes Inset Table.
func (a *App) dashBody(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	ui.Scroll(c).Fill().Padding(2, dashGutter, dashBottom, dashGutter).Gap(dashGap).Children(func() {
		a.dashBento(c, d, machine, snap, devices)
		if len(snap.Processes) > 0 {
			a.dashProcesses(c, d, snap.Processes)
		}
	})
}

type dashItem struct {
	reading core.Reading
	device  *app.Instance
}

func (a *App) dashBento(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	half := float32(a.Size.Width-2*dashGutter-dashGap) / 2
	heroes, resources, powerItems := dashGroups(snap, devices)

	// Module 1: Primary Compute Hero Pair (CPU & GPU).
	if len(heroes) > 0 {
		ui.Row(c).Shrink(0).Gap(dashGap).Children(func() {
			for _, r := range heroes {
				w := half
				if len(heroes) == 1 {
					w = float32(a.Size.Width - 2*dashGutter)
				}
				a.dashHeroCard(c, d, machine, snap, r, w)
			}
		})
	}

	// Module 2: Unified 2×2 Resources Grouped Card (Memory, Disk, Net, Temp + any extra).
	if len(resources) > 0 {
		dashSurface(c, d).Clip().Children(func() {
			for i := 0; i < len(resources); i += 2 {
				if i > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(dashCardPad).Background(d.hairline)
				}
				row := resources[i:min(i+2, len(resources))]
				ui.Row(c).Shrink(0).AlignItems(ui.Stretch).Children(func() {
					if len(row) == 1 {
						a.dashResourceCell(c, d, machine, snap, row[0], float32(a.Size.Width-2*dashGutter))
						return
					}
					a.dashResourceCell(c, d, machine, snap, row[0], half)
					ui.Column(c).Shrink(0).Width(dashGap).Center().Padding(10, 0).Children(func() {
						ui.Box(c).Width(1).FillHeight().Background(d.hairline)
					})
					a.dashResourceCell(c, d, machine, snap, row[1], half)
				})
			}
		})
	}

	// Module 3: Unified Power & Devices Card (Battery + Mouse + optional Bluetooth/Servers/Services).
	if len(powerItems) > 0 {
		dashSurface(c, d).Clip().Children(func() {
			for i := 0; i < len(powerItems); i += 2 {
				if i > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(dashCardPad).Background(d.hairline)
				}
				row := powerItems[i:min(i+2, len(powerItems))]
				ui.Row(c).Shrink(0).AlignItems(ui.Stretch).Children(func() {
					if len(row) == 1 {
						a.dashPowerCell(c, d, machine, snap, row[0], float32(a.Size.Width-2*dashGutter))
						return
					}
					a.dashPowerCell(c, d, machine, snap, row[0], half)
					ui.Column(c).Shrink(0).Width(dashGap).Center().Padding(10, 0).Children(func() {
						ui.Box(c).Width(1).FillHeight().Background(d.hairline)
					})
					a.dashPowerCell(c, d, machine, snap, row[1], half)
				})
			}
		})
	}
}

func dashGroups(snap core.Snapshot, devices []*app.Instance) (heroes, resources []core.Reading, power []dashItem) {
	used := map[string]bool{}
	for _, id := range dashHeroIDs {
		if r, ok := snap.Reading(id); ok {
			heroes = append(heroes, r)
			used[id] = true
		}
	}
	for _, id := range dashResourceIDs {
		if r, ok := snap.Reading(id); ok {
			resources = append(resources, r)
			used[id] = true
		}
	}
	for _, r := range snap.Readings {
		if used[r.ID] || dashFolded[r.ID] {
			continue
		}
		resources = append(resources, r)
	}
	if battery, ok := snap.Reading("battery"); ok {
		power = append(power, dashItem{reading: battery})
	}
	for _, in := range devices {
		if in.Manifest().HideWhenOffline && len(in.Snapshot().Readings) == 0 {
			continue
		}
		power = append(power, dashItem{device: in})
	}
	return heroes, resources, power
}

func (a *App) dashHeroCard(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, r core.Reading, width float32) {
	color := dashColor(d, r)
	iconCol := dashIconTint(d, r, color)
	card := ui.Column(c).Shrink(0).Width(width).Height(dashHeroH).MaxHeight(dashHeroH).
		Padding(dashCardPadY, dashCardPad).Gap(3).Radius(dashCardR).
		Background(d.card).Shadow(0, 2, 10, 0, d.shadow).
		Label("查看" + r.Label + "详情")
	if d.cardBorder != ui.Transparent {
		card.Border(1, d.cardBorder)
	}
	if card.Hovered() {
		card.Background(d.cardHover)
	}
	tip := r.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + r.Label + "详情"
	}
	card.Tooltip(tip)
	card.Children(func() {
		ui.Row(c).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, dashIcon(r.ID)).FontSize(13.5).TextColor(iconCol)
			ui.Text(c, r.Label).FontSize(dashLabelSize).FontWeight(600).TextColor(d.secondary).
				MaxLines(1).Grow(1)
			if r.Badge != "" {
				dashBadge(c, d, r.Badge, width, r.Severity)
			}
		})
		dashBig(c, d, dashValueSize, r)
		dashChart(c, d, in, r, color, dashChartH)
		if detail := dashDetail(snap, r); detail != "" {
			ui.Text(c, detail).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1)
		}
	})
	if card.Clicked() {
		a.OpenDetail("reading:" + r.ID)
	}
}

func (a *App) dashResourceCell(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, r core.Reading, width float32) {
	color := dashColor(d, r)
	iconCol := dashIconTint(d, r, color)
	cell := ui.Column(c).Shrink(0).Width(width).Height(dashCellH).MaxHeight(dashCellH).
		Padding(11, dashCardPad).Gap(3).
		Label("查看" + r.Label + "详情")
	if cell.Hovered() {
		cell.Background(d.rowHover)
	}
	tip := r.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + r.Label + "详情"
	}
	cell.Tooltip(tip)
	cell.Children(func() {
		ui.Row(c).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, dashIcon(r.ID)).FontSize(13).TextColor(iconCol)
			ui.Text(c, r.Label).FontSize(12.5).FontWeight(600).TextColor(d.secondary).
				MaxLines(1).Grow(1)
			if r.Badge != "" {
				dashBadge(c, d, r.Badge, width, r.Severity)
			}
		})
		dashBig(c, d, dashCellValSZ, r)
		dashChart(c, d, in, r, color, 10)
		if detail := dashDetail(snap, r); detail != "" {
			ui.Text(c, detail).FontSize(11).TextColor(d.muted).MaxLines(1)
		}
	})
	if cell.Clicked() {
		a.OpenDetail("reading:" + r.ID)
	}
}

func (a *App) dashPowerCell(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, it dashItem, width float32) {
	if it.device != nil {
		a.dashDeviceCell(c, d, it.device, width)
		return
	}
	r := it.reading
	color := dashColor(d, r)
	iconCol := dashIconTint(d, r, color)
	cell := ui.Column(c).Shrink(0).Width(width).Height(dashDevCellH).MaxHeight(dashDevCellH).
		Padding(11, dashCardPad).Gap(3).
		Label("查看" + r.Label + "详情")
	if cell.Hovered() {
		cell.Background(d.rowHover)
	}
	tip := r.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + r.Label + "详情"
	}
	cell.Tooltip(tip)
	cell.Children(func() {
		ui.Row(c).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, dashIcon(r.ID)).FontSize(13).TextColor(iconCol)
			ui.Text(c, r.Label).FontSize(12.5).FontWeight(600).TextColor(d.secondary).
				MaxLines(1).Grow(1)
			if r.Badge != "" {
				dashBadge(c, d, r.Badge, width, r.Severity)
			}
		})
		dashBig(c, d, dashCellValSZ, r)
		dashChart(c, d, machine, r, color, 10)
		if detail := dashDetail(snap, r); detail != "" {
			ui.Text(c, detail).FontSize(11).TextColor(d.muted).MaxLines(1)
		}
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
	color := dashColor(d, primary)
	if !reported || snap.Status == core.StatusOffline {
		color = d.muted
	}
	iconCol := color
	cell := ui.Column(c).Shrink(0).Width(width).Height(dashDevCellH).MaxHeight(dashDevCellH).
		Padding(11, dashCardPad).Gap(3).
		Label("查看" + in.Name + "详情")
	if cell.Hovered() {
		cell.Background(d.rowHover)
	}
	tip := primary.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + in.Name + "详情"
	}
	cell.Tooltip(tip)
	cell.Children(func() {
		ui.Row(c).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconFor(in.Manifest().Icon)).FontSize(13).TextColor(iconCol)
			ui.Text(c, in.Name).FontSize(12.5).FontWeight(600).TextColor(d.secondary).
				MaxLines(1).Grow(1)
			if badge := dashDeviceBadge(snap); badge != "" {
				sev := primary.Severity
				if !reported || snap.Status == core.StatusOffline {
					sev = core.SeverityOffline
				}
				dashBadge(c, d, badge, width, sev)
			}
		})
		ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Justify(ui.SpaceBetween).Children(func() {
			dashBigPair(c, d, dashCellValSZ, value, unit)
			if aside != "" {
				ui.Text(c, aside).FontSize(11).FontFeatures("tnum").TextColor(d.muted).MaxLines(1)
			}
		})
		dashChart(c, d, in, primary, color, 10)
		if detail != "" {
			ui.Text(c, detail).FontSize(11).TextColor(d.muted).MaxLines(1)
		}
	})
	if cell.Clicked() {
		a.OpenDetail("device:" + in.ID)
	}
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

func dashBig(c *ui.Context, d dash, size float32, r core.Reading) {
	value, unit := dashValue(r)
	dashBigPair(c, d, size, value, unit)
}

func dashBigPair(c *ui.Context, d dash, size float32, value, unit string) {
	gap := float32(1)
	if unit != "" && unit != "%" && !strings.HasPrefix(unit, "°") {
		gap = 2.5
	}
	unitSize := dashUnitSize
	if size < dashValueSize {
		unitSize = 12
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(gap).Children(func() {
		ui.Text(c, value).FontSize(size).FontWeight(700).
			LetterSpacing(-0.5).FontFeatures("tnum").
			TextColor(d.Text).NoWrap().MaxLines(1)
		if unit != "" {
			ui.Text(c, unit).FontSize(float32(unitSize)).FontWeight(500).TextColor(d.muted).NoWrap()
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

func sortProcesses(procs []core.Process, byCPU bool) []core.Process {
	sorted := append([]core.Process(nil), procs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if byCPU {
			if sorted[i].CPU != sorted[j].CPU {
				return sorted[i].CPU > sorted[j].CPU
			}
			if sorted[i].Mem != sorted[j].Mem {
				return sorted[i].Mem > sorted[j].Mem
			}
		} else {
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
// still-running entries keep their exact frozen slots with live Mem/CPU values,
// and any newly appearing processes follow in normal sorted order.
func orderProcesses(procs []core.Process, byCPU bool, frozenNames []string) []core.Process {
	sorted := sortProcesses(procs, byCPU)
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
	ordered := orderProcesses(procs, a.procSortByCPU, a.frozenProcOrder)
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

func (a *App) dashProcesses(c *ui.Context, d dash, procs []core.Process) {
	if a.confirmKill != "" && !a.confirmKillAt.IsZero() && time.Since(a.confirmKillAt) > 4*time.Second {
		a.confirmKill = ""
	}
	sorted := a.stabilizedProcesses(procs, 5)

	maxMetric := 0.0
	for _, p := range sorted {
		v := p.Mem
		if a.procSortByCPU {
			v = p.CPU
		}
		if v > maxMetric {
			maxMetric = v
		}
	}

	const (
		colMem  = 74
		colCPU  = 46
		colGap  = 8
		twoCols = 2 * colGap
	)
	room := float32(a.Size.Width - 2*dashGutter - 2*dashCardPad - 8)
	if room < 1 {
		room = 1
	}
	memW := min32(colMem, room*0.3)
	cpuW := min32(colCPU, room*0.18)
	nameW := room - memW - cpuW - twoCols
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
	card := dashSurface(c, d).Padding(dashProcPad, dashCardPad).Gap(3)
	a.procListHovered = card.Hovered()
	card.Children(func() {
		ui.Row(c).Shrink(0).Gap(colGap).AlignItems(ui.Center).Padding(0, 4, 3, 4).Children(func() {
			ui.Row(c).Grow(1).Shrink(1).Basis(0).Gap(6).AlignItems(ui.Center).Children(func() {
				titleBtn := ui.ButtonBase(c).Label("打开任务管理器").Tooltip("点击打开任务管理器").Shrink(0)
				titleColor := d.secondary
				if titleBtn.Hovered() {
					titleColor = d.Text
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
				if len(procs) > 5 {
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
			if sortCol("内存", "按内存排序", memW, !a.procSortByCPU) {
				a.procSortByCPU = false
				a.frozenProcOrder = nil
			}
			if sortCol("% CPU", "按 CPU 排序", cpuW, a.procSortByCPU) {
				a.procSortByCPU = true
				a.frozenProcOrder = nil
			}
		})
		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)

		actionsW := memW + cpuW + colGap
		for _, p := range sorted {
			canReveal := p.Path != "" && a.OnReveal != nil
			canKill := !core.IsProtectedProcess(p.Name) && len(p.PIDs) > 0 && a.OnKillProcess != nil
			confirming := a.confirmKill == p.Name && canKill

			frac := 0.0
			if maxMetric > 0 {
				v := p.Mem
				if a.procSortByCPU {
					v = p.CPU
				}
				frac = clamp01(v / maxMetric)
			}

			row := ui.Row(c).Shrink(0).Height(dashProcRowH).Gap(colGap).AlignItems(ui.Center).
				Radius(7).Padding(0, 4)
			if tip := processTooltip(p); tip != "" {
				row.Tooltip(tip)
			}
			hovered := row.Hovered()
			if hovered || confirming {
				row.Background(d.rowHover)
			} else if frac > 0.02 {
				barFrac := float32(frac)
				barCol := d.Accent.Alpha(0.055)
				row.Draw(func(pt *ui.Painter, rect ui.Rect) {
					w := rect.W * barFrac
					if w > 2 {
						pt.Fill(ui.Rect{X: rect.X, Y: rect.Y, W: w, H: rect.H}, barCol, 7)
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
					memCol, cpuCol := d.Text, d.muted
					if a.procSortByCPU {
						memCol, cpuCol = d.muted, d.Text
					}
					ui.Text(c, core.FormatBytes(p.Mem)).FontSize(12).FontFeatures("tnum").TextColor(memCol).
						Width(memW).TextAlign(ui.End).NoWrap()
					ui.Text(c, fmt.Sprintf("%.1f", p.CPU)).FontSize(12).FontFeatures("tnum").TextColor(cpuCol).
						Width(cpuW).TextAlign(ui.End).NoWrap()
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
	if p.Path != "" {
		parts = append(parts, p.Path)
	}
	if core.IsProtectedProcess(p.Name) {
		parts = append(parts, "系统关键进程（受保护）")
	}
	return strings.Join(parts, "\n")
}
