package panel

import (
	"fmt"
	"math"
	"sort"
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
	if a.detailTarget == "procs" {
		a.detailHeader(c, d, iconCPU, "全部进程", fmt.Sprintf("%d 项", len(snap.Processes)), core.SeverityNone, d.Accent)
		a.dashPage(c, func() {
			a.detailProcsBody(c, d, snap.Processes)
		})
		return
	}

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

		// Power plan quick switcher on CPU and battery detail views.
		if (r.ID == "cpu" || r.ID == "battery") && a.OnSetPowerPlan != nil {
			a.detailPowerPlanCard(c, d)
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
	if len(snap.Servers) > 0 {
		a.detailServersBody(c, d, in, snap)
		return
	}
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

func (a *App) detailPowerPlanCard(c *ui.Context, d dash) {
	plans := []struct {
		id    string
		label string
	}{
		{"saver", "省电"},
		{"balanced", "平衡"},
		{"high", "高性能"},
	}
	ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
		Background(d.card).Border(1, d.hairline).Children(func() {
		ui.Text(c, "电源模式").FontSize(12.5).TextColor(d.muted)
		ui.Row(c).Shrink(0).Gap(8).Children(func() {
			for _, pl := range plans {
				active := a.powerPlan == pl.id
				bg := ui.RGBA(255, 255, 255, 0.04)
				fg := d.secondary
				border := d.hairline
				if active {
					bg = d.Accent.Alpha(0.20)
					fg = d.Accent
					border = d.Accent.Alpha(0.55)
				}
				btn := ui.ButtonBase(c).Label("切换电源模式 " + pl.label).
					Grow(1).Shrink(1).Basis(0).Padding(8, 6).Radius(10).
					Background(bg).Border(1, border).Center()
				if !active && btn.Hovered() {
					btn.Background(ui.RGBA(255, 255, 255, 0.09))
					fg = d.Text
				}
				btn.Children(func() {
					txt := ui.Text(c, pl.label).FontSize(12.5).TextColor(fg).NoWrap()
					if active {
						txt.Bold()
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
	query := strings.ToLower(strings.TrimSpace(a.procFilter))
	filtered := make([]core.Process, 0, len(procs))
	for _, p := range procs {
		if query != "" && !strings.Contains(strings.ToLower(p.Name), query) {
			continue
		}
		filtered = append(filtered, p)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if a.procSortByCPU {
			if filtered[i].CPU != filtered[j].CPU {
				return filtered[i].CPU > filtered[j].CPU
			}
			if filtered[i].Mem != filtered[j].Mem {
				return filtered[i].Mem > filtered[j].Mem
			}
		} else {
			if filtered[i].Mem != filtered[j].Mem {
				return filtered[i].Mem > filtered[j].Mem
			}
			if filtered[i].CPU != filtered[j].CPU {
				return filtered[i].CPU > filtered[j].CPU
			}
		}
		return filtered[i].Name < filtered[j].Name
	})

	if a.confirmKill != "" && !a.confirmKillAt.IsZero() && time.Since(a.confirmKillAt) > 4*time.Second {
		a.confirmKill = ""
	}

	ui.Scroll(c).Fill().Padding(6, dashGutter, dashBottom, dashGutter).Gap(dashGap).Children(func() {
		// Search bar + Task Manager shortcut.
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.procFilter).Placeholder("按名称筛选进程…").Label("筛选进程").Grow(1).Shrink(1).Basis(0)
			tmBtn := ui.ButtonBase(c).Label("打开任务管理器").Tooltip("打开 Windows 任务管理器").
				Padding(6, 10).Radius(10).Background(d.card).Border(1, d.hairline).Shrink(0)
			if tmBtn.Hovered() {
				tmBtn.Background(ui.RGBA(255, 255, 255, 0.08))
			}
			tmBtn.Children(func() {
				ui.Text(c, "任务管理器").FontSize(12).TextColor(d.secondary).NoWrap()
			})
			if tmBtn.Clicked() && a.OnOpen != nil {
				if err := a.OnOpen("taskmgr.exe"); err != nil {
					c.Toast("打不开任务管理器：" + err.Error())
				}
			}
		})

		ui.Column(c).Shrink(0).Padding(12, 14).Gap(4).Radius(dashCardR).
			Background(d.card).Border(1, d.hairline).Children(func() {
			const (
				colMem = 76
				colCPU = 48
				colGap = 8
			)
			actionsW := float32(colMem + colCPU + colGap)
			sortBtn := func(text, label string, w float32, active bool) bool {
				btn := ui.ButtonBase(c).Label(label).Width(w).Justify(ui.End).Shrink(0)
				col := d.muted
				if active {
					col = d.Accent
				} else if btn.Hovered() {
					col = d.Text
				}
				btn.Children(func() {
					ui.Text(c, text).FontSize(12).TextColor(col).Width(w).TextAlign(ui.End).NoWrap()
				})
				return btn.Clicked()
			}
			ui.Row(c).Shrink(0).Gap(colGap).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("匹配 %d 项", len(filtered))).FontSize(12).TextColor(d.muted).
					Grow(1).Shrink(1).Basis(0).MaxLines(1)
				if sortBtn("内存", "按内存排序", colMem, !a.procSortByCPU) {
					a.procSortByCPU = false
				}
				if sortBtn("% CPU", "按 CPU 排序", colCPU, a.procSortByCPU) {
					a.procSortByCPU = true
				}
			})
			if len(filtered) == 0 {
				ui.Text(c, "没有匹配的进程").FontSize(12.5).TextColor(d.muted).Padding(12, 0)
				return
			}
			for _, p := range filtered {
				canReveal := p.Path != "" && a.OnReveal != nil
				canKill := !core.IsProtectedProcess(p.Name) && len(p.PIDs) > 0 && a.OnKillProcess != nil
				confirming := a.confirmKill == p.Name && canKill

				row := ui.Row(c).Shrink(0).Height(dashProcRowH).Gap(colGap).AlignItems(ui.Center).
					Radius(6).Padding(0, 2)
				if tip := processTooltip(p); tip != "" {
					row.Tooltip(tip)
				}
				hovered := row.Hovered()
				if hovered || confirming {
					row.Background(ui.RGBA(255, 255, 255, 0.06))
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
								Padding(1, 6).Radius(6).Background(d.Danger.Alpha(0.22))
							confirmBtn.Children(func() {
								ui.Text(c, "确认结束").FontSize(11).Bold().TextColor(d.Danger).NoWrap()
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
						ui.Row(c).Shrink(0).Width(actionsW).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
							if canReveal {
								btn := ui.ButtonBase(c).Label("打开目录 " + p.Name).Padding(2, 4).Radius(6)
								col := d.muted
								if btn.Hovered() {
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
								btn := ui.ButtonBase(c).Label("结束进程 " + p.Name).Padding(2, 4).Radius(6)
								col := d.muted
								if btn.Hovered() {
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
						ui.Text(c, core.FormatBytes(p.Mem)).FontSize(12).TextColor(d.secondary).
							Width(colMem).Shrink(0).TextAlign(ui.End).NoWrap()
						ui.Text(c, fmt.Sprintf("%.1f", p.CPU)).FontSize(12).TextColor(d.secondary).
							Width(colCPU).Shrink(0).TextAlign(ui.End).NoWrap()
					}
				})
			}
		})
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
	if a.confirmKillPort.port != 0 && !a.confirmKillPortAt.IsZero() && time.Since(a.confirmKillPortAt) > 4*time.Second {
		a.confirmKillPort = portConfirmKey{}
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
			pk := portConfirmKey{port: lp.Port, pid: lp.PID}
			confirming := canKill && a.confirmKillPort == pk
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
					confirmBtn := ui.ButtonBase(c).Label(fmt.Sprintf("确认释放端口 %d (PID %d)", lp.Port, lp.PID)).
						Padding(1, 6).Radius(6).Background(d.Danger.Alpha(0.22)).Shrink(0)
					confirmBtn.Children(func() {
						ui.Text(c, "确认释放").FontSize(11).Bold().TextColor(d.Danger).NoWrap()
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
						Padding(1, 4).Radius(6).Shrink(0)
					cancelBtn.Children(func() {
						ui.Text(c, "取消").FontSize(11).TextColor(d.muted).NoWrap()
					})
					if cancelBtn.Clicked() {
						a.confirmKillPort = portConfirmKey{}
					}
				case hovered && canKill:
					btn := ui.ButtonBase(c).Label(fmt.Sprintf("释放端口 %d (PID %d)", lp.Port, lp.PID)).
						Tooltip(fmt.Sprintf("结束 %s (PID %d) 以释放 :%d", lp.Process, lp.PID, lp.Port)).
						Padding(2, 6).Radius(6).Background(d.Danger.Alpha(0.14)).Shrink(0)
					btn.Children(func() {
						ui.Text(c, "释放").FontSize(11).TextColor(d.Danger).NoWrap()
					})
					if btn.Clicked() {
						a.confirmKillPort = pk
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
			copyable := strings.Contains(f.Label, "IP") || strings.Contains(f.Label, "地址") || strings.Contains(f.Label, "型号") || strings.Contains(f.Label, "处理器")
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
