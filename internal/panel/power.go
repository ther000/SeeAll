package panel

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

const (
	dashPowerRingSize   = 38
	dashPowerRingStroke = 3.4
	dashPowerRingSlotW  = 48
)

// powerEntry is one device's battery status rendered inside the unified
// dashboard power card and its drill-down detail screen.
type powerEntry struct {
	name          string
	icon          *ui.SVG
	percent       int
	offline       bool
	severity      core.Severity
	badge         string
	aside         string
	detail        string
	detailLine    string
	tooltip       string
	target        string
	hasSplit      bool
	leftPct       int
	hasLeft       bool
	leftCharging  bool
	rightPct      int
	hasRight      bool
	rightCharging bool
	casePct       int
	hasCase       bool
	caseCharging  bool
}

func powerPluginOrder(pluginID string) int {
	switch pluginID {
	case "mouse":
		return 0
	case "bluetooth":
		return 1
	case "gamepad":
		return 2
	default:
		return 3
	}
}

func isPowerPlugin(pluginID string) bool {
	return powerPluginOrder(pluginID) < 3
}

// collectPowerEntries aggregates every battery-reporting source (the machine's
// own battery plus wireless mouse, Bluetooth peripherals, and gamepads) into
// one stable list so the dashboard renders a single unified power card.
func collectPowerEntries(snap core.Snapshot, devices []*app.Instance) []powerEntry {
	var out []powerEntry

	if bat, ok := snap.Reading("battery"); ok {
		name := strings.TrimSpace(bat.Label)
		if name == "" {
			name = "电池"
		}
		pct := clampPercent(math.Round(bat.Value))
		offline := bat.Severity == core.SeverityOffline
		line := joinNonEmpty(" · ", bat.Badge, bat.Detail)
		tip := name + " " + bat.Format()
		if line != "" {
			tip += " · " + line
		}
		out = append(out, powerEntry{
			name:       name,
			icon:       iconBattery,
			percent:    pct,
			offline:    offline,
			severity:   bat.Severity,
			badge:      bat.Badge,
			detail:     bat.Detail,
			detailLine: line,
			tooltip:    tip,
			target:     "reading:battery",
		})
	}

	// Keep device slots in a predictable order (mouse -> bluetooth -> gamepad)
	// so connecting a headset or controller never shifts the mouse slot.
	ordered := make([]*app.Instance, 0, len(devices))
	for _, in := range devices {
		if isPowerPlugin(in.PluginID) {
			ordered = append(ordered, in)
		}
	}
	for i := 1; i < len(ordered); i++ {
		for j := i; j > 0 && powerPluginOrder(ordered[j].PluginID) < powerPluginOrder(ordered[j-1].PluginID); j-- {
			ordered[j], ordered[j-1] = ordered[j-1], ordered[j]
		}
	}

	for _, in := range ordered {
		dsnap := in.Snapshot()
		if in.Manifest().HideWhenOffline && len(dsnap.Readings) == 0 {
			continue
		}
		primary, reported := dsnap.Lead()
		icon := iconFor(in.Manifest().Icon)
		target := "device:" + in.ID

		if in.PluginID == "mouse" {
			if !reported || dsnap.Status == core.StatusOffline {
				line := strings.TrimSpace(dsnap.Subtitle)
				if line == "" {
					line = "未连接"
				}
				out = append(out, powerEntry{
					name:       in.Name,
					icon:       icon,
					offline:    true,
					severity:   core.SeverityOffline,
					badge:      "未连接",
					detailLine: line,
					tooltip:    in.Name + " · 未连接",
					target:     target,
				})
				continue
			}
			pct := clampPercent(math.Round(primary.Value))
			aside, detail := dashDeviceLines(dsnap, primary, reported)
			badge := dashDeviceBadge(dsnap)
			line := joinNonEmpty(" · ", detail, badge, aside, primary.Detail)
			tip := fmt.Sprintf("%s %d%%", in.Name, pct)
			if line != "" {
				tip += " · " + line
			}
			out = append(out, powerEntry{
				name:       in.Name,
				icon:       icon,
				percent:    pct,
				severity:   primary.Severity,
				badge:      badge,
				aside:      aside,
				detail:     detail,
				detailLine: line,
				tooltip:    tip,
				target:     target,
			})
			continue
		}

		defaultLink := "无线"
		if in.PluginID == "bluetooth" {
			defaultLink = "蓝牙"
		}
		if len(dsnap.Peripherals) > 0 {
			for _, p := range dsnap.Peripherals {
				name := strings.TrimSpace(p.Name)
				if name == "" {
					name = in.Name
				}
				pct := clampPercent(float64(p.Battery))
				link := strings.TrimSpace(p.Link)
				if link == "" {
					link = defaultLink
				}
				critAt := 10
				if in.PluginID == "gamepad" {
					critAt = 15
				}
				sev := powerBatterySeverity(pct, link == "充电中", critAt)
				line := joinNonEmpty(" · ", link, p.Detail)
				tip := fmt.Sprintf("%s %d%%", name, pct)
				if line != "" {
					tip += " · " + line
				}
				devIcon := icon
				if p.Kind != "" {
					devIcon = iconFor(p.Kind)
				}
				hasSplit := p.HasLeft || p.HasRight
				if hasSplit {
					// Keep worst severity across both earbuds so a single low
					// earbud triggers card-level alerts accurately.
					if p.HasLeft {
						lSev := powerBatterySeverity(p.LeftBattery, p.LeftCharging, critAt)
						if severityMoreUrgent(lSev, sev) {
							sev = lSev
						}
					}
					if p.HasRight {
						rSev := powerBatterySeverity(p.RightBattery, p.RightCharging, critAt)
						if severityMoreUrgent(rSev, sev) {
							sev = rSev
						}
					}
				}
				out = append(out, powerEntry{
					name:          name,
					icon:          devIcon,
					percent:       pct,
					severity:      sev,
					badge:         link,
					detail:        p.Detail,
					detailLine:    line,
					tooltip:       tip,
					target:        target,
					hasSplit:      hasSplit,
					leftPct:       clampPercent(float64(p.LeftBattery)),
					hasLeft:       p.HasLeft,
					leftCharging:  p.LeftCharging,
					rightPct:      clampPercent(float64(p.RightBattery)),
					hasRight:      p.HasRight,
					rightCharging: p.RightCharging,
					casePct:       clampPercent(float64(p.CaseBattery)),
					hasCase:       p.HasCase,
					caseCharging:  p.CaseCharging,
				})
			}
			continue
		}

		if !reported || dsnap.Status == core.StatusOffline {
			continue
		}
		pct := clampPercent(math.Round(primary.Value))
		name := strings.TrimSpace(dsnap.Title)
		if name == "" {
			name = in.Name
		}
		badge := dashDeviceBadge(dsnap)
		if badge == "" {
			badge = defaultLink
		}
		line := joinNonEmpty(" · ", badge, primary.Detail)
		tip := primary.Tooltip
		if tip == "" {
			tip = fmt.Sprintf("%s %d%%", name, pct)
			if line != "" {
				tip += " · " + line
			}
		}
		out = append(out, powerEntry{
			name:       name,
			icon:       icon,
			percent:    pct,
			severity:   primary.Severity,
			badge:      badge,
			detail:     primary.Detail,
			detailLine: line,
			tooltip:    tip,
			target:     target,
		})
	}

	return out
}

