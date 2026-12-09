package panel

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

func (a *App) dashDetailView(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	if a.detailTarget == "procs" {
		a.detailHeader(c, d, iconCPU, "全部进程", fmt.Sprintf("%d 项", len(snap.Processes)), core.SeverityNone, d.Accent)
		a.dashPage(c, func() {
			a.detailProcsBody(c, d, snap.Processes)
		})
		return
	}

	if a.detailTarget == "power" {
		entries := collectPowerEntries(snap, devices)
		badge := ""
		sev := core.SeverityNone
		accent := d.mint
		if alert, ok := powerWorstAlert(entries); ok {
			badge = fmt.Sprintf("%s %d%%", alert.name, alert.percent)
			sev = alert.severity
			if sev == core.SeverityCritical {
				accent = d.Danger
			} else {
				accent = d.Warning
			}
		}
		a.detailHeader(c, d, iconBattery, "设备电量", badge, sev, accent)
		a.dashPage(c, func() {
			a.detailPowerBody(c, d, snap, devices)
		})
		return
	}

	if id, ok := strings.CutPrefix(a.detailTarget, "reading:"); ok {
		r, found := snap.Reading(id)
		if !found {
			a.CloseDetail()
			a.dashHeader(c, d, snap, devices)
			a.dashPage(c, func() { a.dashBody(c, d, machine, snap, devices) })
			return
		}
		a.detailHeader(c, d, dashIcon(r.ID), r.Label, r.Badge, r.Severity, dashColor(d, r))
		a.dashPage(c, func() {
			a.readingDetailBody(c, d, machine, snap, r)
		})
		return
	}

	if id, ok := strings.CutPrefix(a.detailTarget, "device:"); ok {
		var dev *app.Instance
		for _, in := range devices {
			if in.ID == id {
				dev = in
				break
			}
		}
		if dev == nil {
			a.CloseDetail()
			a.dashHeader(c, d, snap, devices)
			a.dashPage(c, func() { a.dashBody(c, d, machine, snap, devices) })
			return
		}
		dsnap := dev.Snapshot()
		primary, reported := dsnap.Lead()
		sev := primary.Severity
		if !reported || dsnap.Status == core.StatusOffline {
			sev = core.SeverityOffline
		}
		styled := primary
		styled.Severity = sev
		accent := dashColor(d, styled)
		if !reported || dsnap.Status == core.StatusOffline {
			accent = d.muted
		}
		a.detailHeader(c, d, iconFor(dev.Manifest().Icon), dev.Name, dashDeviceBadge(dsnap), sev, accent)
		a.dashPage(c, func() {
			a.deviceDetailBody(c, d, dev, dsnap, styled, reported)
		})
		return
	}

	a.CloseDetail()
	a.dashHeader(c, d, snap, devices)
	a.dashPage(c, func() { a.dashBody(c, d, machine, snap, devices) })
}

func (a *App) detailHeader(c *ui.Context, d dash, icon *ui.SVG, title, badge string, sev core.Severity, accent ui.Color) {
	a.dashNavHeader(c, d, icon, accent, title, badge, sev, a.CloseDetail)
}

func detailSectionLabel(c *ui.Context, d dash, title string) {
	ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(d.muted).
		Padding(2, 4, 0, 4).NoWrap()
}

func (a *App) readingDetailBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, r core.Reading) {
	accent := dashColor(d, r)
	history := []float64(nil)
	if in != nil {
		history = in.History(r.ID)
	}
	hasTrend := len(history) >= 2 && r.ID != "disk"
	val, unit := dashValue(r)
	sub := dashDetail(snap, r)

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(14).Children(func() {
		if hasTrend {
			detailHeroTrendCard(c, d, r, val, unit, sub, history, accent)
		} else {
			dashSurface(c, d).Padding(16).Gap(10).Children(func() {
				detailHeroValue(c, d, val, unit, sub)
				if r.ID == "disk" {
					if used, ok := usedFraction(r); ok {
						ui.Box(c).Shrink(0).Height(10).Draw(func(pt *ui.Painter, rect ui.Rect) {
							drawTickedMeter(pt, rect, d, used, accent)
						})
					}
				} else if r.ID == "battery" || r.ID == "temp" {
					ui.Box(c).Shrink(0).Height(10).Draw(func(pt *ui.Painter, rect ui.Rect) {
						drawTickedMeter(pt, rect, d, clamp01(r.Value/100), accent)
					})
				}
			})
		}

		if r.ID == "disk" && len(snap.Volumes) > 0 {
			a.detailVolumesCard(c, d, snap.Volumes)
		}

		if (r.ID == "cpu" || r.ID == "battery") && a.OnSetPowerPlan != nil {
			a.detailPowerPlanCard(c, d)
		}

		if r.ID == "net" {
			if snap.HasDailyTraffic {
				a.detailDailyTrafficCard(c, d, snap)
			}
			a.detailNetDiagCard(c, d)
			a.detailNetInboundCard(c, d)
			a.detailNetPortsCard(c, d)
		}

		if len(r.Details) > 0 {
			a.detailFactsCard(c, d, "详细指标", r.Details)
		}
	})
}

