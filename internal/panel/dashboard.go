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

// The dashboard is the panel: one high-contrast obsidian instrument for the
// whole machine.
//
// The sky over the machine leads the top with the health score pill and unified
// utility toolbar beside it, followed by crisp hardware fact capsules, the
// machine's six telemetry cards plus battery and peripheral device cards in a
// uniform two-column grid, and the top-process table anchored at the foot.
//
// At the 660×1110 px design target (440×740 DIPs at 150% scaling), the entire
// dashboard fits inside a single viewport with zero scrolling.
const (
	dashGutter = Gutter
	dashGap    = CardGap
	dashBottom = 14

	dashCardH    = 108
	dashCardPad  = 12
	dashCardPadY = 10
	dashCardR    = cardRadius
	dashChartH   = 18

	dashProcRowH = 19
	dashProcPad  = 10

	dashValueSize = 26
	dashUnitSize  = 13
	dashBadgeSize = 11
	dashLabelSize = 13
	dashDetailSZ  = 11.5
	dashProcSize  = 12.5
	dashScoreSize = 40
	dashNoteSize  = 13
	dashActionSize = 14.5
)

// Responsive header thresholds: narrower panels gracefully shed secondary mode
// toggles (all reachable via keyboard shortcuts and tray menu) while keeping
// Refresh and Settings always accessible.
const (
	dashPinButtonWidth   = 400
	dashAwakeButtonWidth = 300
)

var dashMetricIDs = []string{"cpu", "gpu", "mem", "disk", "net", "temp"}
var dashFolded = map[string]bool{"vram": true, "uptime": true, "battery": true}

// dash is SeeAll's unified Obsidian Instrument visual system.
type dash struct {
	*ui.Theme

	// canvas is the deep obsidian backdrop; glow is the cool zenith light wash
	// across the top header region.
	canvas, glow ui.LinearGradient

	// Layered elevation surfaces: L1 primary card (with top-lit gradient and
	// hover state), L2 recessed well, L3 badges and pills.
	card, cardTop, cardBot           ui.Color
	cardHoverTop, cardHoverBot       ui.Color
	well, wellBorder                 ui.Color
	badge, badgeBorder               ui.Color
	pill, pillBorder                 ui.Color
	hairline, borderHover            ui.Color
	glint, shadow                    ui.Color
	badgeText, pillText              ui.Color
	scorePill                        ui.Color
	secondary, muted                 ui.Color
	mint, teal, amber, gold, blue    ui.Color
	violet                           ui.Color
	track, trackBorder               ui.Color
}

