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

// dashDetailView renders the in-panel drill-down page when the user clicks a
// metric card or device card on the dashboard. It reuses the same window size
// and returns cleanly via the header's back arrow.
func (a *App) dashDetailView(c *ui.Context, d dash, machine *app.Instance, snap core.Snapshot, devices []*app.Instance) {
	if id, ok := strings.CutPrefix(a.detailTarget, "reading:"); ok {
		r, found := snap.Reading(id)
		if !found {
			a.CloseDetail()
			a.dashHeader(c, d, snap)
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
			a.dashHeader(c, d, snap)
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
		a.detailHeader(c, d, iconFor(dev.Manifest().Icon), dev.Name, dashDeviceBadge(dsnap), sev, dashColor(d, styled))
		a.dashPage(c, func() {
			a.deviceDetailBody(c, d, dev, dsnap, styled, reported)
		})
		return
	}

	a.CloseDetail()
	a.dashHeader(c, d, snap)
	a.dashPage(c, func() { a.dashBody(c, d, machine, snap, devices) })
}

func (a *App) detailHeader(c *ui.Context, d dash, icon *ui.SVG, title, badge string, sev core.Severity, accent ui.Color) {
	ui.Row(c).Shrink(0).Padding(8, dashGutter, 4, dashGutter).Gap(8).AlignItems(ui.Center).Children(func() {
		if dashIconButton(c, d, "返回", "返回面板", iconBack, false).Clicked() {
			a.CloseDetail()
		}
		ui.Icon(c, icon).FontSize(16).TextColor(accent)
		ui.Text(c, title).FontSize(18).Bold().Grow(1).MaxLines(1)
		if badge != "" {
			dashBadge(c, d, badge, float32(a.Size.Width), sev)
		}
	})
}

func (a *App) readingDetailBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, r core.Reading) {
	accent := dashColor(d, r)
	history := []float64(nil)
	if in != nil {
		history = in.History(r.ID)
	}
	ui.Scroll(c).Fill().Padding(6, dashGutter, dashBottom, dashGutter).Gap(dashGap).Children(func() {
		// Hero reading card.
		ui.Column(c).Shrink(0).Padding(14).Gap(4).Radius(dashCardR).
			Background(d.card).Border(1, d.hairline).Children(func() {
			val, unit := dashValue(r)
			gap := float32(0)
			if unit != "" && unit != "%" && !strings.HasPrefix(unit, "°") {
				gap = 3
			}
			ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(gap).Children(func() {
				ui.Text(c, val).FontSize(38).Bold().TextColor(d.Text).NoWrap()
				if unit != "" {
					ui.Text(c, unit).FontSize(16).TextColor(d.muted).NoWrap()
				}
			})
			if sub := dashDetail(snap, r); sub != "" {
				ui.Text(c, sub).FontSize(12.5).TextColor(d.secondary).Wrap()
			}
		})

		// Large 4-minute history chart for continuous metrics.
		if len(history) >= 2 && r.ID != "disk" {
			detailChartCard(c, d, r, history, accent)
		}

		// Fixed drives list for the disk card: click any drive to open Explorer.
		if r.ID == "disk" && len(snap.Volumes) > 0 {
			a.detailVolumesCard(c, d, snap.Volumes)
		}

		// On-demand network diagnostics (proxy toggle, gateway/public ping,
		// and active listening TCP ports) on the network detail page.
		if r.ID == "net" {
			a.detailNetDiagCard(c, d)
			a.detailNetPortsCard(c, d)
		}

		// Structured sub-metrics card.
		if len(r.Details) > 0 {
			a.detailFactsCard(c, d, "详细指标", r.Details)
		}
	})
}