func (a *App) deviceDetailBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, primary core.Reading, reported bool) {
	if len(snap.Servers) > 0 {
		a.detailServersBody(c, d, in, snap)
		return
	}
	if in.PluginID == "docker" {
		a.detailDockerBody(c, d, in, snap)
		return
	}
	if in.PluginID == "ai" {
		a.detailAIBody(c, d, in, snap)
		return
	}
	if in.PluginID == "phoneaudio" {
		a.detailPhoneAudioBody(c, d, in, snap)
		return
	}
	accent := dashColor(d, primary)
	if !reported || snap.Status == core.StatusOffline {
		accent = d.muted
	}
	history := in.History(primary.ID)
	val, unit := "—", ""
	if reported {
		val, unit = dashValue(primary)
	}
	sub := snap.Title
	if sub == "" {
		sub = snap.Subtitle
	}

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(14).Children(func() {
		if len(history) >= 2 && reported {
			detailHeroTrendCard(c, d, primary, val, unit, sub, history, accent)
		} else {
			dashSurface(c, d).Padding(16).Gap(10).Children(func() {
				detailHeroValue(c, d, val, unit, sub)
				if reported && primary.Unit == core.UnitPercent {
					ui.Box(c).Shrink(0).Height(10).Draw(func(pt *ui.Painter, rect ui.Rect) {
						drawTickedMeter(pt, rect, d, clamp01(primary.Value/100), accent)
					})
				}
			})
		}

		if len(snap.Peripherals) > 0 {
			detailPeripheralsCard(c, d, snap.Peripherals)
		}

		if in.PluginID == "services" {
			a.detailServicesCard(c, d, snap.Readings)
			return
		}

		var facts []core.Fact
		for _, r := range snap.Readings {
			if text := r.Format(); text != "" {
				lbl := r.Label
				if lbl == "" {
					lbl = r.ID
				}
				facts = append(facts, core.Fact{Label: lbl, Value: text})
			}
		}
		if len(facts) > 0 {
			a.detailFactsCard(c, d, "设备状态", facts)
		}
	})
}

func detailHeroValue(c *ui.Context, d dash, val, unit, sub string) {
	gap := float32(1)
	if unit != "" && unit != "%" && !strings.HasPrefix(unit, "°") {
		gap = 3
	}
	ui.Column(c).Shrink(0).Gap(3).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(gap).Children(func() {
			ui.Text(c, val).FontSize(38).FontWeight(400).LetterSpacing(-1.0).
				FontFeatures("tnum").TextColor(d.Text).NoWrap()
			if unit != "" {
				ui.Text(c, unit).FontSize(15).FontWeight(400).TextColor(d.muted).NoWrap()
			}
		})
		if sub != "" {
			ui.Text(c, sub).FontSize(12.5).TextColor(d.secondary).Wrap()
		}
	})
}

func detailHeroTrendCard(c *ui.Context, d dash, r core.Reading, val, unit, sub string, history []float64, accent ui.Color) {
	cur := r.Value
	peak, avg := seriesStats(history)
	if cur > peak {
		peak = cur
	}
	curText := formatSeriesValue(r, cur)
	if r.ID == "net" && cur == 0 && r.Text != "" {
		curText = r.Text
	}
	lo, hi := detailChartRange(r, history)

	dashSurface(c, d).Padding(16).Gap(14).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Start).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			detailHeroValue(c, d, val, unit, sub)
			ui.Column(c).Shrink(0).AlignItems(ui.End).Gap(2).Padding(4, 0, 0, 0).Children(func() {
				ui.Text(c, "近期趋势").FontSize(12).FontWeight(600).TextColor(d.secondary).NoWrap()
				ui.Text(c, fmt.Sprintf("最近 %d 个样本", len(history))).FontSize(11).
					FontFeatures("tnum").TextColor(d.muted).NoWrap()
			})
		})

		detailChartPlot(c, d, r, history, accent, lo, hi)

		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)

		ui.Row(c).Shrink(0).AlignItems(ui.Stretch).Children(func() {
			detailStatCol(c, d, "当前", curText, accent)
			ui.Box(c).Shrink(0).Width(1).MarginY(4).Background(d.hairline)
			detailStatCol(c, d, "峰值", formatSeriesValue(r, peak), d.Text)
			ui.Box(c).Shrink(0).Width(1).MarginY(4).Background(d.hairline)
			detailStatCol(c, d, "均值", formatSeriesValue(r, avg), d.Text)
		})
	})
}

func detailChartCard(c *ui.Context, d dash, r core.Reading, history []float64, accent ui.Color) {
	cur := r.Value
	peak, avg := seriesStats(history)
	if cur > peak {
		peak = cur
	}
	curText := formatSeriesValue(r, cur)
	if r.ID == "net" && cur == 0 && r.Text != "" {
		curText = r.Text
	}
	lo, hi := detailChartRange(r, history)

	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 4).Children(func() {
			ui.Text(c, "近期趋势").FontSize(12).FontWeight(600).TextColor(d.muted)
			ui.Text(c, fmt.Sprintf("最近 %d 个样本", len(history))).FontSize(11).
				FontFeatures("tnum").TextColor(d.muted)
		})
		dashSurface(c, d).Padding(16).Gap(12).Children(func() {
			detailChartPlot(c, d, r, history, accent, lo, hi)
			ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
			ui.Row(c).Shrink(0).AlignItems(ui.Stretch).Children(func() {
				detailStatCol(c, d, "当前", curText, accent)
				ui.Box(c).Shrink(0).Width(1).MarginY(4).Background(d.hairline)
				detailStatCol(c, d, "峰值", formatSeriesValue(r, peak), d.Text)
				ui.Box(c).Shrink(0).Width(1).MarginY(4).Background(d.hairline)
				detailStatCol(c, d, "均值", formatSeriesValue(r, avg), d.Text)
			})
		})
	})
}