func clampPercent(v float64) int {
	n := int(math.Round(v))
	if n < 0 {
		return 0
	}
	if n > 100 {
		return 100
	}
	return n
}

func severityMoreUrgent(a, b core.Severity) bool {
	rank := func(s core.Severity) int {
		switch s {
		case core.SeverityCritical:
			return 2
		case core.SeverityWarn:
			return 1
		default:
			return 0
		}
	}
	return rank(a) > rank(b)
}

func powerBatterySeverity(pct int, charging bool, critAt int) core.Severity {
	if charging {
		return core.SeverityOK
	}
	switch {
	case pct <= critAt:
		return core.SeverityCritical
	case pct <= 30:
		return core.SeverityWarn
	default:
		return core.SeverityOK
	}
}

func joinNonEmpty(sep string, parts ...string) string {
	seen := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		dup := false
		for _, prev := range seen {
			if prev == p {
				dup = true
				break
			}
		}
		if !dup {
			seen = append(seen, p)
		}
	}
	return strings.Join(seen, sep)
}

// dashPowerCardHeight matches the exact single-row height of every other metric
// track so adding headsets or gamepads never pushes the process list off-screen.
func dashPowerCardHeight(count int) int {
	if count <= 0 {
		return 0
	}
	return dashTrackH
}

