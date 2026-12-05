package panel

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

func (a *App) detailServersBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot) {
	servers := snap.Servers
	if len(servers) == 0 {
		return
	}
	selIdx := 0
	for i, s := range servers {
		if a.selectedServer != "" && serverTabKey(s) == a.selectedServer {
			selIdx = i
			break
		}
	}
	srv := servers[selIdx]
	accent := serverAccent(d, srv)

	ui.Scroll(c).Fill().Padding(6, dashGutter, dashBottom, dashGutter).Gap(dashGap).Children(func() {
		// Host switcher pills when monitoring 2+ servers (at most 3 per row).
		if len(servers) > 1 {
			const perRow = 3
			ui.Column(c).Shrink(0).Gap(6).Children(func() {
				for i := 0; i < len(servers); i += perRow {
					row := servers[i:min(i+perRow, len(servers))]
					ui.Row(c).Shrink(0).Gap(6).Children(func() {
						for j, s := range row {
							idx := i + j
							active := idx == selIdx
							dotCol := serverAccent(d, s)
							bg := d.card
							border := d.hairline
							fg := d.secondary
							if active {
								bg = dotCol.Alpha(0.16)
								border = dotCol.Alpha(0.55)
								fg = d.Text
							}
							btn := ui.ButtonBase(c).Label("切换服务器 " + s.Name).
								Grow(1).Shrink(1).Basis(0).Padding(7, 10).Radius(12).
								Background(bg).Border(1, border)
							if !active && btn.Hovered() {
								btn.Background(ui.RGBA(255, 255, 255, 0.08))
								fg = d.Text
							}
							btn.Children(func() {
								ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Box(c).Shrink(0).Width(7).Height(7).Radius(4).Background(dotCol)
									txt := ui.Text(c, s.Name).FontSize(12.5).TextColor(fg).
										Grow(1).Shrink(1).Basis(0).MaxLines(1)
									if active {
										txt.Bold()
									}
								})
							})
							if btn.Clicked() {
								a.selectedServer = serverTabKey(s)
							}
						}
					})
				}
			})
		}

		// Hero overview card.
		ui.Column(c).Shrink(0).Padding(14).Gap(6).Radius(dashCardR).
			Background(d.card).Border(1, d.hairline).Children(func() {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Text(c, srv.Name).FontSize(13).Bold().TextColor(d.secondary).
					Grow(1).Shrink(1).Basis(0).MaxLines(1)
				refreshBtn := ui.ButtonBase(c).Label("刷新服务器 " + srv.Name).
					Shrink(0).Padding(2, 8).Radius(8).Background(ui.RGBA(255, 255, 255, 0.06))
				if refreshBtn.Hovered() {
					refreshBtn.Background(ui.RGBA(255, 255, 255, 0.12))
				}
				refreshBtn.Children(func() {
					label := "刷新"
					if !srv.Online {
						label = "立即重连"
					}
					ui.Text(c, label).FontSize(11.5).TextColor(d.Accent).NoWrap()
				})
				if refreshBtn.Clicked() {
					a.Host.RefreshOne(in.ID)
					c.Toast("正在刷新 " + srv.Name)
				}
			})

			if !srv.Online {
				reason := srv.Err
				if reason == "" {
					reason = "无法连接"
				}
				ui.Text(c, reason).FontSize(28).Bold().TextColor(d.Danger).MaxLines(1)
				if srv.Addr != "" {
					ui.Text(c, srv.Addr).FontSize(12).TextColor(d.muted).MaxLines(1)
				}
				return
			}

			ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(2).Children(func() {
					if srv.HasCPU {
						ui.Text(c, fmt.Sprintf("%.0f", math.Round(srv.CPU))).FontSize(38).Bold().TextColor(d.Text).NoWrap()
						ui.Text(c, "%").FontSize(16).TextColor(d.muted).NoWrap()
					} else {
						ui.Text(c, fmt.Sprintf("%.2f", srv.Load1)).FontSize(34).Bold().TextColor(d.Text).NoWrap()
						ui.Text(c, "Load").FontSize(14).TextColor(d.muted).NoWrap()
					}
				})
				if srv.MemTotal > 0 {
					memPct := serverPct(srv.MemUsed, srv.MemTotal)
					ui.Text(c, fmt.Sprintf("内存 %.0f%%", math.Round(memPct))).
						FontSize(13).TextColor(d.secondary).Shrink(0).NoWrap()
				}
			})

			var meta []string
			if srv.Hostname != "" && srv.Hostname != srv.Name {
				meta = append(meta, srv.Hostname)
			}
			if srv.Addr != "" {
				meta = append(meta, srv.Addr)
			}
			if srv.RTTMs >= 0 {
				if srv.RTTMs == 0 {
					meta = append(meta, "<1 ms")
				} else {
					meta = append(meta, fmt.Sprintf("%d ms", srv.RTTMs))
				}
			}
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, " · ")).FontSize(12).TextColor(d.muted).MaxLines(1)
			}
		})

		if !srv.Online {
			return
		}

		// Compute & memory bars card.
		ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
			Background(d.card).Border(1, d.hairline).Children(func() {
			// CPU & load averages.
			cpuRight := fmt.Sprintf("Load %.2f / %.2f / %.2f", srv.Load1, srv.Load5, srv.Load15)
			if srv.Cores > 0 {
				cpuRight = fmt.Sprintf("%d 核 · %s", srv.Cores, cpuRight)
			}
			cpuPct := sanitizePct(srv.CPU)
			if !srv.HasCPU && srv.Cores > 0 && !math.IsNaN(srv.Load1) && !math.IsInf(srv.Load1, 0) && srv.Load1 > 0 {
				cpuPct = sanitizePct(100 * srv.Load1 / float64(srv.Cores))
			}
			detailMetricBar(c, d, "CPU", cpuRight, cpuPct, serverBarColor(d, cpuPct, 80, 95, d.mint))

			// Memory.
			if srv.MemTotal > 0 {
				memPct := serverPct(srv.MemUsed, srv.MemTotal)
				memRight := fmt.Sprintf("%s / %s · %.0f%%",
					core.FormatBytes(srv.MemUsed), core.FormatBytes(srv.MemTotal), math.Round(memPct))
				detailMetricBar(c, d, "内存", memRight, memPct, serverBarColor(d, memPct, 85, 95, d.teal))
			}

			// Swap (shown only when configured on the host).
			if srv.SwapTotal > 0 {
				swapPct := serverPct(srv.SwapUsed, srv.SwapTotal)
				swapRight := fmt.Sprintf("%s / %s · %.0f%%",
					core.FormatBytes(srv.SwapUsed), core.FormatBytes(srv.SwapTotal), math.Round(swapPct))
				detailMetricBar(c, d, "Swap", swapRight, swapPct, serverBarColor(d, swapPct, 75, 90, d.amber))
			}
		})

		// Per-host CPU trend chart.
		if len(srv.CPUHistory) >= 2 {
			curCPU := sanitizePct(srv.CPU)
			if !srv.HasCPU {
				curCPU = sanitizePct(srv.CPUHistory[len(srv.CPUHistory)-1])
			}
			r := core.Reading{
				ID:    "cpu",
				Label: "CPU",
				Value: curCPU,
				Unit:  core.UnitPercent,
			}
			detailChartCard(c, d, r, srv.CPUHistory, accent)
		}

		// Network throughput card.
		if srv.NetIface != "" || srv.HasNetRate {
			ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
				Background(d.card).Border(1, d.hairline).Children(func() {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, "网络吞吐").FontSize(12.5).TextColor(d.muted).Shrink(0).NoWrap()
					if srv.NetIface != "" {
						ui.Text(c, srv.NetIface).FontSize(11.5).TextColor(d.muted).Shrink(0).NoWrap()
					}
				})
				ui.Row(c).Shrink(0).Gap(10).Children(func() {
					rxVal := "—"
					txVal := "—"
					if srv.HasNetRate {
						rxVal = formatRate(srv.NetRxRate)
						txVal = formatRate(srv.NetTxRate)
					}
					serverNetTile(c, d, "下行 ↓", rxVal, "累计 "+core.FormatBytes(srv.NetRxTotal), d.blue)
					serverNetTile(c, d, "上行 ↑", txVal, "累计 "+core.FormatBytes(srv.NetTxTotal), d.teal)
				})
			})
		}

		// Disk mounts card.
		if len(srv.Disks) > 0 {
			ui.Column(c).Shrink(0).Padding(14).Gap(10).Radius(dashCardR).
				Background(d.card).Border(1, d.hairline).Children(func() {
				ui.Text(c, "磁盘分区").FontSize(12.5).TextColor(d.muted)
				for _, dk := range srv.Disks {
					if dk.Total <= 0 {
						continue
					}
					pct := serverPct(dk.Used, dk.Total)
					right := fmt.Sprintf("可用 %s / %s · %.0f%%",
						core.FormatBytes(dk.Free), core.FormatBytes(dk.Total), math.Round(pct))
					detailMetricBar(c, d, dk.Mount, right, pct, serverBarColor(d, pct, 85, 95, d.blue))
				}
			})
		}

		// Host facts card.
		var facts []core.Fact
		if srv.Addr != "" {
			facts = append(facts, core.Fact{Label: "主机地址", Value: srv.Addr})
		}
		if srv.Hostname != "" {
			facts = append(facts, core.Fact{Label: "主机名", Value: srv.Hostname})
		}
		if srv.Kernel != "" {
			facts = append(facts, core.Fact{Label: "内核版本", Value: srv.Kernel})
		}
		if srv.Uptime > 0 {
			facts = append(facts, core.Fact{Label: "已运行", Value: core.FormatSpan(srv.Uptime)})
		}
		if len(facts) > 0 {
			a.detailFactsCard(c, d, "主机信息", facts)
		}
	})
}