func detailChartPlot(c *ui.Context, d dash, r core.Reading, history []float64, accent ui.Color, lo, hi float64) {
	topLabel := formatSeriesValue(r, hi)
	midLabel := formatSeriesValue(r, (lo+hi)/2)
	ui.Column(c).Shrink(0).Gap(4).Children(func() {
		ui.Box(c).Shrink(0).Height(124).Draw(func(pt *ui.Painter, outer ui.Rect) {
			rect := ui.Rect{
				X: outer.X,
				Y: outer.Y + 12,
				W: outer.W,
				H: max32(outer.H-14, 4),
			}
			// 50% dashed guide + bottom baseline.
			midY := rect.Y + rect.H*0.5
			for x := rect.X; x < rect.X+rect.W; x += 6 {
				segW := min32(3, rect.X+rect.W-x)
				pt.Fill(ui.Rect{X: x, Y: midY, W: segW, H: 1}, d.waveMid, 0)
			}
			pt.Fill(ui.Rect{X: rect.X, Y: rect.Y + rect.H - 1, W: rect.W, H: 1}, d.waveBase, 0)
			pt.Text(rect.X, rect.Y-11, topLabel, 10, d.muted.Alpha(0.80))
			pt.Text(rect.X, midY-11, midLabel, 10, d.muted.Alpha(0.70))

			const bars = 60
			samples := downsampleMax(history, r.Value, bars)
			if len(samples) == 0 || rect.W <= 4 {
				return
			}
			span := hi - lo
			if span <= 1e-9 {
				span = 1
			}
			gap := float32(2.0)
			bw := (rect.W - gap*float32(bars-1)) / float32(bars)
			if bw < 1.2 {
				bw = 1.2
				gap = max32(0, (rect.W-bw*float32(bars))/float32(bars-1))
			}
			rad := min32(bw*0.35, 1.4)
			offset := bars - len(samples)
			barCol := accent
			if r.Severity != core.SeverityWarn && r.Severity != core.SeverityCritical && r.ID != "battery" {
				barCol = d.Accent
			}
			usableH := max32(rect.H-3, 4)
			for i, v := range samples {
				frac := clamp01((v - lo) / span)
				h := max32(3, float32(frac)*usableH)
				x := rect.X + float32(offset+i)*(bw+gap)
				y := rect.Y + rect.H - 1 - h
				alpha := float32(0.28) + 0.58*float32(frac)
				if i == len(samples)-1 {
					alpha = 0.96
				}
				pt.Fill(ui.Rect{X: x, Y: y, W: bw, H: h}, barCol.Alpha(alpha), rad)
			}
		})
		ui.Row(c).Shrink(0).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "4 分钟前").FontSize(10.5).TextColor(d.muted).NoWrap()
			ui.Text(c, "2 分钟前").FontSize(10.5).TextColor(d.muted).NoWrap()
			ui.Text(c, "此刻").FontSize(10.5).TextColor(d.muted).NoWrap()
		})
	})
}

func detailStatCol(c *ui.Context, d dash, lbl, value string, valColor ui.Color) {
	ui.Column(c).Grow(1).Shrink(1).Basis(0).Padding(2, 10).Gap(2).Children(func() {
		ui.Text(c, lbl).FontSize(11).TextColor(d.muted).NoWrap()
		ui.Text(c, value).FontSize(14).FontWeight(700).FontFeatures("tnum").
			TextColor(valColor).MaxLines(1)
	})
}

func (a *App) detailVolumesCard(c *ui.Context, d dash, vols []core.Volume) {
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		detailSectionLabel(c, d, "所有固定分区")
		dashSurface(c, d).Clip().Children(func() {
			shown := 0
			for _, v := range vols {
				if v.Total <= 0 {
					continue
				}
				if shown > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
				}
				shown++
				used := math.Max(0, v.Total-v.Free)
				usedPct := 100 * used / v.Total
				barColor := d.blue
				if usedPct >= 95 {
					barColor = d.Danger
				} else if usedPct >= 85 {
					barColor = d.Warning
				}
				title := v.Drive
				if v.Label != "" {
					title += " · " + v.Label
				}
				root := diskDriveRoot(v.Drive)
				row := ui.Column(c).Shrink(0).Padding(12, 16).Gap(7).
					Label("打开分区 " + v.Drive).Tooltip("点击在资源管理器中打开 " + v.Drive)
				hovered := row.Hovered()
				if hovered {
					row.Background(d.rowHover)
				}
				row.Children(func() {
					ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
						ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(d.Text).
							MaxLines(1).Grow(1).Shrink(1).Basis(0)
						right := fmt.Sprintf("可用 %s / %s", core.FormatBytes(v.Free), core.FormatBytes(v.Total))
						if v.HasTemp {
							right += fmt.Sprintf(" · %.0f°C", math.Round(v.TempC))
						}
						ui.Text(c, right).FontSize(11.5).FontFeatures("tnum").
							TextColor(d.secondary).Shrink(0).NoWrap()
						chevCol := d.muted
						if hovered {
							chevCol = d.Text
						}
						ui.Icon(c, iconChevron).FontSize(12).TextColor(chevCol)
					})
					ui.Box(c).Shrink(0).Height(6).Draw(func(pt *ui.Painter, rect ui.Rect) {
						drawBar(pt, rect, d.track, clamp01(usedPct/100), barColor)
					})
					if v.HasHealth {
						smartText, smartCol := volumeSMARTMeta(d, v)
						ui.Text(c, smartText).FontSize(11).FontFeatures("tnum").
							TextColor(smartCol).MaxLines(1)
					}
				})
				if root != "" && row.Clicked() && a.OnOpen != nil {
					if err := a.OnOpen(root); err != nil {
						c.Toast("打不开 " + v.Drive + "：" + err.Error())
					}
				}
			}
		})
	})
}

func volumeSMARTMeta(d dash, v core.Volume) (string, ui.Color) {
	parts := []string{fmt.Sprintf("健康 %d%%", v.HealthPct)}
	if v.WrittenBytes > 0 {
		parts = append(parts, "写入 "+core.FormatBytes(v.WrittenBytes))
	}
	if v.PowerOnHours > 0 {
		parts = append(parts, fmt.Sprintf("通电 %d 小时", v.PowerOnHours))
	}
	col := d.muted
	if v.CriticalWarning != 0 {
		parts = append(parts, "硬件告警")
		col = d.Danger
	} else if v.HealthPct <= 20 {
		col = d.Danger
	} else if v.HealthPct <= 50 {
		col = d.Warning
	}
	return strings.Join(parts, " · "), col
}

func detailPeripheralsCard(c *ui.Context, d dash, list []core.Peripheral) {
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		detailSectionLabel(c, d, fmt.Sprintf("已连接设备（%d）", len(list)))
		dashSurface(c, d).Clip().Children(func() {
			for i, dev := range list {
				if i > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
				}
				barColor := d.mint
				switch {
				case dev.Battery <= 10:
					barColor = d.Danger
				case dev.Battery <= 30:
					barColor = d.Warning
				}
				ui.Column(c).Shrink(0).Padding(12, 16).Gap(6).Children(func() {
					ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
						ui.Text(c, dev.Name).FontSize(13).FontWeight(600).TextColor(d.Text).
							MaxLines(1).Grow(1).Shrink(1).Basis(0)
						ui.Text(c, fmt.Sprintf("%d%%", dev.Battery)).FontSize(13).FontWeight(700).
							FontFeatures("tnum").TextColor(barColor).Shrink(0).NoWrap()
					})
					ui.Box(c).Shrink(0).Height(6).Draw(func(pt *ui.Painter, rect ui.Rect) {
						drawBar(pt, rect, d.track, clamp01(float64(dev.Battery)/100), barColor)
					})
					if dev.Detail != "" || dev.Link != "" {
						sub := dev.Detail
						if sub == "" {
							sub = dev.Link
						}
						ui.Text(c, sub).FontSize(11.5).TextColor(d.muted).MaxLines(1)
					}
				})
			}
		})
	})
}