func powerWorstAlert(entries []powerEntry) (powerEntry, bool) {
	var best powerEntry
	found := false
	for _, e := range entries {
		if e.offline {
			continue
		}
		if e.severity != core.SeverityCritical && e.severity != core.SeverityWarn {
			continue
		}
		if !found || e.severity == core.SeverityCritical && best.severity != core.SeverityCritical ||
			(e.severity == best.severity && e.percent < best.percent) {
			best = e
			found = true
		}
	}
	return best, found
}

func powerEntryColor(d dash, e powerEntry) (barCol, valCol, iconCol ui.Color) {
	if e.offline {
		return d.muted, d.muted, d.muted
	}
	switch e.severity {
	case core.SeverityCritical:
		return d.Danger, d.Danger, d.Danger
	case core.SeverityWarn:
		return d.Warning, d.Warning, d.Warning
	default:
		return d.mint, d.Text, d.muted
	}
}

// topCirclePath builds a full clockwise circle starting at 12 o'clock so
// Path.Trim(0, frac) sweeps progress cleanly like Apple battery rings.
func topCirclePath(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	var p ui.Path
	p.MoveTo(cx, cy-r)
	p.CubeTo(cx+r*k, cy-r, cx+r, cy-r*k, cx+r, cy)
	p.CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r)
	p.CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy)
	p.CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
	return p.Close()
}

func drawPowerRing(pt *ui.Painter, rect ui.Rect, d dash, frac float64, barCol ui.Color, icon *ui.SVG, iconCol ui.Color, hovered bool) {
	cx := rect.X + rect.W/2
	cy := rect.Y + rect.H/2
	diam := min32(rect.W, rect.H)
	r := diam/2 - dashPowerRingStroke/2 - 0.5
	if r <= 2 {
		return
	}
	if hovered {
		pt.Fill(ui.Rect{X: cx - diam/2, Y: cy - diam/2, W: diam, H: diam}, d.well, diam/2)
	}
	track := topCirclePath(cx, cy, r)
	pt.StrokePath(track, dashPowerRingStroke, d.track)
	clamped := clamp01(frac)
	if clamped > 0.005 {
		arc := topCirclePath(cx, cy, r)
		if clamped < 0.999 {
			arc.Trim(0, float32(clamped))
		}
		pt.StrokePath(arc, dashPowerRingStroke, barCol)
	}
	if icon != nil {
		iconSize := float32(15)
		pt.Icon(icon, ui.Rect{
			X: cx - iconSize/2,
			Y: cy - iconSize/2,
			W: iconSize,
			H: iconSize,
		}, iconCol)
	}
}

func drawOverflowRing(pt *ui.Painter, rect ui.Rect, d dash) {
	cx := rect.X + rect.W/2
	cy := rect.Y + rect.H/2
	diam := min32(rect.W, rect.H)
	r := diam/2 - dashPowerRingStroke/2 - 0.5
	if r <= 2 {
		return
	}
	pt.StrokePath(topCirclePath(cx, cy, r), dashPowerRingStroke, d.track)
}

func powerSummaryLine(entries []powerEntry) (string, core.Severity) {
	if alert, ok := powerWorstAlert(entries); ok {
		return fmt.Sprintf("%s %d%%", alert.name, alert.percent), alert.severity
	}
	online, offline := 0, 0
	for _, e := range entries {
		if e.offline {
			offline++
		} else {
			online++
		}
	}
	if online == 0 && offline > 0 {
		return "未连接", core.SeverityOffline
	}
	if len(entries) == 1 {
		if entries[0].detailLine != "" {
			return entries[0].detailLine, core.SeverityNone
		}
		return entries[0].name, core.SeverityNone
	}
	parts := make([]string, 0, min(len(entries), 3))
	for _, e := range entries {
		if e.offline {
			continue
		}
		parts = append(parts, e.name)
		if len(parts) == 3 {
			break
		}
	}
	if len(entries) > len(parts) && offline == 0 {
		return fmt.Sprintf("%d 台在线", online), core.SeverityNone
	}
	if offline > 0 {
		return fmt.Sprintf("%d 台在线 · %d 未连接", online, offline), core.SeverityNone
	}
	return strings.Join(parts, " · "), core.SeverityNone
}