// dashFor builds the unified dark theme and installs it on the UI context so
// native widgets (switches, selects, inputs, scrollbars, toasts) inherit the
// exact same obsidian surface tokens.
func dashFor(c *ui.Context) dash {
	base := *c.Theme()
	base.Dark = true
	base.Background = ui.Hex("#0b0e14")
	base.Surface = ui.Hex("#161c27")
	base.SurfaceHover = ui.Hex("#1e2636")
	base.SurfacePressed = ui.Hex("#253044")
	base.Border = ui.Hex("#273245")
	base.Text = ui.Hex("#f3f6fa")
	base.TextMuted = ui.Hex("#8391a7")
	base.Accent = ui.Hex("#34d399")
	base.AccentHover = ui.Hex("#4ee2ad")
	base.AccentPressed = ui.Hex("#22bd84")
	base.AccentText = ui.Hex("#071c14")
	base.Danger = ui.Hex("#fb7185")
	base.Warning = ui.Hex("#f59e0b")
	base.Success = ui.Hex("#34d399")
	base.Selection = ui.RGBA(52, 211, 153, 0.28)
	base.Focus = ui.Hex("#34d399")
	base.Inverse = ui.Hex("#1b2332")
	base.InverseText = ui.Hex("#f3f6fa")
	base.Scrollbar = ui.RGBA(148, 163, 184, 0.26)
	base.ScrollbarWidth = 5
	base.Radius = controlRadius
	base.Spacing = 4
	c.SetTheme(&base)

	return dash{
		Theme: &base,
		canvas: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.Hex("#0f141d"), At: 0},
			{Color: ui.Hex("#0b0e14"), At: 0.38},
			{Color: ui.Hex("#080a0f"), At: 1},
		}},
		glow: ui.LinearGradient{Angle: 145, Stops: []ui.GradientStop{
			{Color: ui.RGBA(46, 79, 126, 0.22), At: 0},
			{Color: ui.RGBA(30, 56, 86, 0.08), At: 0.26},
			{Color: ui.RGBA(15, 20, 29, 0), At: 0.52},
		}},
		card:         ui.Hex("#131923"),
		cardTop:      ui.Hex("#171e2a"),
		cardBot:      ui.Hex("#11161f"),
		cardHoverTop: ui.Hex("#1d2636"),
		cardHoverBot: ui.Hex("#151c27"),
		well:         ui.Hex("#0c1017"),
		wellBorder:   ui.Hex("#1d2534"),
		badge:        ui.RGBA(255, 255, 255, 0.055),
		badgeBorder:  ui.RGBA(255, 255, 255, 0.08),
		pill:         ui.Hex("#121722"),
		pillBorder:   ui.Hex("#20293a"),
		hairline:     ui.Hex("#212a3a"),
		borderHover:  ui.Hex("#36455e"),
		glint:        ui.RGBA(255, 255, 255, 0.055),
		shadow:       ui.RGBA(0, 0, 0, 0.34),
		badgeText:    ui.Hex("#b8c4d6"),
		pillText:     ui.Hex("#a4b1c5"),
		scorePill:    ui.RGBA(52, 211, 153, 0.13),
		secondary:    ui.Hex("#b4c0d2"),
		muted:        ui.Hex("#8391a7"),
		mint:         ui.Hex("#34d399"),
		teal:         ui.Hex("#2dd4bf"),
		amber:        ui.Hex("#f59e0b"),
		gold:         ui.Hex("#fbbf24"),
		blue:         ui.Hex("#38bdf8"),
		violet:       ui.Hex("#a78bfa"),
		track:        ui.Hex("#0a0d13"),
		trackBorder:  ui.RGBA(255, 255, 255, 0.07),
	}
}

// palette translates dash into the token struct used by settings.go.
func (d dash) palette() palette {
	return palette{
		Theme:      d.Theme,
		Card:       d.card,
		CardTop:    d.cardTop,
		CardBottom: d.cardBot,
		CardBorder: d.hairline,
		Well:       d.well,
		WellBorder: d.wellBorder,
		Glint:      d.glint,
		Shadow:     d.shadow,
		OK:         d.mint,
		Warn:       d.amber,
		Critical:   d.Danger,
		Offline:    d.muted,
		Track:      d.track,
	}
}

// dashSurface builds an L1 architectural card with subtle vertical lighting,
// top specular rim glint, and grounding shadow.
func dashSurface(c *ui.Context, d dash) ui.Element {
	return ui.Column(c).Shrink(0).Radius(dashCardR).
		Gradient(d.cardTop, d.cardBot, 180).
		Border(1, d.hairline).
		InsetShadow(0, 1, 0, 0, d.glint).
		Shadow(0, 3, 12, 0, d.shadow)
}

// dashWell builds a recessed L2 container inside an L1 card so nested groups
// never look like duplicate floating cards.
func dashWell(c *ui.Context, d dash) ui.Element {
	return ui.Column(c).Shrink(0).Radius(11).
		Background(d.well).
		Border(1, d.wellBorder)
}

// dashIconChip draws a crisp tinted 18×18 icon badge that anchors a card title.
func dashIconChip(c *ui.Context, icon *ui.SVG, color ui.Color) {
	ui.Row(c).Shrink(0).Size(19, 19).Radius(6).Center().
		Background(color.Alpha(0.13)).Border(1, color.Alpha(0.22)).
		Children(func() {
			ui.Icon(c, icon).FontSize(11.5).TextColor(color)
		})
}