func (a *App) detailPowerPlanCard(c *ui.Context, d dash) {
	plans := []struct {
		id    string
		label string
	}{
		{"saver", "省电"},
		{"balanced", "平衡"},
		{"high", "高性能"},
	}
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		detailSectionLabel(c, d, "电源模式")
		// Authentic Apple UISegmentedControl: soft track + elevated active thumb.
		ui.Row(c).Shrink(0).Padding(3).Gap(3).Radius(11).
			Background(d.well).Children(func() {
			for _, pl := range plans {
				active := a.powerPlan == pl.id
				fg := d.secondary
				btn := ui.ButtonBase(c).Label("切换电源模式 " + pl.label).
					Grow(1).Shrink(1).Basis(0).Padding(7, 6).Radius(8).Center()
				if active {
					btn.Background(d.thumbBg).Shadow(0, 1, 4, 0, d.thumbShadow)
					fg = d.Text
				} else if btn.Hovered() {
					fg = d.Text
				}
				btn.Children(func() {
					txt := ui.Text(c, pl.label).FontSize(12.5).TextColor(fg).NoWrap()
					if active {
						txt.FontWeight(600)
					}
				})
				if btn.Clicked() {
					if err := a.OnSetPowerPlan(pl.id); err != nil {
						c.Toast(err.Error())
					} else {
						a.powerPlan = pl.id
						c.Toast("已切换至" + pl.label + "模式")
					}
				}
			}
		})
	})
}

func (a *App) detailProcsBody(c *ui.Context, d dash, procs []core.Process) {
	if a.confirmKill != "" && !a.confirmKillAt.IsZero() && time.Since(a.confirmKillAt) > 4*time.Second {
		a.confirmKill = ""
	}
	query := strings.ToLower(strings.TrimSpace(a.procFilter))
	filtered := make([]core.Process, 0, len(procs))
	for _, p := range procs {
		if a.procGPUOnly && p.GPU < 0.1 {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(p.Name), query) {
			continue
		}
		filtered = append(filtered, p)
	}
	filtered = a.stabilizedProcesses(filtered, 0)

	maxMetric := 0.0
	for _, p := range filtered {
		if v := procSortValue(p, a.procSort); v > maxMetric {
			maxMetric = v
		}
	}

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(12).Children(func() {
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.procFilter).Placeholder("按名称筛选进程…").Label("筛选进程").
				Grow(1).Shrink(1).Basis(0)
			gpuBtn := ui.ButtonBase(c).Label("仅看 GPU 占用").Tooltip("只显示当前占用显卡的进程").
				Padding(7, 10).Radius(controlRadius).Shrink(0)
			gpuCol := d.secondary
			if a.procGPUOnly {
				gpuBtn.Background(d.Accent.Alpha(0.16))
				gpuCol = d.Accent
			} else {
				gpuBtn.Background(d.card).Shadow(0, 1, 4, 0, d.shadow)
				if gpuBtn.Hovered() {
					gpuBtn.Background(d.cardHover)
					gpuCol = d.Text
				}
			}
			gpuBtn.Children(func() {
				ui.Text(c, "仅 GPU").FontSize(12).FontWeight(500).TextColor(gpuCol).NoWrap()
			})
			if gpuBtn.Clicked() {
				a.procGPUOnly = !a.procGPUOnly
				if a.procGPUOnly {
					a.procSort = procSortGPU
				}
				a.frozenProcOrder = nil
			}
			tmBtn := ui.ButtonBase(c).Label("打开任务管理器").Tooltip("打开 Windows 任务管理器").
				Padding(7, 12).Radius(controlRadius).
				Background(d.card).Shadow(0, 1, 4, 0, d.shadow).Shrink(0)
			if tmBtn.Hovered() {
				tmBtn.Background(d.cardHover)
			}
			tmBtn.Children(func() {
				ui.Text(c, "任务管理器").FontSize(12).FontWeight(500).TextColor(d.Accent).NoWrap()
			})
			if tmBtn.Clicked() && a.OnOpen != nil {
				if err := a.OnOpen("taskmgr.exe"); err != nil {
					c.Toast("打不开任务管理器：" + err.Error())
				}
			}
		})

		procCard := dashSurface(c, d).Padding(12, 14).Gap(4)
		a.procListHovered = procCard.Hovered()
		procCard.Children(func() {
			const (
				colMem = 64
				colCPU = 42
				colGPU = 42
				colGap = 6
			)
			actionsW := float32(colMem + colCPU + colGPU + 2*colGap)
			sortBtn := func(text, label string, w float32, active bool) bool {
				btn := ui.ButtonBase(c).Label(label).Width(w).Justify(ui.End).Shrink(0)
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
			ui.Row(c).Shrink(0).Gap(colGap).AlignItems(ui.Center).Padding(0, 4, 3, 4).Children(func() {
				ui.Text(c, fmt.Sprintf("匹配 %d 项", len(filtered))).FontSize(12).FontWeight(600).
					TextColor(d.secondary).Grow(1).Shrink(1).Basis(0).MaxLines(1)
				if sortBtn("内存", "按内存排序", colMem, a.procSort == procSortMem) {
					a.procSort = procSortMem
					a.frozenProcOrder = nil
				}
				if sortBtn("CPU%", "按 CPU 排序", colCPU, a.procSort == procSortCPU) {
					a.procSort = procSortCPU
					a.frozenProcOrder = nil
				}
				if sortBtn("GPU%", "按 GPU 排序", colGPU, a.procSort == procSortGPU) {
					a.procSort = procSortGPU
					a.frozenProcOrder = nil
				}
			})
			ui.Box(c).Shrink(0).Height(1).Background(d.hairline)

			if len(filtered) == 0 {
				ui.Text(c, "没有匹配的进程").FontSize(12.5).TextColor(d.muted).Padding(14, 4)
				return
			}
			for _, p := range filtered {
				canReveal := p.Path != "" && a.OnReveal != nil
				canKill := !core.IsProtectedProcess(p.Name) && len(p.PIDs) > 0 && a.OnKillProcess != nil
				confirming := a.confirmKill == p.Name && canKill

				frac := 0.0
				if maxMetric > 0 {
					frac = clamp01(procSortValue(p, a.procSort) / maxMetric)
				}

				row := ui.Row(c).Shrink(0).Height(22).Gap(colGap).AlignItems(ui.Center).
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
						ui.RichText(c,
							ui.Span{Text: p.Name, Size: dashProcSize, Color: d.Text},
							ui.Span{Text: fmt.Sprintf(" · %d", p.Count), Size: 11, Color: d.muted},
						).MaxLines(1).Grow(1).Shrink(1).Basis(0)
					} else {
						ui.Text(c, p.Name).FontSize(dashProcSize).TextColor(d.Text).
							MaxLines(1).Grow(1).Shrink(1).Basis(0)
					}
					switch {
					case confirming:
						ui.Row(c).Shrink(0).Width(actionsW).Gap(6).AlignItems(ui.Center).Justify(ui.End).Children(func() {
							confirmBtn := ui.ButtonBase(c).Label("确认结束 " + p.Name).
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
							cancelBtn := ui.ButtonBase(c).Label("取消结束 " + p.Name).Padding(1, 4).Radius(6)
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
								btn := ui.ButtonBase(c).Label("打开目录 " + p.Name).Padding(2, 5).Radius(6)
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
								btn := ui.ButtonBase(c).Label("结束进程 " + p.Name).Padding(2, 5).Radius(6)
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
							Width(colMem).Shrink(0).TextAlign(ui.End).NoWrap()
						ui.Text(c, fmt.Sprintf("%.1f", p.CPU)).FontSize(12).FontFeatures("tnum").TextColor(cpuCol).
							Width(colCPU).Shrink(0).TextAlign(ui.End).NoWrap()
						ui.Text(c, fmt.Sprintf("%.1f", p.GPU)).FontSize(12).FontFeatures("tnum").TextColor(gpuCol).
							Width(colGPU).Shrink(0).TextAlign(ui.End).NoWrap()
					}
				})
			}
		})
	})
}