// dashPowerCard renders all battery-reporting devices in the exact same
// borderless hairline-bottom track style and 76 DIP height as every other
// dashboard metric card: title & live summary on the left, circular battery
// progress rings on the right.
func (a *App) dashPowerCard(c *ui.Context, d dash, entries []powerEntry, width float32) {
	if len(entries) == 0 {
		return
	}
	tipLines := make([]string, 0, len(entries)+1)
	for _, e := range entries {
		if e.tooltip != "" {
			tipLines = append(tipLines, e.tooltip)
		}
	}
	tipLines = append(tipLines, "点击查看设备电量详情")

	cell := ui.Column(c).Shrink(0).Width(width).Height(dashTrackH).MaxHeight(dashTrackH).
		Padding(6, 6, 0, 6).Radius(8).
		Label("查看设备电量详情").
		Tooltip(strings.Join(tipLines, "\n"))
	hovered := cell.Hovered()
	if hovered {
		cell.Background(d.rowHover)
	}

	innerW := max32(width-12, 16)
	ringGap := float32(12)
	if len(entries) >= 5 {
		ringGap = 6
	} else if len(entries) == 4 {
		ringGap = 10
	}
	const leftMinW = float32(72)
	ringsAvailW := max32(innerW-leftMinW-8, dashPowerRingSlotW)
	maxSlots := int((ringsAvailW + ringGap) / (dashPowerRingSlotW + ringGap))
	if maxSlots < 1 {
		maxSlots = 1
	}

	visible := entries
	overflow := 0
	if len(entries) > maxSlots {
		if maxSlots == 1 {
			visible = entries[:1]
			overflow = len(entries) - 1
		} else {
			visible = entries[:maxSlots-1]
			overflow = len(entries) - len(visible)
		}
	}
	slotCount := len(visible)
	if overflow > 0 {
		slotCount++
	}
	ringsW := float32(slotCount)*dashPowerRingSlotW + float32(max(slotCount-1, 0))*ringGap
	leftW := max32(innerW-ringsW-10, 48)

	subText, subSev := powerSummaryLine(entries)
	subCol := d.muted
	if subSev == core.SeverityCritical {
		subCol = d.Danger
	} else if subSev == core.SeverityWarn {
		subCol = d.Warning
	}
	titleCol := d.Text
	if subSev == core.SeverityCritical {
		titleCol = d.Danger
	} else if subSev == core.SeverityWarn {
		titleCol = d.Warning
	}

	cell.Children(func() {
		ui.Row(c).Shrink(0).Height(dashTrackH-10).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
			ui.Column(c).Width(leftW).MaxWidth(leftW).Shrink(1).Justify(ui.SpaceBetween).Height(60).Padding(0, 0, 2, 0).Children(func() {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(3).Children(func() {
					ui.Text(c, "设备电量").FontSize(dashLabelSize).FontWeight(600).TextColor(titleCol).MaxLines(1)
					if hovered {
						ui.Icon(c, iconChevron).FontSize(10).TextColor(d.muted)
					}
				})
				ui.Text(c, subText).FontSize(dashDetailSZ).FontFeatures("tnum").
					TextColor(subCol).MaxLines(1).MaxWidth(leftW)
			})

			ui.Row(c).Shrink(0).Gap(ringGap).AlignItems(ui.Center).Children(func() {
				for _, e := range visible {
					dashPowerRingSlot(c, d, e)
				}
				if overflow > 0 {
					dashPowerOverflowSlot(c, d, overflow)
				}
			})
		})
		ui.Box(c).Grow(1)
		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
	})

	if cell.Clicked() {
		a.OpenDetail("power")
	}
}