func (a *App) deviceDetailBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot, primary core.Reading, reported bool) {
	accent := dashColor(d, primary)
	history := in.History(primary.ID)
	ui.Scroll(c).Fill().Padding(6, dashGutter, dashBottom, dashGutter).Gap(dashGap).Children(func() {
		ui.Column(c).Shrink(0).Padding(14).Gap(4).Radius(dashCardR).
			Background(d.card).Border(1, d.hairline).Children(func() {
			val, unit := "—", ""
			if reported {
				val, unit = dashValue(primary)
			}
			ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(4).Children(func() {
				ui.Text(c, val).FontSize(38).Bold().TextColor(d.Text).NoWrap()
				if unit != "" {
					ui.Text(c, unit).FontSize(16).TextColor(d.muted).NoWrap()
				}
			})
			if snap.Title != "" {
				ui.Text(c, snap.Title).FontSize(13).TextColor(d.secondary).MaxLines(1)
			} else if snap.Subtitle != "" {
				ui.Text(c, snap.Subtitle).FontSize(12.5).TextColor(d.muted).Wrap()
			}
		})

		if len(snap.Peripherals) > 0 {
			detailPeripheralsCard(c, d, snap.Peripherals)
		}

		if len(history) >= 2 {
			detailChartCard(c, d, primary, history, accent)
		}

		var facts []core.Fact
		for _, r := range snap.Readings {
			if text := r.Format(); text != "" {
				label := r.Label
				if label == "" {
					label = r.ID
				}
				facts = append(facts, core.Fact{Label: label, Value: text})
			}
		}
		if len(facts) > 0 {
			a.detailFactsCard(c, d, "设备状态", facts)
		}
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

	ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "近期趋势").FontSize(12.5).TextColor(d.muted)
			ui.Text(c, fmt.Sprintf("最近 %d 个样本", len(history))).FontSize(11).TextColor(d.muted)
		})
		ui.Box(c).Shrink(0).Height(112).Draw(func(pt *ui.Painter, rect ui.Rect) {
			// Subtle reference lines at 25%, 50%, 75%.
			for _, frac := range []float32{0.25, 0.5, 0.75} {
				y := rect.Y + rect.H*frac
				pt.Fill(ui.Rect{X: rect.X, Y: y, W: rect.W, H: 1}, d.hairline, 0)
			}
			drawArea(pt, rect, history, accent, lo, hi)
		})
		ui.Row(c).Shrink(0).Gap(8).Justify(ui.SpaceBetween).Children(func() {
			detailStat(c, d, "当前", curText)
			detailStat(c, d, "峰值", formatSeriesValue(r, peak))
			detailStat(c, d, "均值", formatSeriesValue(r, avg))
		})
	})
}

func detailStat(c *ui.Context, d dash, label, value string) {
	ui.Column(c).Grow(1).Gap(2).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(d.muted).NoWrap()
		ui.Text(c, value).FontSize(13.5).Bold().TextColor(d.Text).NoWrap()
	})
}

func (a *App) detailVolumesCard(c *ui.Context, d dash, vols []core.Volume) {
	ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Text(c, "所有固定分区（点击打开）").FontSize(12.5).TextColor(d.muted)
		for _, v := range vols {
			if v.Total <= 0 {
				continue
			}
			used := math.Max(0, v.Total-v.Free)
			usedPct := 100 * used / v.Total
			sev := core.SeverityOK
			switch {
			case usedPct >= 95:
				sev = core.SeverityCritical
			case usedPct >= 85:
				sev = core.SeverityWarn
			}
			barColor := d.blue
			if sev == core.SeverityCritical {
				barColor = d.Danger
			} else if sev == core.SeverityWarn {
				barColor = d.Warning
			}
			title := v.Drive
			if v.Label != "" {
				title += " · " + v.Label
			}
			root := diskDriveRoot(v.Drive)
			row := ui.Column(c).Shrink(0).Padding(8, 10).Gap(5).Radius(12).
				Background(ui.RGBA(255, 255, 255, 0.03)).Border(1, d.hairline).
				Label("打开分区 " + v.Drive).Tooltip("点击在资源管理器中打开 " + v.Drive)
			if row.Hovered() {
				row.Background(ui.RGBA(255, 255, 255, 0.07))
			}
			row.Children(func() {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, title).FontSize(13).Bold().TextColor(d.Text).MaxLines(1).Grow(1).Shrink(1).Basis(0)
					right := fmt.Sprintf("可用 %s / %s", core.FormatBytes(v.Free), core.FormatBytes(v.Total))
					if v.HasTemp {
						right += fmt.Sprintf(" · %.0f°C", math.Round(v.TempC))
					}
					ui.Text(c, right).
						FontSize(11.5).TextColor(d.secondary).Shrink(0).NoWrap()
				})
				ui.Box(c).Shrink(0).Height(8).Draw(func(pt *ui.Painter, rect ui.Rect) {
					drawBar(pt, rect, d.track, clamp01(usedPct/100), barColor)
				})
			})
			if root != "" && row.Clicked() && a.OnOpen != nil {
				if err := a.OnOpen(root); err != nil {
					c.Toast("打不开 " + v.Drive + "：" + err.Error())
				}
			}
		}
	})
}