func (a *App) detailDailyTrafficCard(c *ui.Context, d dash, snap core.Snapshot) {
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 4).Children(func() {
			ui.Text(c, "今日累计流量").FontSize(12).FontWeight(600).TextColor(d.muted).Shrink(0).NoWrap()
			if a.OnResetTraffic != nil {
				btn := ui.ButtonBase(c).Label("清零今日流量").Padding(2, 6).Radius(6)
				if btn.Hovered() {
					btn.Background(d.pill)
				}
				btn.Children(func() {
					ui.Text(c, "清零").FontSize(11.5).FontWeight(500).TextColor(d.Accent).NoWrap()
				})
				if btn.Clicked() {
					a.OnResetTraffic()
					c.Toast("已清零今日流量统计")
				}
			}
		})
		dashSurface(c, d).Children(func() {
			ui.Row(c).Shrink(0).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Basis(0).Padding(12, 16).Gap(3).Children(func() {
					ui.Text(c, "今日下载 ↓").FontSize(11.5).FontWeight(600).TextColor(d.blue).NoWrap()
					ui.Text(c, core.FormatBytes(snap.DailyRxBytes)).FontSize(16).FontWeight(700).
						FontFeatures("tnum").TextColor(d.Text).MaxLines(1)
				})
				ui.Box(c).Shrink(0).Width(1).MarginY(12).Background(d.hairline)
				ui.Column(c).Grow(1).Shrink(1).Basis(0).Padding(12, 16).Gap(3).Children(func() {
					ui.Text(c, "今日上传 ↑").FontSize(11.5).FontWeight(600).TextColor(d.secondary).NoWrap()
					ui.Text(c, core.FormatBytes(snap.DailyTxBytes)).FontSize(16).FontWeight(700).
						FontFeatures("tnum").TextColor(d.Text).MaxLines(1)
				})
			})
		})
	})
}

