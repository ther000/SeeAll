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
	dashPowerPadTop    = 8
	dashPowerPadBottom = 9
	dashPowerPadX      = 12
	dashPowerHeaderH   = 18
	dashPowerHeadGap   = 6
	dashPowerSlotH     = 45
	dashPowerRowGap    = 8
	dashPowerColGap    = 18
)

// powerEntry is one device's battery status rendered inside the unified
// dashboard power card and its drill-down detail screen.
type powerEntry struct {
	name       string
	icon       *ui.SVG
	percent    int
	offline    bool
	severity   core.Severity
	badge      string
	aside      string
	detail     string
	detailLine string
	tooltip    string
	target     string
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
				out = append(out, powerEntry{
					name:       name,
					icon:       devIcon,
					percent:    pct,
					severity:   sev,
					badge:      link,
					detail:     p.Detail,
					detailLine: line,
					tooltip:    tip,
					target:     target,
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

// dashPowerCardHeight predicts the exact DIP height of the unified power card
// so the process table below fills the remaining viewport cleanly.
func dashPowerCardHeight(count int) int {
	if count <= 0 {
		return 0
	}
	rows := 1
	if count > 1 {
		rows = (count + 1) / 2
	}
	return dashPowerPadTop + dashPowerHeaderH + dashPowerHeadGap +
		rows*dashPowerSlotH + (rows-1)*dashPowerRowGap + dashPowerPadBottom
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

// dashPowerCard renders every device's battery inside one unified full-width
// glass card, preserving identical horizontal bar lengths across 2 columns so
// charge levels compare honestly at a glance.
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

	card := dashSurface(c, d).Width(width).
		Padding(dashPowerPadTop, dashPowerPadX, dashPowerPadBottom, dashPowerPadX).
		Gap(dashPowerHeadGap).
		Label("查看设备电量详情").
		Tooltip(strings.Join(tipLines, "\n"))
	hovered := card.Hovered()
	if hovered {
		card.Background(d.cardHover)
	}

	alert, hasAlert := powerWorstAlert(entries)
	innerW := max32(width-2*dashPowerPadX, 16)

	card.Children(func() {
		ui.Row(c).Shrink(0).Height(dashPowerHeaderH).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
			ui.Row(c).Shrink(1).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Text(c, "设备电量").FontSize(dashLabelSize).FontWeight(600).TextColor(d.Text).NoWrap()
				if hovered {
					ui.Icon(c, iconChevron).FontSize(10).TextColor(d.muted)
				}
			})
			if hasAlert {
				note := fmt.Sprintf("%s %d%%", alert.name, alert.percent)
				dashBadge(c, d, note, width, alert.severity)
			}
		})

		if len(entries) == 1 {
			dashPowerSlot(c, d, entries[0], innerW)
			return
		}

		colW := max32((innerW-dashPowerColGap)/2, 16)
		ui.Column(c).Shrink(0).Gap(dashPowerRowGap).Children(func() {
			for i := 0; i < len(entries); i += 2 {
				row := entries[i:min(i+2, len(entries))]
				ui.Row(c).Shrink(0).Gap(dashPowerColGap).AlignItems(ui.Start).Children(func() {
					dashPowerSlot(c, d, row[0], colW)
					if len(row) == 2 {
						dashPowerSlot(c, d, row[1], colW)
					} else {
						ui.Box(c).Shrink(0).Width(colW).Height(dashPowerSlotH)
					}
				})
			}
		})
	})

	if card.Clicked() {
		a.OpenDetail("power")
	}
}

func dashPowerSlot(c *ui.Context, d dash, e powerEntry, width float32) {
	barCol, valCol, iconCol := powerEntryColor(d, e)
	nameCol := d.Text
	if e.offline {
		nameCol = d.muted
	} else if e.severity == core.SeverityCritical {
		nameCol = d.Danger
	} else if e.severity == core.SeverityWarn {
		nameCol = d.Warning
	}

	frac := 0.0
	if !e.offline {
		frac = clamp01(float64(e.percent) / 100)
	}

	ui.Column(c).Shrink(0).Width(width).Height(dashPowerSlotH).Gap(2).Children(func() {
		ui.Row(c).Shrink(0).Height(19).AlignItems(ui.Baseline).Justify(ui.SpaceBetween).Gap(6).Children(func() {
			nameCap := max32(width-48, 24)
			ui.Row(c).Shrink(1).MaxWidth(nameCap).AlignItems(ui.Center).Gap(5).Children(func() {
				if e.icon != nil {
					ui.Icon(c, e.icon).FontSize(11.5).TextColor(iconCol)
				}
				ui.Text(c, e.name).FontSize(12).FontWeight(600).TextColor(nameCol).
					MaxLines(1).MaxWidth(max32(nameCap-17, 16))
			})
			if e.offline {
				ui.Text(c, "—").FontSize(16.5).FontWeight(400).TextColor(d.muted).NoWrap()
			} else {
				dashBigPairColor(c, d, 16.5, fmt.Sprintf("%d", e.percent), "%", valCol)
			}
		})

		ui.Box(c).Shrink(0).Height(9).Draw(func(pt *ui.Painter, rect ui.Rect) {
			drawTickedMeter(pt, rect, d, frac, barCol)
		})

		dashDeviceSubRow(c, d, e.badge, e.aside, e.detail, width)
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
		ui.Box(c).Shrink(0).Height(8).Draw(func(pt *ui.Painter, rect ui.Rect) {
			drawTickedMeter(pt, rect, d, frac, barCol)
		})
		if e.detailLine != "" {
			ui.Text(c, e.detailLine).FontSize(11.5).FontFeatures("tnum").
				TextColor(d.muted).MaxLines(1)
		}
	})
	if e.target != "" && row.Clicked() {
		a.openSubDetail(e.target, "power")
	}
}