func detailPeripheralsCard(c *ui.Context, d dash, list []core.Peripheral) {
	ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Text(c, fmt.Sprintf("已连接设备（%d）", len(list))).FontSize(12.5).TextColor(d.muted)
		for _, dev := range list {
			barColor := d.mint
			switch {
			case dev.Battery <= 10:
				barColor = d.Danger
			case dev.Battery <= 30:
				barColor = d.Warning
			}
			ui.Column(c).Shrink(0).Padding(8, 10).Gap(5).Radius(12).
				Background(ui.RGBA(255, 255, 255, 0.03)).Border(1, d.hairline).Children(func() {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, dev.Name).FontSize(13).Bold().TextColor(d.Text).MaxLines(1).Grow(1).Shrink(1).Basis(0)
					ui.Text(c, fmt.Sprintf("%d%%", dev.Battery)).FontSize(13).Bold().TextColor(barColor).Shrink(0).NoWrap()
				})
				ui.Box(c).Shrink(0).Height(8).Draw(func(pt *ui.Painter, rect ui.Rect) {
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
}

func (a *App) detailNetDiagCard(c *ui.Context, d dash) {
	diag, loading := a.netDiagState()
	ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Text(c, "网络排障").FontSize(12.5).TextColor(d.muted).Shrink(0).NoWrap()
			btnLabel := "重新检测"
			if loading {
				btnLabel = "检测中…"
			}
			btn := ui.ButtonBase(c).Label("重新检测网络").Padding(2, 8).Radius(8).
				Background(ui.RGBA(255, 255, 255, 0.06))
			if btn.Hovered() {
				btn.Background(ui.RGBA(255, 255, 255, 0.12))
			}
			btn.Children(func() {
				ui.Text(c, btnLabel).FontSize(11).TextColor(d.secondary).NoWrap()
			})
			if btn.Clicked() && !loading {
				a.refreshNetDiag()
			}
		})

		// System proxy one-click toggle.
		ui.Row(c).Shrink(0).Padding(8, 10).Gap(10).Radius(12).AlignItems(ui.Center).
			Background(ui.RGBA(255, 255, 255, 0.03)).Border(1, d.hairline).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(2).Children(func() {
				ui.Text(c, "系统代理").FontSize(13).Bold().TextColor(d.Text).NoWrap()
				sub := diag.ProxyServer
				if sub == "" {
					sub = "未配置代理地址"
				}
				ui.Text(c, sub).FontSize(11.5).TextColor(d.muted).MaxLines(1)
			})
			on := diag.ProxyEnabled
			if ui.Switch(c, &on).Label("切换系统代理").Changed() {
				if a.OnSetProxy == nil {
					return
				}
				if err := a.OnSetProxy(on); err != nil {
					c.Toast("切换系统代理失败：" + err.Error())
				} else {
					diag.ProxyEnabled = on
					a.SetNetDiag(diag)
					if on {
						c.Toast("已开启系统代理")
					} else {
						c.Toast("已关闭系统代理")
					}
					a.Host.RefreshOne("system")
				}
			}
		})

		// Dual-hop latency probes (gateway + public DNS).
		if len(diag.Probes) > 0 {
			ui.Row(c).Shrink(0).Gap(8).Children(func() {
				for _, p := range diag.Probes {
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
							valColor = d.mint
						case p.RTTMs <= 150:
							valColor = d.Warning
						default:
							valColor = d.Danger
						}
					}
					ui.Column(c).Grow(1).Shrink(1).Basis(0).Padding(8, 10).Gap(2).Radius(12).
						Background(ui.RGBA(255, 255, 255, 0.03)).Border(1, d.hairline).Children(func() {
						ui.Text(c, p.Label).FontSize(11.5).TextColor(d.muted).MaxLines(1)
						ui.Text(c, valText).FontSize(16).Bold().TextColor(valColor).NoWrap()
						if p.Target != "" {
							ui.Text(c, p.Target).FontSize(11).TextColor(d.muted).MaxLines(1)
						}
					})
				}
			})
		} else if loading {
			ui.Text(c, "正在探测网关与公网延迟…").FontSize(12).TextColor(d.muted)
		}
	})
}