// dashboard draws the whole window: the compact mini bar, settings, a card
// drill-down detail page, or the main live dashboard.
func (a *App) dashboard(c *ui.Context) {
	d := dashFor(c)
	instances := a.sorted(a.Host.Instances())
	if a.Mini {
		a.miniBar(c, d, instances)
		return
	}

	ui.Column(c).Fill().Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.FillGradient(r, d.canvas, 0)
		pt.FillGradient(r, d.glow, 0)
	}).Children(func() {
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

// dashHeader is the top of the dashboard: weather (or score fallback) on the
// left, health score pill + unified utility toolbar dock on the right, and the
// one-click-copy hardware facts strip directly underneath.
func (a *App) dashHeader(c *ui.Context, d dash, snap core.Snapshot) {
	ui.Column(c).Shrink(0).Padding(10, dashGutter, 6, dashGutter).Gap(7).Children(func() {
		ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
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
			// Unified recessed utility toolbar dock.
			ui.Row(c).Shrink(0).Padding(2, 3).Gap(2).Radius(11).
				Background(d.well).Border(1, d.wellBorder).
				InsetShadow(0, 1, 0, 0, ui.RGBA(0, 0, 0, 0.35)).
				AlignItems(ui.Center).Children(func() {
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
		LetterSpacing(-1.0).FontFeatures("tnum").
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
	return d.secondary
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

func dashScorePill(c *ui.Context, d dash, health int, note, detail string) {
	text := fmt.Sprintf("%d", health)
	if note != "" {
		text += " " + note
	}
	fg := dashScoreColor(d, health)
	pill := ui.Row(c).Shrink(0).Padding(4, 8).Gap(5).Radius(12).AlignItems(ui.Center).
		Background(fg.Alpha(0.12)).Border(1, fg.Alpha(0.28))
	if detail != "" {
		pill.Tooltip(detail)
	}
	pill.Children(func() {
		ui.Box(c).Shrink(0).Size(6, 6).Radius(3).Background(fg)
		ui.Text(c, text).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(fg).MaxLines(1)
	})
}

func dashScore(c *ui.Context, d dash, snap core.Snapshot) {
	if snap.Health > 0 {
		ui.Icon(c, iconLogo).FontSize(20).TextColor(dashScoreColor(d, snap.Health))
		num := ui.Text(c, fmt.Sprintf("%d", snap.Health)).FontSize(dashScoreSize).FontWeight(700).
			LetterSpacing(-1.0).FontFeatures("tnum").TextColor(d.Text).NoWrap()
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
		ui.Text(c, title).FontSize(20).Bold().MaxLines(1)
		if snap.Subtitle != "" {
			ui.Text(c, snap.Subtitle).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1)
		}
	})
}

// dashNavHeader renders the unified navigation bar shared by Settings and all
// Detail drill-down pages: tactile back button, optional icon + title, optional
// trailing badge, and a crisp bottom hairline separator.
func (a *App) dashNavHeader(c *ui.Context, d dash, icon *ui.SVG, accent ui.Color, title, badge string, sev core.Severity, onBack func()) {
	ui.Column(c).Shrink(0).Children(func() {
		ui.Row(c).Shrink(0).Padding(10, dashGutter, 10, dashGutter).Gap(10).AlignItems(ui.Center).Children(func() {
			if dashBackButton(c, d).Clicked() {
				onBack()
			}
			if icon != nil {
				dashIconChip(c, icon, accent)
			}
			ui.Text(c, title).FontSize(16.5).FontWeight(700).LetterSpacing(-0.2).
				TextColor(d.Text).Grow(1).MaxLines(1)
			if badge != "" {
				dashBadge(c, d, badge, float32(a.Size.Width), sev)
			}
		})
		ui.Box(c).Shrink(0).Height(1).Background(d.wellBorder)
	})
}

func dashBackButton(c *ui.Context, d dash) ui.Element {
	btn := ui.ButtonBase(c).Label("返回").Description("返回面板").Tooltip("返回").
		Size(28, 28).Radius(9).Center().
		Background(d.card).Border(1, d.hairline)
	tint := d.secondary
	if btn.Hovered() {
		btn.Background(d.cardHoverTop).Border(1, d.borderHover)
		tint = d.Text
	}
	btn.Children(func() {
		ui.Icon(c, iconBack).FontSize(14).TextColor(tint)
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

// dashIconButton is an action icon inside the header toolbar dock or mini bar.
// Hovering gives a crisp subtle pill; an active mode illuminates with an accent
// tinted pill so state is unmistakable at a glance.
func dashIconButton(c *ui.Context, d dash, label, tooltip string, icon *ui.SVG, on bool) ui.Element {
	button := ui.Button(c, "").Label(label).Description(tooltip).Tooltip(tooltip).
		Padding(4, 5).Radius(8).Background(ui.Transparent).Border(0, ui.Transparent)
	tint := d.muted
	switch {
	case on && button.Hovered():
		button.Background(d.Accent.Alpha(0.24))
		tint = d.AccentHover
	case on:
		button.Background(d.Accent.Alpha(0.16))
		tint = d.Accent
	case button.Hovered():
		button.Background(ui.RGBA(255, 255, 255, 0.08))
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
		// Include 2px horizontal border width in each pill's natural footprint.
		need[i] = w + 2*dashFactPadX + 2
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
	bg, border, fg := d.pill, d.pillBorder, d.pillText
	if hovered {
		bg, border, fg = d.cardHoverTop, d.borderHover, d.Text
	}
	pill := ui.Row(c).Shrink(1).Padding(3, dashFactPadX).Radius(9).
		Background(bg).Border(1, border)
	if cap > 0 {
		pill.MaxWidth(cap)
	}
	pill.Children(func() {
		lbl := ui.Text(c, text).FontSize(12).TextColor(fg).MaxLines(1)
		if cap > 2*dashFactPadX+2 {
			lbl.MaxWidth(cap - 2*dashFactPadX - 2)
		}
	})
	return pill
}

func (a *App) dashBody(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	ui.Scroll(c).Fill().Padding(2, dashGutter, dashBottom, dashGutter).Gap(dashGap).Children(func() {
		a.dashCards(c, d, machine, snap, devices)
		if len(snap.Processes) > 0 {
			a.dashProcesses(c, d, snap.Processes)
		}
	})
}

type dashItem struct {
	reading core.Reading
	device  *app.Instance
}

func (a *App) dashCards(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	items := dashItems(snap, devices)
	half := float32(a.Size.Width-2*dashGutter-dashGap) / 2
	for i := 0; i < len(items); i += 2 {
		row := items[i:min(i+2, len(items))]
		ui.Row(c).Shrink(0).Gap(dashGap).Children(func() {
			for _, it := range row {
				if it.device != nil {
					a.dashDeviceCard(c, d, it.device, half)
					continue
				}
				a.dashCard(c, d, machine, snap, it.reading, half)
			}
		})
	}
}

func dashItems(snap core.Snapshot, devices []*app.Instance) []dashItem {
	readings := dashReadings(snap)
	items := make([]dashItem, 0, len(readings)+1+len(devices))
	for _, r := range readings {
		items = append(items, dashItem{reading: r})
	}
	if battery, ok := snap.Reading("battery"); ok {
		items = append(items, dashItem{reading: battery})
	}
	for _, in := range devices {
		if in.Manifest().HideWhenOffline && len(in.Snapshot().Readings) == 0 {
			continue
		}
		items = append(items, dashItem{device: in})
	}
	return items
}

func dashReadings(snap core.Snapshot) []core.Reading {
	out := make([]core.Reading, 0, len(snap.Readings))
	used := map[string]bool{}
	for _, id := range dashMetricIDs {
		if r, ok := snap.Reading(id); ok {
			out = append(out, r)
			used[id] = true
		}
	}
	for _, r := range snap.Readings {
		if used[r.ID] || dashFolded[r.ID] {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (a *App) dashCard(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, r core.Reading, width float32) {
	color := dashColor(d, r)
	border := d.hairline
	if r.Severity == core.SeverityCritical {
		border = d.Danger.Alpha(0.45)
	} else if r.Severity == core.SeverityWarn {
		border = d.Warning.Alpha(0.38)
	}
	card := ui.Column(c).Shrink(0).Width(width).Height(dashCardH).MaxHeight(dashCardH).
		Padding(dashCardPadY, dashCardPad).Gap(2).Radius(dashCardR).
		Gradient(d.cardTop, d.cardBot, 180).
		Border(1, border).
		InsetShadow(0, 1, 0, 0, d.glint).
		Shadow(0, 3, 10, 0, d.shadow).
		Label("查看" + r.Label + "详情")
	if card.Hovered() {
		card.Gradient(d.cardHoverTop, d.cardHoverBot, 180).Border(1, color.Alpha(0.48))
	}
	tip := r.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + r.Label + "详情"
	}
	card.Tooltip(tip)
	card.Children(func() {
		ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			dashIconChip(c, dashIcon(r.ID), color)
			ui.Text(c, r.Label).FontSize(dashLabelSize).FontWeight(500).TextColor(d.secondary).
				MaxLines(1).Grow(1)
			if r.Badge != "" {
				dashBadge(c, d, r.Badge, width, r.Severity)
			}
		})
		dashNumber(c, d, r)
		dashChart(c, d, in, r, color)
		if detail := dashDetail(snap, r); detail != "" {
			ui.Text(c, detail).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1)
		}
	})
	if card.Clicked() {
		a.OpenDetail("reading:" + r.ID)
	}
}

func (a *App) dashDeviceCard(c *ui.Context, d dash, in *app.Instance, width float32) {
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
	border := d.hairline
	if primary.Severity == core.SeverityCritical {
		border = d.Danger.Alpha(0.45)
	} else if primary.Severity == core.SeverityWarn {
		border = d.Warning.Alpha(0.38)
	}
	card := ui.Column(c).Shrink(0).Width(width).Height(dashCardH).MaxHeight(dashCardH).
		Padding(dashCardPadY, dashCardPad).Gap(2).Radius(dashCardR).
		Gradient(d.cardTop, d.cardBot, 180).
		Border(1, border).
		InsetShadow(0, 1, 0, 0, d.glint).
		Shadow(0, 3, 10, 0, d.shadow).
		Label("查看" + in.Name + "详情")
	if card.Hovered() {
		card.Gradient(d.cardHoverTop, d.cardHoverBot, 180).Border(1, color.Alpha(0.48))
	}
	tip := primary.Tooltip
	if tip != "" {
		tip += "\n点击查看详情"
	} else {
		tip = "点击查看" + in.Name + "详情"
	}
	card.Tooltip(tip)
	card.Children(func() {
		ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			dashIconChip(c, iconFor(in.Manifest().Icon), color)
			ui.Text(c, in.Name).FontSize(dashLabelSize).FontWeight(500).TextColor(d.secondary).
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
			dashBig(c, d, value, unit)
			if aside != "" {
				ui.Text(c, aside).FontSize(dashDetailSZ).FontFeatures("tnum").TextColor(d.muted).MaxLines(1)
			}
		})
		dashChart(c, d, in, primary, color)
		if detail != "" {
			ui.Text(c, detail).FontSize(dashDetailSZ).TextColor(d.muted).MaxLines(1)
		}
	})
	if card.Clicked() {
		a.OpenDetail("device:" + in.ID)
	}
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

func dashNumber(c *ui.Context, d dash, r core.Reading) {
	value, unit := dashValue(r)
	dashBig(c, d, value, unit)
}

func dashBig(c *ui.Context, d dash, value, unit string) {
	gap := float32(1)
	if unit != "" && unit != "%" && !strings.HasPrefix(unit, "°") {
		gap = 3
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(gap).Children(func() {
		ui.Text(c, value).FontSize(dashValueSize).FontWeight(700).
			LetterSpacing(-0.6).FontFeatures("tnum").
			TextColor(d.Text).NoWrap().MaxLines(1)
		if unit != "" {
			ui.Text(c, unit).FontSize(dashUnitSize).FontWeight(500).TextColor(d.muted).NoWrap()
		}
	})
}

func dashBadge(c *ui.Context, d dash, text string, cardWidth float32, severity core.Severity) ui.Element {
	const padX, padY = 6, 1.5
	max := float32(0)
	if cardWidth > 0 {
		if room := cardWidth*0.5 - dashCardPad; room > 0 {
			max = room
		}
	}
	bg, border, fg := d.badge, d.badgeBorder, d.badgeText
	switch severity {
	case core.SeverityCritical:
		bg, border, fg = d.Danger.Alpha(0.15), d.Danger.Alpha(0.32), d.Danger
	case core.SeverityWarn:
		bg, border, fg = d.Warning.Alpha(0.15), d.Warning.Alpha(0.32), d.Warning
	}
	badge := ui.Row(c).Shrink(0).Padding(padY, padX).Radius(7).
		Background(bg).Border(1, border)
	shown := text
	if max > 0 {
		badge.MaxWidth(max)
		shown = fitBadge(c, text, max-2*padX-2)
	}
	badge.Children(func() {
		lbl := ui.Text(c, shown).FontSize(dashBadgeSize).FontWeight(500).TextColor(fg).MaxLines(1)
		if max > 2*padX+2 {
			lbl.MaxWidth(max - 2*padX - 2)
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

func (a *App) dashProcesses(c *ui.Context, d dash, procs []core.Process) {
	sorted := append([]core.Process(nil), procs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if a.procSortByCPU {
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
	if len(sorted) > 5 {
		sorted = sorted[:5]
	}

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
	room := float32(a.Size.Width - 4*dashGutter)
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
	dashSurface(c, d).Padding(dashProcPad, dashCardPad).Gap(3).Children(func() {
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
						Padding(1, 7).Radius(7).Background(d.well).Border(1, d.wellBorder).Shrink(0)
					allCol := d.muted
					if allBtn.Hovered() {
						allBtn.Background(d.cardHoverTop).Border(1, d.borderHover)
						allCol = d.Text
					}
					allBtn.Children(func() {
						ui.Text(c, "全部").FontSize(10.5).FontWeight(500).TextColor(allCol).NoWrap()
					})
					if allBtn.Clicked() {
						a.OpenDetail("procs")
					}
				}
			})
			if sortCol("内存", "按内存排序", memW, !a.procSortByCPU) {
				a.procSortByCPU = false
			}
			if sortCol("% CPU", "按 CPU 排序", cpuW, a.procSortByCPU) {
				a.procSortByCPU = true
			}
		})
		ui.Box(c).Shrink(0).Height(1).Background(d.wellBorder)

		if a.confirmKill != "" && !a.confirmKillAt.IsZero() && time.Since(a.confirmKillAt) > 4*time.Second {
			a.confirmKill = ""
		}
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
				row.Background(ui.RGBA(255, 255, 255, 0.06))
			} else if frac > 0.02 {
				barFrac := float32(frac)
				barCol := d.Accent.Alpha(0.065)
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
							Padding(1, 7).Radius(6).Background(d.Danger.Alpha(0.20)).Border(1, d.Danger.Alpha(0.4))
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
								Padding(2, 5).Radius(6).Background(d.well).Border(1, d.wellBorder)
							col := d.secondary
							if btn.Hovered() {
								btn.Background(d.cardHoverTop).Border(1, d.borderHover)
								col = d.Text
							}
							btn.Children(func() {
								ui.Icon(c, iconFolder).FontSize(12).TextColor(col)
							})
							if btn.Clicked() {
								a.OnReveal(p.Path)
							}
						}
						if canKill {
							btn := ui.ButtonBase(c).Label("结束进程 " + p.Name).
								Tooltip("结束 " + p.Name + "（需二次确认）").
								Padding(2, 5).Radius(6).Background(d.Danger.Alpha(0.10)).Border(1, d.Danger.Alpha(0.24))
							col := d.Danger
							if btn.Hovered() {
								btn.Background(d.Danger.Alpha(0.22))
							}
							btn.Children(func() {
								ui.Icon(c, iconClose).FontSize(12).TextColor(col)
							})
							if btn.Clicked() {
								a.confirmKill = p.Name
								a.confirmKillAt = time.Now()
							}
						}
					})
				default:
					memCol, cpuCol := d.secondary, d.muted
					if a.procSortByCPU {
						memCol, cpuCol = d.muted, d.Text
					} else {
						memCol, cpuCol = d.Text, d.muted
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
