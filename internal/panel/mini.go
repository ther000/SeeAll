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
	label    string
	value    string
	tooltip  string
	valColor ui.Color
	steady   bool
	relative bool
	warn     bool
	crit     bool
	pct      float64
	current  float64
	history  []float64
}

// miniBar renders the translucent floating HUD strip (368×38 DIP) in the same
// glass-and-waveform language as the main panel: 5 compact segments with crisp
// 12-bar waveforms for live metrics, quiet mint bars for battery/peripherals,
// and an expand control pinned on the right.
func (a *App) miniBar(c *ui.Context, d dash, instances []*app.Instance) {
	machine, devices := dashSplit(instances)
	var snap core.Snapshot
	if machine != nil {
		snap = machine.Snapshot()
	}
	metrics := miniMetrics(d, a.Host.MiniPreset(), machine, snap, devices)

	bgTop, bgBot := d.canvasTop, d.canvasBot
	rim := d.glassBorder
	if !d.transparentBg {
		rim = d.hairline
	}

	bar := ui.Row(c).Fill().AlignItems(ui.Center).Padding(0, 6, 0, 10).Gap(4).
		Gradient(bgTop, bgBot, 165).
		Border(1, rim)
	bar.Children(func() {
		drag := ui.Row(c).Grow(1).Shrink(1).Basis(0).FillHeight().Clip().
			AlignItems(ui.Center).Gap(7).DragWindow().
			Tooltip("按住拖动悬浮条到任意位置")
		drag.Children(func() {
			for _, m := range metrics {
				seg := ui.Column(c).Grow(1).Shrink(1).Basis(0).Justify(ui.Center).Gap(3).Clip()
				if m.tooltip != "" {
					seg.Tooltip(m.tooltip)
				}
				seg.Children(func() {
					ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Justify(ui.SpaceBetween).Gap(2).Children(func() {
						lblCol := d.muted
						if m.crit {
							lblCol = d.Danger
						} else if m.warn {
							lblCol = d.Warning
						}
						ui.Text(c, m.label).FontSize(9.5).FontWeight(500).TextColor(lblCol).NoWrap()
						ui.Text(c, m.value).FontSize(11).FontWeight(600).
							LetterSpacing(-0.2).FontFeatures("tnum").
							TextColor(m.valColor).NoWrap()
					})
					mm := m
					ui.Box(c).Shrink(0).Height(9).Draw(func(pt *ui.Painter, rect ui.Rect) {
						if mm.steady {
							fill := d.mint
							if mm.crit {
								fill = d.Danger
							} else if mm.warn {
								fill = d.Warning
							}
							drawBar(pt, rect, d.track, mm.pct, fill)
							return
						}
						drawWaveformBars(pt, rect, d, mm.history, mm.current, 12, mm.relative, mm.warn, mm.crit, false)
					})
				})
			}
		})

		ui.Box(c).Shrink(0).Width(1).Height(16).Background(d.hairline)

		if dashIconButton(c, d, expandLabel, "展开完整面板（Ctrl+M）", iconExpand, false).Clicked() {
			a.SetMini(false)
		}
	})
}

func miniShortLabel(id string) string {
	switch id {
	case "cpu":
		return "CPU"
	case "gpu":
		return "GPU"
	case "mem":
		return "内存"
	case "net":
		return "网络"
	case "temp":
		return "温度"
	case "battery":
		return "电池"
	}
	return strings.ToUpper(id)
}

func miniMetrics(d dash, preset string, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) []miniMetric {
	out := make([]miniMetric, 0, 5)
	historyOf := func(id string) []float64 {
		if machine == nil {
			return nil
		}
		return machine.History(id)
	}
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
			label:    miniShortLabel(r.ID),
			value:    v,
			tooltip:  miniReadingTooltip(r),
			valColor: miniValueColor(d, r.Severity),
			steady:   r.ID == "battery",
			relative: r.ID == "net",
			warn:     r.Severity == core.SeverityWarn,
			crit:     r.Severity == core.SeverityCritical,
			pct:      clamp01(r.Value / 100),
			current:  r.Value,
			history:  historyOf(r.ID),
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
				label:    "下载",
				value:    "↓" + miniRate(r),
				tooltip:  "下载 " + r.Format(),
				valColor: d.Text,
				relative: true,
				current:  r.Value,
				history:  historyOf("net"),
			})
			if r.HasSecondary {
				upText := miniRate(core.Reading{Value: r.SecondaryValue})
				upTip := "上传 " + core.FormatBytes(r.SecondaryValue) + "/s"
				out = append(out, miniMetric{
					label:    "上传",
					value:    "↑" + upText,
					tooltip:  upTip,
					valColor: d.Text,
					relative: true,
					current:  r.SecondaryValue,
				})
			} else if up := miniUploadToken(r); up != "" {
				out = append(out, miniMetric{
					label:    "上传",
					value:    "↑" + up,
					tooltip:  r.Detail,
					valColor: d.Text,
					relative: true,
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
		label := in.Name
		if in.PluginID == "bluetooth" && len(snap.Peripherals) > 0 && snap.Peripherals[0].Kind == "headphones" {
			label = "耳机"
		}
		tip := label + " " + miniPercent(r)
		if snap.Title != "" {
			tip = snap.Title + " · " + miniPercent(r)
		}
		return miniMetric{
			label:    label,
			value:    miniPercent(r),
			tooltip:  tip,
			valColor: miniValueColor(d, r.Severity),
			steady:   true,
			warn:     r.Severity == core.SeverityWarn,
			crit:     r.Severity == core.SeverityCritical,
			pct:      clamp01(r.Value / 100),
			current:  r.Value,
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
	case b <= 0:
		return "0"
	case b < 1024:
		return "<1K"
	case b < 1024*1024:
		return fmt.Sprintf("%.0fK", math.Round(b/1024))
	case b < 10*1024*1024:
		return fmt.Sprintf("%.1fM", b/(1024*1024))
	case b < 1024*1024*1024:
		return fmt.Sprintf("%.0fM", math.Round(b/(1024*1024)))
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