func (a *App) detailNetDiagCard(c *ui.Context, d dash) {
	diag, loading := a.netDiagState()
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 4).Children(func() {
			ui.Text(c, "网络排障").FontSize(12).FontWeight(600).TextColor(d.muted).Shrink(0).NoWrap()
			ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				if a.OnFlushDNS != nil {
					dnsBtn := ui.ButtonBase(c).Label("刷新 DNS 缓存").Tooltip("清空本机 Windows DNS 解析缓存").
						Padding(2, 6).Radius(6)
					if dnsBtn.Hovered() {
						dnsBtn.Background(d.pill)
					}
					dnsBtn.Children(func() {
						ui.Text(c, "刷新 DNS").FontSize(11.5).FontWeight(500).TextColor(d.secondary).NoWrap()
					})
					if dnsBtn.Clicked() {
						if err := a.OnFlushDNS(); err != nil {
							c.Toast("刷新 DNS 失败：" + err.Error())
						} else {
							c.Toast("已刷新本机 DNS 缓存")
						}
					}
				}
				btnLabel := "重新检测"
				if loading {
					btnLabel = "检测中…"
				}
				btn := ui.ButtonBase(c).Label("重新检测网络").Padding(2, 6).Radius(6)
				if btn.Hovered() {
					btn.Background(d.pill)
				}
				btn.Children(func() {
					ui.Text(c, btnLabel).FontSize(11.5).FontWeight(500).TextColor(d.Accent).NoWrap()
				})
				if btn.Clicked() && !loading {
					a.refreshNetDiag()
				}
			})
		})

		dashSurface(c, d).Children(func() {
			ui.Row(c).Shrink(0).Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(2).Children(func() {
					ui.Text(c, "系统代理").FontSize(13).FontWeight(600).TextColor(d.Text).NoWrap()
					sub := diag.ProxyServer
					if sub == "" {
						sub = "未配置代理地址"
					}
					ui.Text(c, sub).FontSize(11.5).FontFeatures("tnum").TextColor(d.muted).MaxLines(1)
				})
				on := diag.ProxyEnabled
				if ui.Switch(c, &on).Label("切换系统代理").Changed() {
					if a.OnSetProxy == nil {
						return
					}
					if err := a.OnSetProxy(on); err != nil {
						c.Toast("切换系统代理失败：" + err.Error())
					} else {
						a.setNetProxyEnabled(on)
						if on {
							c.Toast("已开启系统代理")
						} else {
							c.Toast("已关闭系统代理")
						}
						a.Host.RefreshOne("system")
					}
				}
			})

			ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
			ipRow := ui.ButtonBase(c).Label("出口 IP").Shrink(0).Padding(11, 16)
			if diag.PublicIP != "" {
				ipRow.Tooltip("点击复制出口 IP：" + diag.PublicIP)
				if ipRow.Hovered() {
					ipRow.Background(d.rowHover)
				}
			}
			ipRow.Children(func() {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(2).Children(func() {
						ui.Text(c, "出口 IP").FontSize(12.5).FontWeight(600).TextColor(d.Text).NoWrap()
						loc := diag.PublicLocation
						if loc == "" {
							if loading && diag.PublicIP == "" {
								loc = "正在探测公网出口…"
							} else if diag.PublicIP == "" {
								loc = "未获取（离线或服务不可达）"
							} else {
								loc = "归属地未知"
							}
						}
						ui.Text(c, loc).FontSize(11.5).TextColor(d.muted).MaxLines(1)
					})
					ipText := diag.PublicIP
					ipCol := d.Text
					if ipText == "" {
						ipText = "—"
						ipCol = d.muted
					}
					ui.Text(c, ipText).FontSize(12.5).FontWeight(600).FontFeatures("tnum").
						TextColor(ipCol).Shrink(0).NoWrap()
				})
			})
			if ipRow.Clicked() && diag.PublicIP != "" && a.OnCopy != nil {
				a.OnCopy(diag.PublicIP)
				c.Toast("已复制出口 IP：" + diag.PublicIP)
			}

			if len(diag.Probes) > 0 {
				ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
				ui.Row(c).Shrink(0).AlignItems(ui.Stretch).Children(func() {
					for i, p := range diag.Probes {
						if i > 0 {
							ui.Box(c).Shrink(0).Width(1).MarginY(12).Background(d.hairline)
						}
						valText := "超时"
						valColor := d.Danger
						if p.OK {
							if p.RTTMs <= 0 {
								valText = "<1 ms"
							} else {
								valText = fmt.Sprintf("%d ms", p.RTTMs)
							}
							switch {
							case p.RTTMs <= 50:
								valColor = d.mintText
							case p.RTTMs <= 150:
								valColor = d.Warning
							default:
								valColor = d.Danger
							}
						}
						ui.Column(c).Grow(1).Shrink(1).Basis(0).Padding(12, 16).Gap(2).Children(func() {
							ui.Text(c, p.Label).FontSize(11.5).TextColor(d.muted).MaxLines(1)
							ui.Text(c, valText).FontSize(17).FontWeight(700).FontFeatures("tnum").
								TextColor(valColor).NoWrap()
							if p.Target != "" {
								ui.Text(c, p.Target).FontSize(11).FontFeatures("tnum").
									TextColor(d.muted).MaxLines(1)
							}
						})
					}
				})
			} else if loading {
				ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
				ui.Text(c, "正在探测网关与公网延迟…").FontSize(12).TextColor(d.muted).Padding(12, 16)
			}
		})
	})
}

func (a *App) detailNetInboundCard(c *ui.Context, d dash) {
	diag, loading := a.netDiagState()
	total := len(diag.Inbound) + len(diag.SharedUSBs)
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 4).Children(func() {
			ui.Text(c, "入站远程会话").FontSize(12).FontWeight(600).TextColor(d.muted).Shrink(0).NoWrap()
			if total > 0 {
				ui.Text(c, fmt.Sprintf("%d 项活跃", total)).FontSize(11.5).FontWeight(600).
					FontFeatures("tnum").TextColor(d.Warning).Shrink(0).NoWrap()
			}
		})
		dashSurface(c, d).Padding(12, 16).Gap(8).Children(func() {
			if total == 0 {
				msg := "当前无活跃 SSH / RDP / usbipd 入站接入"
				if loading {
					msg = "正在检测入站远程会话…"
				}
				ui.Text(c, msg).FontSize(12).TextColor(d.muted)
				return
			}
			shown := 0
			for _, s := range diag.Inbound {
				if shown > 0 {
					ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
				}
				shown++
				row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).
					Padding(2, 0).Radius(6)
				if s.Remote != "" && a.OnCopy != nil {
					row.Label("复制入站来源 " + s.Remote).Tooltip("点击复制 " + s.Remote)
				}
				row.Children(func() {
					ui.Row(c).Grow(1).Shrink(1).Basis(0).AlignItems(ui.Center).Gap(7).Children(func() {
						badgeCol := d.Warning
						if s.Proto == "usbipd" {
							badgeCol = d.Accent
						}
						ui.Box(c).Shrink(0).Padding(2, 6).Radius(5).Background(badgeCol.Alpha(0.14)).Children(func() {
							ui.Text(c, s.Proto).FontSize(10.5).FontWeight(600).TextColor(badgeCol).NoWrap()
						})
						remote := s.Remote
						if remote == "" {
							remote = "远端客户端"
						}
						ui.Text(c, remote).FontSize(12.5).FontWeight(600).FontFeatures("tnum").
							TextColor(d.Text).MaxLines(1).Grow(1).Shrink(1).Basis(0)
					})
					var meta []string
					if s.User != "" {
						meta = append(meta, s.User)
					}
					if s.Port > 0 {
						meta = append(meta, fmt.Sprintf(":%d", s.Port))
					}
					if s.Process != "" {
						meta = append(meta, s.Process)
					}
					if len(meta) > 0 {
						ui.Text(c, strings.Join(meta, " · ")).FontSize(11.5).FontFeatures("tnum").
							TextColor(d.secondary).MaxWidth(150).TextAlign(ui.End).MaxLines(1)
					}
				})
				if s.Remote != "" && a.OnCopy != nil && row.Clicked() {
					a.OnCopy(s.Remote)
					c.Toast("已复制 " + s.Remote)
				}
			}
			for _, u := range diag.SharedUSBs {
				if shown > 0 {
					ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
				}
				shown++
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Padding(2, 0).Children(func() {
					ui.Row(c).Grow(1).Shrink(1).Basis(0).AlignItems(ui.Center).Gap(7).Children(func() {
						stCol := d.Accent
						if strings.EqualFold(u.State, "Attached") {
							stCol = d.Warning
						}
						ui.Box(c).Shrink(0).Padding(2, 6).Radius(5).Background(stCol.Alpha(0.14)).Children(func() {
							ui.Text(c, "USB").FontSize(10.5).FontWeight(600).TextColor(stCol).NoWrap()
						})
						ui.Text(c, u.Device).FontSize(12.5).FontWeight(500).TextColor(d.Text).
							MaxLines(1).Grow(1).Shrink(1).Basis(0)
					})
					ui.Text(c, u.BusID+" · "+u.State).FontSize(11.5).FontFeatures("tnum").
						TextColor(d.secondary).Shrink(0).NoWrap()
				})
			}
		})
	})
}