// arcPath builds a smooth cubic-Bézier circular arc from startDeg to endDeg
// where 0° is 12 o'clock and angles increase clockwise. Negative sweeps draw
// counter-clockwise, allowing symmetric bottom-to-top left/right half rings.
func arcPath(cx, cy, r float32, startDeg, endDeg float64) *ui.Path {
	delta := endDeg - startDeg
	if math.Abs(delta) < 0.01 {
		return &ui.Path{}
	}
	steps := int(math.Ceil(math.Abs(delta) / 60.0))
	if steps < 1 {
		steps = 1
	}
	stepRad := (delta * math.Pi / 180.0) / float64(steps)
	startRad := startDeg * math.Pi / 180.0
	rf := float64(r)
	cxf, cyf := float64(cx), float64(cy)

	var p ui.Path
	x0 := cxf + rf*math.Sin(startRad)
	y0 := cyf - rf*math.Cos(startRad)
	p.MoveTo(float32(x0), float32(y0))

	alpha := (4.0 / 3.0) * math.Tan(stepRad/4.0)
	for i := 0; i < steps; i++ {
		t0 := startRad + float64(i)*stepRad
		t1 := t0 + stepRad
		s0, c0 := math.Sin(t0), math.Cos(t0)
		s1, c1 := math.Sin(t1), math.Cos(t1)

		p0x, p0y := cxf+rf*s0, cyf-rf*c0
		p3x, p3y := cxf+rf*s1, cyf-rf*c1
		// Derivative of (sin t, -cos t) is (cos t, sin t).
		c1x, c1y := p0x+alpha*rf*c0, p0y+alpha*rf*s0
		c2x, c2y := p3x-alpha*rf*c1, p3y-alpha*rf*s1
		p.CubeTo(float32(c1x), float32(c1y), float32(c2x), float32(c2y), float32(p3x), float32(p3y))
	}
	return &p
}

func splitSideColor(d dash, pct int, charging, present bool) (barCol, textCol ui.Color) {
	if !present {
		return d.muted, d.muted
	}
	sev := powerBatterySeverity(pct, charging, 10)
	switch sev {
	case core.SeverityCritical:
		return d.Danger, d.Danger
	case core.SeverityWarn:
		return d.Warning, d.Warning
	default:
		return d.mint, d.Text
	}
}

// drawSplitPowerRing splits one circular gauge into symmetric left and right
// half-rings separated at 12 and 6 o'clock: both arcs rise cleanly from bottom
// toward top so unequal left/right earbud drain stands out at a glance.
func drawSplitPowerRing(pt *ui.Painter, rect ui.Rect, d dash, e powerEntry, iconCol ui.Color, hovered bool) {
	cx := rect.X + rect.W/2
	cy := rect.Y + rect.H/2
	diam := min32(rect.W, rect.H)
	r := diam/2 - dashPowerRingStroke/2 - 0.5
	if r <= 2 {
		return
	}
	if hovered {
		pt.Fill(ui.Rect{X: cx - diam/2, Y: cy - diam/2, W: diam, H: diam}, d.well, diam/2)
	}

	const (
		leftStart  = 195.0 // 6 o'clock left
		leftEnd    = 345.0 // 12 o'clock left (+150° clockwise)
		rightStart = 165.0 // 6 o'clock right
		rightEnd   = 15.0  // 12 o'clock right (-150° counter-clockwise)
		sweep      = 150.0
	)

	// Quiet symmetric tracks for both halves.
	pt.StrokePath(arcPath(cx, cy, r, leftStart, leftEnd), dashPowerRingStroke, d.track)
	pt.StrokePath(arcPath(cx, cy, r, rightStart, rightEnd), dashPowerRingStroke, d.track)

	if e.hasLeft {
		fracL := clamp01(float64(e.leftPct) / 100)
		if fracL > 0.005 {
			colL, _ := splitSideColor(d, e.leftPct, e.leftCharging, true)
			pt.StrokePath(arcPath(cx, cy, r, leftStart, leftStart+sweep*fracL), dashPowerRingStroke, colL)
		}
	}
	if e.hasRight {
		fracR := clamp01(float64(e.rightPct) / 100)
		if fracR > 0.005 {
			colR, _ := splitSideColor(d, e.rightPct, e.rightCharging, true)
			pt.StrokePath(arcPath(cx, cy, r, rightStart, rightStart-sweep*fracR), dashPowerRingStroke, colR)
		}
	}

	if e.icon != nil {
		iconSize := float32(15)
		pt.Icon(e.icon, ui.Rect{
			X: cx - iconSize/2,
			Y: cy - iconSize/2,
			W: iconSize,
			H: iconSize,
		}, iconCol)
	}
}

