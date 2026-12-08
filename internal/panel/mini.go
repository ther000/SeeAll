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
	miniLabel   = "迷你悬浮条"
	expandLabel = "展开面板"
)

const dashMiniButtonWidth = 420

type miniMetric struct {
	icon     *ui.SVG
	value    string
	tooltip  string
	color    ui.Color
	valColor ui.Color
}

// miniBar renders a clean Apple-native floating HUD strip in either light or
// dark appearance: crisp monochrome icons, restrained semantic highlights
// (green for battery, orange/red for alerts), and bold tabular numbers.
func (a *App) miniBar(c *ui.Context, d dash, instances []*app.Instance) {
	machine, devices := dashSplit(instances)
	var snap core.Snapshot
	if machine != nil {
		snap = machine.Snapshot()
	}
	metrics := miniMetrics(d, a.Host.MiniPreset(), snap, devices)

	bgTop, bgBot := ui.Hex("#ffffff"), ui.Hex("#f5f5f9")
	rim := ui.RGBA(60, 60, 67, 0.14)
	if d.Dark {
		bgTop, bgBot = ui.Hex("#2e2e30"), ui.Hex("#242426")
		rim = ui.RGBA(255, 255, 255, 0.11)
	}

	bar := ui.Row(c).Fill().AlignItems(ui.Center).Padding(0, 6, 0, 8).Gap(6).
		Gradient(bgTop, bgBot, 180).
		Border(1, rim)
	bar.Children(func() {
		drag := ui.Row(c).Grow(1).Shrink(1).Basis(0).FillHeight().Clip().
			AlignItems(ui.Center).Gap(7).DragWindow().
			Tooltip("按住拖动悬浮条到任意位置")
		gripCol := d.muted.Alpha(0.45)
		if drag.Hovered() {
			gripCol = d.secondary
		}
		drag.Children(func() {
			ui.Icon(c, iconGrip).FontSize(11).TextColor(gripCol)
			ui.Row(c).Grow(1).Shrink(1).Basis(0).AlignItems(ui.Center).
				Justify(ui.SpaceBetween).Padding(0, 4, 0, 1).Children(func() {
				for i, m := range metrics {
					if i > 0 {
						ui.Box(c).Shrink(0).Width(1).Height(11).Background(d.hairline)
					}
					item := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(4)
					if m.tooltip != "" {
						item.Tooltip(m.tooltip)
					}
					item.Children(func() {
						ui.Icon(c, m.icon).FontSize(12.5).TextColor(m.color)
						ui.Text(c, m.value).FontSize(12.5).FontWeight(700).
							LetterSpacing(-0.2).FontFeatures("tnum").
							TextColor(m.valColor).NoWrap()
					})
				}
			})
		})

		ui.Box(c).Shrink(0).Width(1).Height(16).Background(d.hairline)

		if dashIconButton(c, d, expandLabel, "展开完整面板（Ctrl+M）", iconExpand, false).Clicked() {
			a.SetMini(false)
		}
	})
}

func miniIconColor(d dash, r core.Reading) ui.Color {
	switch r.Severity {
	case core.SeverityCritical:
		return d.Danger
	case core.SeverityWarn:
		return d.Warning
	}
	if r.ID == "battery" {
		return d.mint
	}
	return d.muted
}