func (a *App) detailNetPortsCard(c *ui.Context, d dash) {
	diag, loading := a.netDiagState()
	if len(diag.Ports) == 0 && !loading {
		return
	}
	if a.confirmKillPort != 0 && !a.confirmKillPortAt.IsZero() && time.Since(a.confirmKillPortAt) > 4*time.Second {
		a.confirmKillPort = 0
	}
	ui.Column(c).Shrink(0).Padding(14).Gap(8).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Text(c, "本地监听端口").FontSize(12.5).TextColor(d.muted).Shrink(0).NoWrap()
			if len(diag.Ports) > 0 {
				ui.Text(c, fmt.Sprintf("%d 个", len(diag.Ports))).FontSize(11).TextColor(d.muted).Shrink(0).NoWrap()
			}
		})
		if len(diag.Ports) == 0 {
			ui.Text(c, "正在扫描监听端口…").FontSize(12).TextColor(d.muted)
			return
		}
		for i, lp := range diag.Ports {
			if i > 0 {
				ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
			}
			canKill := lp.PID > 4 && !core.IsProtectedProcess(lp.Process) && a.OnKillProcess != nil
			confirming := canKill && a.confirmKillPort == lp.Port
			row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(3, 2).Radius(6)
			if tip := fmt.Sprintf("%s:%d · %s (PID %d)", lp.Address, lp.Port, lp.Process, lp.PID); tip != "" {
				row.Tooltip(tip)
			}
			hovered := row.Hovered()
			if hovered || confirming {
				row.Background(ui.RGBA(255, 255, 255, 0.05))
			}
			row.Children(func() {
				ui.Text(c, fmt.Sprintf(":%d", lp.Port)).FontSize(12.5).Bold().TextColor(d.Accent).
					Width(54).Shrink(0).NoWrap()
				ui.Text(c, lp.Process).FontSize(12.5).TextColor(d.Text).
					MaxLines(1).Grow(1).Shrink(1).Basis(0)
				switch {
				case confirming:
					confirmBtn := ui.ButtonBase(c).Label(fmt.Sprintf("确认释放端口 %d", lp.Port)).
						Padding(1, 6).Radius(6).Background(d.Danger.Alpha(0.22)).Shrink(0)
					confirmBtn.Children(func() {
						ui.Text(c, "确认释放").FontSize(11).Bold().TextColor(d.Danger).NoWrap()
					})
					if confirmBtn.Clicked() {
						a.confirmKillPort = 0
						proc := core.Process{Name: lp.Process, PID: lp.PID, PIDs: []uint32{lp.PID}}
						if err := a.OnKillProcess(proc); err != nil {
							c.Toast(fmt.Sprintf("释放 :%d 失败：%v", lp.Port, err))
						} else {
							c.Toast(fmt.Sprintf("已结束 %s（:%d）", lp.Process, lp.Port))
							a.refreshNetDiag()
						}
					}
					cancelBtn := ui.ButtonBase(c).Label(fmt.Sprintf("取消释放端口 %d", lp.Port)).
						Padding(1, 4).Radius(6).Shrink(0)
					cancelBtn.Children(func() {
						ui.Text(c, "取消").FontSize(11).TextColor(d.muted).NoWrap()
					})
					if cancelBtn.Clicked() {
						a.confirmKillPort = 0
					}
				case hovered && canKill:
					btn := ui.ButtonBase(c).Label(fmt.Sprintf("释放端口 %d", lp.Port)).
						Tooltip(fmt.Sprintf("结束 %s (PID %d) 以释放 :%d", lp.Process, lp.PID, lp.Port)).
						Padding(2, 6).Radius(6).Background(d.Danger.Alpha(0.14)).Shrink(0)
					btn.Children(func() {
						ui.Text(c, "释放").FontSize(11).TextColor(d.Danger).NoWrap()
					})
					if btn.Clicked() {
						a.confirmKillPort = lp.Port
						a.confirmKillPortAt = time.Now()
					}
				default:
					ui.Text(c, lp.Address).FontSize(11.5).TextColor(d.muted).Shrink(0).NoWrap()
				}
			})
		}
	})
}

func (a *App) detailFactsCard(c *ui.Context, d dash, heading string, facts []core.Fact) {
	ui.Column(c).Shrink(0).Padding(14).Gap(8).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Text(c, heading).FontSize(12.5).TextColor(d.muted)
		for i, f := range facts {
			if i > 0 {
				ui.Box(c).Shrink(0).Height(1).Background(d.hairline)
			}
			copyable := strings.Contains(f.Label, "IP") || strings.Contains(f.Label, "型号") || strings.Contains(f.Label, "处理器")
			row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Padding(2, 0)
			if copyable {
				row.Label("复制" + f.Label).Tooltip("点击复制 " + f.Value)
			}
			row.Children(func() {
				ui.Text(c, f.Label).FontSize(12.5).TextColor(d.muted).Shrink(0).NoWrap()
				valColor := d.Text
				if copyable && row.Hovered() {
					valColor = d.Accent
				}
				ui.Text(c, f.Value).FontSize(12.5).TextColor(valColor).
					Grow(1).Shrink(1).Basis(0).TextAlign(ui.End).MaxLines(1)
			})
			if copyable && row.Clicked() && a.OnCopy != nil {
				a.OnCopy(f.Value)
				c.Toast("已复制 " + f.Label)
			}
		}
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