func detailMetricBar(c *ui.Context, d dash, title, right string, pct float64, barColor ui.Color) {
	pct = sanitizePct(pct)
	ui.Column(c).Shrink(0).Gap(5).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(12.5).Bold().TextColor(d.Text).MaxWidth(150).MaxLines(1)
			ui.Text(c, right).FontSize(11.5).TextColor(d.secondary).
				Grow(1).Shrink(1).Basis(0).TextAlign(ui.End).MaxLines(1)
		})
		ui.Box(c).Shrink(0).Height(7).Draw(func(pt *ui.Painter, rect ui.Rect) {
			drawBar(pt, rect, d.track, clamp01(pct/100), barColor)
		})
	})
}

func serverNetTile(c *ui.Context, d dash, label, rate, total string, accent ui.Color) {
	ui.Column(c).Grow(1).Shrink(1).Basis(0).Padding(10, 12).Gap(3).Radius(12).
		Background(ui.RGBA(255, 255, 255, 0.03)).Border(1, d.hairline).Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(accent).NoWrap()
		ui.Text(c, rate).FontSize(16).Bold().TextColor(d.Text).MaxLines(1)
		ui.Text(c, total).FontSize(11).TextColor(d.muted).MaxLines(1)
	})
}

func serverTabKey(s core.Server) string {
	if s.Target != "" {
		return s.Target
	}
	return s.Name
}