func (a *App) detailNetPortsCard(c *ui.Context, d dash) {
	diag, loading := a.netDiagState()
	if len(diag.Ports) == 0 && !loading {
		return
	}
	if a.confirmKillPort.port != 0 && !a.confirmKillPortAt.IsZero() && time.Since(a.confirmKillPortAt) > 4*time.Second {
		a.confirmKillPort = portConfirmKey{}
	}
	query := strings.ToLower(strings.TrimSpace(a.portFilter))
	queryPort := strings.TrimPrefix(query, ":")
	filtered := make([]core.ListeningPort, 0, len(diag.Ports))
	for _, lp := range diag.Ports {
		if query != "" {
			portStr := fmt.Sprintf("%d", lp.Port)
			if !strings.Contains(portStr, queryPort) &&
				!strings.Contains(strings.ToLower(lp.Process), query) &&
				!strings.Contains(strings.ToLower(lp.Address), query) {
				continue
			}
		}
		filtered = append(filtered, lp)
	}
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 4).Children(func() {
			ui.Text(c, "本地监听端口").FontSize(12).FontWeight(600).TextColor(d.muted).Shrink(0).NoWrap()
			if len(diag.Ports) > 0 {
				countText := fmt.Sprintf("%d 个", len(diag.Ports))
				if query != "" {
					countText = fmt.Sprintf("%d / %d 个", len(filtered), len(diag.Ports))
				}
				ui.Text(c, countText).FontSize(11).
					FontFeatures("tnum").TextColor(d.muted).Shrink(0).NoWrap()
			}
		})
		if len(diag.Ports) > 0 {
			ui.TextInput(c, &a.portFilter).Placeholder("按端口或进程名筛选（如 8080、node）…").
				Label("筛选端口").FillWidth()
		}
		dashSurface(c, d).Padding(4, 12).Children(func() {
			if len(diag.Ports) == 0 {
				ui.Text(c, "正在扫描监听端口…").FontSize(12).TextColor(d.muted).Padding(10, 4)
				return
			}
			if len(filtered) == 0 {
				ui.Text(c, "没有匹配的监听端口").FontSize(12).TextColor(d.muted).Padding(10, 4)
				return
			}
			for i, lp := range filtered {
				if i > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(4).Background(d.hairline)
				}
				canKill := lp.PID > 4 && !core.IsProtectedProcess(lp.Process) && a.OnKillProcess != nil
				pk := portConfirmKey{port: lp.Port, pid: lp.PID}
				confirming := canKill && a.confirmKillPort == pk
				row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(7, 4).Radius(7)
				if tip := fmt.Sprintf("%s:%d · %s (PID %d)", lp.Address, lp.Port, lp.Process, lp.PID); tip != "" {
					row.Tooltip(tip)
				}
				hovered := row.Hovered()
				if hovered || confirming {
					row.Background(d.rowHover)
				}
				row.Children(func() {
					ui.Row(c).Shrink(0).Width(56).Padding(2, 6).Radius(6).
						Background(d.Accent.Alpha(0.10)).Children(func() {
						ui.Text(c, fmt.Sprintf(":%d", lp.Port)).FontSize(11.5).FontWeight(600).
							FontFeatures("tnum").TextColor(d.Accent).NoWrap()
					})
					ui.Text(c, lp.Process).FontSize(12.5).TextColor(d.Text).
						MaxLines(1).Grow(1).Shrink(1).Basis(0)
					switch {
					case confirming:
						confirmBtn := ui.ButtonBase(c).Label(fmt.Sprintf("确认释放端口 %d (PID %d)", lp.Port, lp.PID)).
							Padding(2, 7).Radius(6).Background(d.Danger.Alpha(0.14)).Shrink(0)
						confirmBtn.Children(func() {
							ui.Text(c, "确认释放").FontSize(11).FontWeight(600).TextColor(d.Danger).NoWrap()
						})
						if confirmBtn.Clicked() {
							a.confirmKillPort = portConfirmKey{}
							proc := core.Process{Name: lp.Process, PID: lp.PID, PIDs: []uint32{lp.PID}}
							if err := a.OnKillProcess(proc); err != nil {
								c.Toast(fmt.Sprintf("释放 :%d 失败：%v", lp.Port, err))
							} else {
								c.Toast(fmt.Sprintf("已结束 %s（:%d）", lp.Process, lp.Port))
								a.refreshNetDiag()
							}
						}
						cancelBtn := ui.ButtonBase(c).Label(fmt.Sprintf("取消释放端口 %d (PID %d)", lp.Port, lp.PID)).
							Padding(2, 4).Radius(6).Shrink(0)
						cancelBtn.Children(func() {
							ui.Text(c, "取消").FontSize(11).TextColor(d.muted).NoWrap()
						})
						if cancelBtn.Clicked() {
							a.confirmKillPort = portConfirmKey{}
						}
					case hovered && canKill:
						btn := ui.ButtonBase(c).Label(fmt.Sprintf("释放端口 %d (PID %d)", lp.Port, lp.PID)).
							Tooltip(fmt.Sprintf("结束 %s (PID %d) 以释放 :%d", lp.Process, lp.PID, lp.Port)).
							Padding(2, 7).Radius(6).Background(d.Danger.Alpha(0.12)).Shrink(0)
						btn.Children(func() {
							ui.Text(c, "释放").FontSize(11).FontWeight(500).TextColor(d.Danger).NoWrap()
						})
						if btn.Clicked() {
							a.confirmKillPort = pk
							a.confirmKillPortAt = time.Now()
						}
					default:
						ui.Text(c, lp.Address).FontSize(11.5).FontFeatures("tnum").
							TextColor(d.muted).Shrink(0).NoWrap()
					}
				})
			}
		})
	})
}