func dashPowerRingSlot(c *ui.Context, d dash, e powerEntry) {
	barCol, valCol, iconCol := powerEntryColor(d, e)
	if !e.offline && e.severity == core.SeverityOK {
		iconCol = d.secondary
	}

	slot := ui.Column(c).Shrink(0).Width(dashPowerRingSlotW).AlignItems(ui.Center).Gap(3).
		Label(e.name).Tooltip(e.tooltip)
	ringHovered := slot.Hovered()

	if e.hasSplit && !e.offline {
		_, leftCol := splitSideColor(d, e.leftPct, e.leftCharging, e.hasLeft)
		_, rightCol := splitSideColor(d, e.rightPct, e.rightCharging, e.hasRight)
		leftTxt := "—"
		if e.hasLeft {
			leftTxt = fmt.Sprintf("%d", e.leftPct)
		}
		rightTxt := "—"
		if e.hasRight {
			rightTxt = fmt.Sprintf("%d", e.rightPct)
		}
		entry := e
		slot.Children(func() {
			ui.Box(c).Shrink(0).Size(dashPowerRingSize, dashPowerRingSize).Draw(func(pt *ui.Painter, rect ui.Rect) {
				drawSplitPowerRing(pt, rect, d, entry, iconCol, ringHovered)
			})
			ui.Row(c).Shrink(0).Height(15).Center().Children(func() {
				ui.RichText(c,
					ui.Span{Text: leftTxt, Size: 10.5, Weight: 600, Color: leftCol},
					ui.Span{Text: "/", Size: 9.5, Color: d.muted.Alpha(0.75)},
					ui.Span{Text: rightTxt, Size: 10.5, Weight: 600, Color: rightCol},
				).FontFeatures("tnum").MaxLines(1)
			})
		})
		return
	}

	frac := 0.0
	if !e.offline {
		frac = clamp01(float64(e.percent) / 100)
	}
	pctText := "—"
	if !e.offline {
		pctText = fmt.Sprintf("%d%%", e.percent)
	}
	slot.Children(func() {
		ui.Box(c).Shrink(0).Size(dashPowerRingSize, dashPowerRingSize).Draw(func(pt *ui.Painter, rect ui.Rect) {
			drawPowerRing(pt, rect, d, frac, barCol, e.icon, iconCol, ringHovered)
		})
		ui.Row(c).Shrink(0).Height(15).Center().Children(func() {
			ui.Text(c, pctText).FontSize(11).FontWeight(600).FontFeatures("tnum").
				TextColor(valCol).NoWrap()
		})
	})
}

func dashPowerOverflowSlot(c *ui.Context, d dash, more int) {
	ui.Column(c).Shrink(0).Width(dashPowerRingSlotW).AlignItems(ui.Center).Gap(3).
		Label(fmt.Sprintf("还有 %d 台设备", more)).Children(func() {
		ui.Box(c).Shrink(0).Size(dashPowerRingSize, dashPowerRingSize).Center().
			Draw(func(pt *ui.Painter, rect ui.Rect) {
				drawOverflowRing(pt, rect, d)
			}).Children(func() {
			ui.Text(c, fmt.Sprintf("+%d", more)).FontSize(11).FontWeight(600).
				FontFeatures("tnum").TextColor(d.secondary).NoWrap()
		})
		ui.Text(c, "更多").FontSize(11).TextColor(d.muted).NoWrap()
	})
}

func (a *App) detailPowerBody(c *ui.Context, d dash, snap core.Snapshot, devices []*app.Instance) {
	entries := collectPowerEntries(snap, devices)
	bat, hasBattery := snap.Reading("battery")

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(14).Children(func() {
		if len(entries) == 0 {
			dashSurface(c, d).Padding(16).Children(func() {
				ui.Text(c, "当前没有可用的设备电量信息").FontSize(12.5).TextColor(d.muted)
			})
			return
		}

		ui.Column(c).Shrink(0).Gap(6).Children(func() {
			detailSectionLabel(c, d, fmt.Sprintf("全部设备（%d）", len(entries)))
			dashSurface(c, d).Clip().Children(func() {
				for i, e := range entries {
					if i > 0 {
						ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
					}
					a.detailPowerRow(c, d, e)
				}
			})
		})

		if hasBattery && a.OnSetPowerPlan != nil {
			a.detailPowerPlanCard(c, d)
		}

		if hasBattery && len(bat.Details) > 0 {
			a.detailFactsCard(c, d, "本机电池", bat.Details)
		}
	})
}