func sanitizePct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func serverPct(used, total float64) float64 {
	if math.IsNaN(used) || math.IsInf(used, 0) || math.IsNaN(total) || math.IsInf(total, 0) || total <= 0 {
		return 0
	}
	return sanitizePct(100 * used / total)
}

func serverBarColor(d dash, pct, warn, crit float64, normal ui.Color) ui.Color {
	switch {
	case pct >= crit:
		return d.Danger
	case pct >= warn:
		return d.Warning
	default:
		return normal
	}
}

func serverAccent(d dash, s core.Server) ui.Color {
	if !s.Online {
		return d.Danger
	}
	memPct := serverPct(s.MemUsed, s.MemTotal)
	diskPct := 0.0
	for _, dk := range s.Disks {
		if p := serverPct(dk.Used, dk.Total); p > diskPct {
			diskPct = p
		}
	}
	loadRatio := 0.0
	if s.Cores > 0 {
		loadRatio = s.Load1 / float64(s.Cores)
	}
	switch {
	case (s.HasCPU && s.CPU >= 95) || memPct >= 95 || diskPct >= 95 || loadRatio >= 2.0:
		return d.Danger
	case (s.HasCPU && s.CPU >= 80) || memPct >= 85 || diskPct >= 85 || loadRatio >= 1.2:
		return d.Warning
	default:
		return d.mint
	}
}

func formatRate(bps float64) string {
	if math.IsNaN(bps) || math.IsInf(bps, 0) || bps < 0 {
		return "—"
	}
	if bps < 1024 {
		if bps < 1 {
			return "0 B/s"
		}
		return "<1 KB/s"
	}
	return core.FormatBytes(bps) + "/s"
}