func miniMetrics(d dash, preset string, snap core.Snapshot, devices []*app.Instance) []miniMetric {
	out := make([]miniMetric, 0, 5)
	addReading := func(id string, fmtVal func(core.Reading) string) bool {
		r, ok := snap.Reading(id)
		if !ok || r.Severity == core.SeverityOffline {
			return false
		}
		v := fmtVal(r)
		if v == "" {
			return false
		}
		out = append(out, miniMetric{
			icon:     dashIcon(r.ID),
			value:    v,
			tooltip:  miniReadingTooltip(r),
			color:    miniIconColor(d, r),
			valColor: miniValueColor(d, r.Severity),
		})
		return true
	}
	addDeviceOrTail := func(fallbackID string, fmtFallback func(core.Reading) string) {
		if m, ok := miniDeviceMetric(d, devices); ok {
			out = append(out, m)
		} else if !addReading("battery", miniPercent) && fallbackID != "" {
			addReading(fallbackID, fmtFallback)
		}
	}

	switch preset {
	case app.MiniGaming:
		addReading("cpu", miniPercent)
		addReading("gpu", miniPercent)
		if !addReading("temp", miniTemp) {
			addDeviceOrTail("", nil)
		}
		addReading("mem", miniPercent)
		addReading("net", miniRate)
	case app.MiniNetwork:
		if r, ok := snap.Reading("net"); ok && r.Severity != core.SeverityOffline {
			out = append(out, miniMetric{
				icon:     iconNet,
				value:    "↓" + miniRate(r),
				tooltip:  "下载 " + r.Format(),
				color:    d.Accent,
				valColor: d.Text,
			})
			if r.HasSecondary {
				upText := miniRate(core.Reading{Value: r.SecondaryValue})
				upTip := "上传 " + core.FormatBytes(r.SecondaryValue) + "/s"
				out = append(out, miniMetric{
					icon:     iconNet,
					value:    "↑" + upText,
					tooltip:  upTip,
					color:    d.muted,
					valColor: d.Text,
				})
			} else if up := miniUploadToken(r); up != "" {
				out = append(out, miniMetric{
					icon:     iconNet,
					value:    "↑" + up,
					tooltip:  r.Detail,
					color:    d.muted,
					valColor: d.Text,
				})
			}
		}
		addReading("cpu", miniPercent)
		addReading("mem", miniPercent)
		addDeviceOrTail("temp", miniTemp)
	default: // app.MiniBalanced
		addReading("cpu", miniPercent)
		addReading("gpu", miniPercent)
		addReading("mem", miniPercent)
		addReading("net", miniRate)
		addDeviceOrTail("temp", miniTemp)
	}
	return out
}

func miniUploadToken(r core.Reading) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Detail), "上传"))
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.TrimSuffix(s, "/s")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "GB", "G")
	s = strings.ReplaceAll(s, "MB", "M")
	s = strings.ReplaceAll(s, "KB", "K")
	if strings.HasSuffix(s, "B") {
		if s == "0B" {
			return "0"
		}
		return "<1K"
	}
	return s
}

func miniDeviceMetric(d dash, devices []*app.Instance) (miniMetric, bool) {
	for _, in := range devices {
		snap := in.Snapshot()
		if snap.Status == core.StatusOffline || len(snap.Readings) == 0 {
			continue
		}
		r, ok := snap.Reading("battery")
		if !ok {
			continue
		}
		tip := in.Name + " " + miniPercent(r)
		if snap.Title != "" {
			tip = snap.Title + " · " + miniPercent(r)
		}
		return miniMetric{
			icon:     iconFor(in.Manifest().Icon),
			value:    miniPercent(r),
			tooltip:  tip,
			color:    miniIconColor(d, r),
			valColor: miniValueColor(d, r.Severity),
		}, true
	}
	return miniMetric{}, false
}

func miniValueColor(d dash, sev core.Severity) ui.Color {
	switch sev {
	case core.SeverityCritical:
		return d.Danger
	case core.SeverityWarn:
		return d.Warning
	default:
		return d.Text
	}
}

func miniPercent(r core.Reading) string {
	return fmt.Sprintf("%.0f%%", math.Round(r.Value))
}

func miniTemp(r core.Reading) string {
	return fmt.Sprintf("%.0f°", math.Round(r.Value))
}

func miniRate(r core.Reading) string {
	b := r.Value
	if b <= 0 && r.Text != "" {
		s := strings.TrimSpace(r.Text)
		s = strings.TrimSuffix(s, "/s")
		s = strings.TrimSuffix(s, "B")
		s = strings.ReplaceAll(s, " ", "")
		return s
	}
	switch {
	case b < 1024:
		return "<1K"
	case b < 999.5*1024:
		return fmt.Sprintf("%.0fK", math.Round(b/1024))
	case b < 999.5*1024*1024:
		v := b / (1024 * 1024)
		if v >= 9.95 {
			return fmt.Sprintf("%.0fM", math.Round(v))
		}
		return fmt.Sprintf("%.1fM", v)
	default:
		return fmt.Sprintf("%.1fG", b/(1024*1024*1024))
	}
}

func miniReadingTooltip(r core.Reading) string {
	parts := []string{r.Label + " " + r.Format()}
	if r.Badge != "" {
		parts = append(parts, r.Badge)
	}
	if r.Detail != "" {
		parts = append(parts, r.Detail)
	}
	return strings.Join(parts, " · ")
}