func (a *App) detailPowerRow(c *ui.Context, d dash, e powerEntry) {
	barCol, _, iconCol := powerEntryColor(d, e)
	pctCol := barCol
	if e.severity == core.SeverityOK && !e.offline && d.mintText != ui.Transparent {
		pctCol = d.mintText
	}
	frac := 0.0
	if !e.offline {
		frac = clamp01(float64(e.percent) / 100)
	}

	row := ui.Column(c).Shrink(0).Padding(12, 16).Gap(7).
		Label("查看" + e.name + "电量详情")
	hovered := row.Hovered()
	if e.target != "" {
		row.Tooltip("点击查看 " + e.name + " 历史趋势与详情")
		if hovered {
			row.Background(d.rowHover)
		}
	}
	row.Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Row(c).Grow(1).Shrink(1).Basis(0).AlignItems(ui.Center).Gap(7).Children(func() {
				if e.icon != nil {
					ui.Icon(c, e.icon).FontSize(13.5).TextColor(iconCol)
				}
				ui.Text(c, e.name).FontSize(13).FontWeight(600).TextColor(d.Text).
					MaxLines(1).Grow(1).Shrink(1).Basis(0)
			})
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(5).Children(func() {
				pctText := "—"
				if !e.offline {
					pctText = fmt.Sprintf("%d%%", e.percent)
				}
				ui.Text(c, pctText).FontSize(13.5).FontWeight(700).FontFeatures("tnum").
					TextColor(pctCol).NoWrap()
				if e.target != "" {
					chevCol := d.muted
					if hovered {
						chevCol = d.Text
					}
					ui.Icon(c, iconChevron).FontSize(12).TextColor(chevCol)
				}
			})
		})
		subLine := e.detailLine
		if e.hasSplit && !e.offline {
			detailPowerSplitBars(c, d, e)
			subLine = e.badge
		} else {
			ui.Box(c).Shrink(0).Height(8).Draw(func(pt *ui.Painter, rect ui.Rect) {
				drawTickedMeter(pt, rect, d, frac, barCol)
			})
		}
		if subLine != "" {
			ui.Text(c, subLine).FontSize(11.5).FontFeatures("tnum").
				TextColor(d.muted).MaxLines(1)
		}
	})
	if e.target != "" && row.Clicked() {
		a.openSubDetail(e.target, "power")
	}
}

func detailPowerSplitBars(c *ui.Context, d dash, e powerEntry) {
	type subCell struct {
		label    string
		pct      int
		charging bool
		present  bool
	}
	cells := []subCell{
		{label: "左耳", pct: e.leftPct, charging: e.leftCharging, present: e.hasLeft},
		{label: "右耳", pct: e.rightPct, charging: e.rightCharging, present: e.hasRight},
	}
	if e.hasCase {
		cells = append(cells, subCell{label: "充电盒", pct: e.casePct, charging: e.caseCharging, present: true})
	}
	ui.Row(c).Shrink(0).Gap(12).Children(func() {
		for _, sc := range cells {
			barCol, _ := splitSideColor(d, sc.pct, sc.charging, sc.present)
			valCol := barCol
			if sc.present && barCol == d.mint && d.mintText != ui.Transparent {
				valCol = d.mintText
			}
			valTxt := "—"
			frac := 0.0
			if sc.present {
				valTxt = fmt.Sprintf("%d%%", sc.pct)
				if sc.charging {
					valTxt += " ⚡"
				}
				frac = clamp01(float64(sc.pct) / 100)
			}
			f := frac
			bc := barCol
			ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(4).Children(func() {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(4).Children(func() {
					ui.Text(c, sc.label).FontSize(11.5).TextColor(d.secondary).NoWrap()
					ui.Text(c, valTxt).FontSize(11.5).FontWeight(600).FontFeatures("tnum").TextColor(valCol).NoWrap()
				})
				ui.Box(c).Shrink(0).Height(6).Draw(func(pt *ui.Painter, rect ui.Rect) {
					drawBar(pt, rect, d.track, f, bc)
				})
			})
		}
	})
}