func (a *App) detailServicesCard(c *ui.Context, d dash, readings []core.Reading) {
	var svcs []core.Reading
	for _, r := range readings {
		if strings.HasPrefix(r.ID, "svc_") {
			svcs = append(svcs, r)
		}
	}
	if len(svcs) == 0 {
		return
	}
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		detailSectionLabel(c, d, fmt.Sprintf("服务列表（%d）", len(svcs)))
		dashSurface(c, d).Padding(4, 12).Children(func() {
			for i, r := range svcs {
				if i > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(4).Background(d.hairline)
				}
				urlTarget := strings.TrimSpace(r.Detail)
				openable := (strings.HasPrefix(urlTarget, "http://") || strings.HasPrefix(urlTarget, "https://")) && a.OnOpen != nil
				dotCol := d.mint
				valCol := d.Text
				if r.Severity == core.SeverityCritical {
					dotCol = d.Danger
					valCol = d.Danger
				} else if r.Severity == core.SeverityWarn {
					dotCol = d.Warning
					valCol = d.Warning
				}
				row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(9, 4).Radius(7)
				if openable {
					row.Label("打开服务 " + r.Label).Tooltip("点击在浏览器打开 " + urlTarget)
				} else if urlTarget != "" {
					row.Tooltip(urlTarget)
				}
				hovered := openable && row.Hovered()
				if hovered {
					row.Background(d.rowHover)
				}
				row.Children(func() {
					ui.Box(c).Shrink(0).Size(7, 7).Radius(4).Background(dotCol)
					ui.Text(c, r.Label).FontSize(12.5).FontWeight(500).TextColor(d.Text).
						Grow(1).Shrink(1).Basis(0).MaxLines(1)
					ui.Text(c, r.Format()).FontSize(12).FontFeatures("tnum").TextColor(valCol).
						Shrink(0).NoWrap()
					if openable {
						chevCol := d.muted
						if hovered {
							chevCol = d.Accent
						}
						ui.Icon(c, iconChevron).FontSize(12).TextColor(chevCol)
					}
				})
				if openable && row.Clicked() {
					if err := a.OnOpen(urlTarget); err != nil {
						c.Toast("打不开 " + r.Label + "：" + err.Error())
					}
				}
			}
		})
	})
}

func (a *App) detailFactsCard(c *ui.Context, d dash, heading string, facts []core.Fact) {
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		detailSectionLabel(c, d, heading)
		dashSurface(c, d).Padding(4, 12).Children(func() {
			for i, f := range facts {
				if i > 0 {
					ui.Box(c).Shrink(0).Height(1).MarginX(4).Background(d.hairline)
				}
				copyable := strings.Contains(f.Label, "IP") || strings.Contains(f.Label, "地址") || strings.Contains(f.Label, "型号") || strings.Contains(f.Label, "处理器")
				row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).
					Padding(8, 4).Radius(7)
				if copyable {
					row.Label("复制" + f.Label).Tooltip("点击复制 " + f.Value)
				}
				hovered := copyable && row.Hovered()
				if hovered {
					row.Background(d.rowHover)
				}
				row.Children(func() {
					ui.Text(c, f.Label).FontSize(12.5).TextColor(d.muted).Shrink(0).NoWrap()
					valColor := d.Text
					iconColor := d.muted.Alpha(0.55)
					if hovered {
						valColor = d.Accent
						iconColor = d.Accent
					}
					ui.Text(c, f.Value).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(valColor).
						Grow(1).Shrink(1).Basis(0).TextAlign(ui.End).MaxLines(1)
					if copyable {
						ui.Icon(c, iconCopy).FontSize(12).TextColor(iconColor)
					}
				})
				if copyable && row.Clicked() && a.OnCopy != nil {
					a.OnCopy(f.Value)
					c.Toast("已复制 " + f.Label)
				}
			}
		})
	})
}

func seriesStats(values []float64) (peak, avg float64) {
	if len(values) == 0 {
		return 0, 0
	}
	peak = values[0]
	sum := 0.0
	for _, v := range values {
		if v > peak {
			peak = v
		}
		sum += v
	}
	return peak, sum / float64(len(values))
}

func detailChartRange(r core.Reading, values []float64) (lo, hi float64) {
	peak, _ := seriesStats(values)
	if r.Unit == core.UnitPercent || r.ID == "temp" || r.ID == "battery" {
		hi = math.Max(peak*1.25, 20)
		if hi > 100 {
			hi = 100
		}
		return 0, hi
	}
	if peak <= 0 {
		return 0, 1
	}
	return 0, peak * 1.15
}

func formatSeriesValue(r core.Reading, v float64) string {
	switch r.ID {
	case "net":
		return core.FormatBytes(v) + "/s"
	case "temp":
		return fmt.Sprintf("%.0f°C", math.Round(v))
	default:
		if r.Unit != core.UnitNone {
			return core.FormatValue(v, r.Unit)
		}
		return core.FormatNumber(v)
	}
}
