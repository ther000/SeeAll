package panel

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

func (a *App) detailDockerBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot) {
	containers := snap.Containers
	running, crashed := 0, 0
	for _, ct := range containers {
		if ct.State == "running" {
			running++
		}
		if ct.State == "dead" || ct.State == "restarting" || (ct.State == "exited" && ct.HasExit && ct.ExitCode != 0) {
			crashed++
		}
	}

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(14).Children(func() {
		dashSurface(c, d).Padding(16).Gap(8).Children(func() {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				detailHeroValue(c, d, fmt.Sprintf("%d", running), fmt.Sprintf("/ %d 运行中", len(containers)), snap.Subtitle)
				refreshBtn := ui.ButtonBase(c).Label("刷新容器列表").Shrink(0).Padding(4, 9).Radius(7)
				if refreshBtn.Hovered() {
					refreshBtn.Background(d.pill)
				}
				refreshBtn.Children(func() {
					ui.Text(c, "刷新").FontSize(12).FontWeight(500).TextColor(d.Accent).NoWrap()
				})
				if refreshBtn.Clicked() {
					a.Host.RefreshOne(in.ID)
				}
			})
			if crashed > 0 {
				ui.Text(c, fmt.Sprintf("%d 个容器异常退出或重启中", crashed)).FontSize(12).FontWeight(500).TextColor(d.Danger)
			}
		})

		if len(containers) == 0 {
			dashSurface(c, d).Padding(16).Children(func() {
				ui.Text(c, "当前没有本机 Docker 容器").FontSize(12.5).TextColor(d.muted)
			})
			return
		}

		a.detailDockerLogCard(c, d)

		ui.Column(c).Shrink(0).Gap(6).Children(func() {
			detailSectionLabel(c, d, fmt.Sprintf("容器列表（%d）", len(containers)))
			dashSurface(c, d).Padding(4, 12).Children(func() {
				for i, ct := range containers {
					if i > 0 {
						ui.Box(c).Shrink(0).Height(1).MarginX(4).Background(d.hairline)
					}
					a.dockerContainerRow(c, d, in, ct)
				}
			})
		})
	})
}

func (a *App) dockerContainerRow(c *ui.Context, d dash, in *app.Instance, ct core.Container) {
	isRun := ct.State == "running"
	isBad := ct.State == "dead" || ct.State == "restarting" || (ct.State == "exited" && ct.HasExit && ct.ExitCode != 0)
	dotCol := d.muted
	if isRun {
		dotCol = d.mint
	} else if isBad {
		dotCol = d.Danger
	}

	row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(9, 4).Radius(7)
	tip := ct.Image
	if ct.Status != "" {
		tip += " · " + ct.Status
	}
	if ct.Ports != "" {
		tip += " · " + ct.Ports
	}
	row.Tooltip(tip)
	hovered := row.Hovered()
	if hovered {
		row.Background(d.rowHover)
	}
	row.Children(func() {
		ui.Box(c).Shrink(0).Size(7, 7).Radius(4).Background(dotCol)
		ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(2).Children(func() {
			ui.Text(c, ct.Name).FontSize(12.5).FontWeight(600).TextColor(d.Text).MaxLines(1)
			sub := ct.Image
			if ct.Ports != "" {
				sub += " · " + ct.Ports
			}
			ui.Text(c, sub).FontSize(11).FontFeatures("tnum").TextColor(d.muted).MaxLines(1)
		})
		if hovered && (a.OnDockerAction != nil || a.OnDockerLogs != nil) {
			pipePath := in.Settings().Get("pipe")
			ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
				if a.OnDockerLogs != nil {
					if dockerActionBtn(c, d, "查看日志 "+ct.Name, "日志", d.secondary).Clicked() {
						a.fetchDockerLogs(pipePath, ct)
					}
				}
				if a.OnDockerAction != nil {
					if isRun {
						if dockerActionBtn(c, d, "重启容器 "+ct.Name, "重启", d.Accent).Clicked() {
							a.runDockerAction(c, in.ID, pipePath, ct, "restart", "已重启 "+ct.Name)
						}
						if dockerActionBtn(c, d, "停止容器 "+ct.Name, "停止", d.Danger).Clicked() {
							a.runDockerAction(c, in.ID, pipePath, ct, "stop", "已停止 "+ct.Name)
						}
					} else {
						if dockerActionBtn(c, d, "启动容器 "+ct.Name, "启动", d.mintText).Clicked() {
							a.runDockerAction(c, in.ID, pipePath, ct, "start", "已启动 "+ct.Name)
						}
					}
				}
			})
		} else {
			stCol := d.muted
			if isBad {
				stCol = d.Danger
			} else if isRun {
				stCol = d.secondary
			}
			statusText := ct.Status
			if statusText == "" {
				statusText = ct.State
			}
			ui.Text(c, statusText).FontSize(11.5).FontFeatures("tnum").TextColor(stCol).
				MaxWidth(120).TextAlign(ui.End).MaxLines(1)
		}
	})
}

func dockerActionBtn(c *ui.Context, d dash, label, text string, col ui.Color) ui.Element {
	btn := ui.ButtonBase(c).Label(label).Padding(2, 7).Radius(6).Background(col.Alpha(0.12)).Shrink(0)
	if btn.Hovered() {
		btn.Background(col.Alpha(0.20))
	}
	btn.Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(col).NoWrap()
	})
	return btn
}

func (a *App) fetchDockerLogs(pipePath string, ct core.Container) {
	if a.OnDockerLogs == nil {
		return
	}
	a.dockerLogMu.Lock()
	a.dockerLogGen++
	gen := a.dockerLogGen
	a.dockerLogID = ct.ID
	a.dockerLogName = ct.Name
	a.dockerLogText = ""
	a.dockerLogErr = ""
	a.dockerLogLoading = true
	a.dockerLogMu.Unlock()

	a.OnDockerLogs(pipePath, ct.ID, func(logs string, err error) {
		a.dockerLogMu.Lock()
		if a.dockerLogGen == gen {
			a.dockerLogLoading = false
			if err != nil {
				a.dockerLogErr = err.Error()
			} else {
				a.dockerLogText = logs
			}
		}
		a.dockerLogMu.Unlock()
	})
}

func (a *App) detailDockerLogCard(c *ui.Context, d dash) {
	a.dockerLogMu.Lock()
	id := a.dockerLogID
	name := a.dockerLogName
	text := a.dockerLogText
	errText := a.dockerLogErr
	loading := a.dockerLogLoading
	a.dockerLogMu.Unlock()
	if id == "" {
		return
	}
	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 4).Children(func() {
			ui.Text(c, "最近日志 · "+name).FontSize(12).FontWeight(600).TextColor(d.muted).MaxLines(1).Grow(1).Shrink(1).Basis(0)
			ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				if text != "" && a.OnCopy != nil {
					copyBtn := ui.ButtonBase(c).Label("复制容器日志").Padding(2, 6).Radius(6)
					if copyBtn.Hovered() {
						copyBtn.Background(d.pill)
					}
					copyBtn.Children(func() {
						ui.Text(c, "复制").FontSize(11.5).FontWeight(500).TextColor(d.Accent).NoWrap()
					})
					if copyBtn.Clicked() {
						a.OnCopy(text)
						c.Toast("已复制容器日志")
					}
				}
				closeBtn := ui.ButtonBase(c).Label("关闭容器日志").Padding(2, 6).Radius(6)
				if closeBtn.Hovered() {
					closeBtn.Background(d.pill)
				}
				closeBtn.Children(func() {
					ui.Text(c, "关闭").FontSize(11.5).FontWeight(500).TextColor(d.muted).NoWrap()
				})
				if closeBtn.Clicked() {
					a.dockerLogMu.Lock()
					a.dockerLogID = ""
					a.dockerLogText = ""
					a.dockerLogErr = ""
					a.dockerLogLoading = false
					a.dockerLogMu.Unlock()
				}
			})
		})
		dashSurface(c, d).Padding(12, 14).Children(func() {
			switch {
			case loading:
				ui.Text(c, "正在拉取最近 30 行日志…").FontSize(12).TextColor(d.muted)
			case errText != "":
				ui.Text(c, "拉取日志失败："+errText).FontSize(12).TextColor(d.Danger)
			case text == "":
				ui.Text(c, "该容器暂无日志输出").FontSize(12).TextColor(d.muted)
			default:
				ui.Text(c, text).FontSize(11).FontFeatures("tnum").TextColor(d.secondary).MaxLines(14)
			}
		})
	})
}

func (a *App) runDockerAction(c *ui.Context, instID, pipePath string, ct core.Container, action, okToast string) {
	if a.OnDockerAction == nil {
		return
	}
	if err := a.OnDockerAction(pipePath, ct.ID, action); err != nil {
		c.Toast(ct.Name + " 操作失败：" + err.Error())
		return
	}
	c.Toast(okToast)
	a.Host.RefreshOne(instID)
}

func (a *App) detailAIBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot) {
	models := snap.AIModels
	var totalVRAM float64
	for _, m := range models {
		totalVRAM += m.VRAMBytes
	}

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(14).Children(func() {
		dashSurface(c, d).Padding(16).Gap(6).Children(func() {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				val, unit := "空闲", ""
				if totalVRAM > 0 {
					val, unit = splitUnit(core.FormatBytes(totalVRAM))
				} else if len(models) > 0 {
					val, unit = fmt.Sprintf("%d", len(models)), "个模型"
				}
				detailHeroValue(c, d, val, unit, snap.Subtitle)
				refreshBtn := ui.ButtonBase(c).Label("刷新本地 AI").Shrink(0).Padding(4, 9).Radius(7)
				if refreshBtn.Hovered() {
					refreshBtn.Background(d.pill)
				}
				refreshBtn.Children(func() {
					ui.Text(c, "刷新").FontSize(12).FontWeight(500).TextColor(d.Accent).NoWrap()
				})
				if refreshBtn.Clicked() {
					a.Host.RefreshOne(in.ID)
				}
			})
		})

		if len(models) == 0 {
			dashSurface(c, d).Padding(16).Children(func() {
				ui.Text(c, "推理服务在线，当前没有驻留显存的模型").FontSize(12.5).TextColor(d.muted)
			})
			return
		}

		ui.Column(c).Shrink(0).Gap(6).Children(func() {
			detailSectionLabel(c, d, fmt.Sprintf("已加载模型（%d）", len(models)))
			dashSurface(c, d).Clip().Children(func() {
				for i, m := range models {
					if i > 0 {
						ui.Box(c).Shrink(0).Height(1).MarginX(16).Background(d.hairline)
					}
					a.aiModelRow(c, d, in.ID, m)
				}
			})
		})
	})
}

func (a *App) aiModelRow(c *ui.Context, d dash, instID string, m core.AIModel) {
	var meta []string
	meta = append(meta, m.Engine)
	if m.ParamSize != "" {
		meta = append(meta, m.ParamSize)
	}
	if m.Quant != "" {
		meta = append(meta, m.Quant)
	}
	if m.VRAMBytes > 0 {
		meta = append(meta, "显存 "+core.FormatBytes(m.VRAMBytes))
	}

	ui.Column(c).Shrink(0).Padding(12, 16).Gap(7).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(2).Children(func() {
				ui.Text(c, m.Name).FontSize(13).FontWeight(600).TextColor(d.Text).MaxLines(1)
				ui.Text(c, strings.Join(meta, " · ")).FontSize(11.5).FontFeatures("tnum").
					TextColor(d.muted).MaxLines(1)
			})
			ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				if m.CanInterrupt && a.OnInterruptAI != nil {
					ibtn := ui.ButtonBase(c).Label("中断任务 "+m.Name).
						Tooltip("中断正在执行的 "+m.Engine+" 任务").
						Padding(4, 9).Radius(7).Background(d.Warning.Alpha(0.14)).Shrink(0)
					if ibtn.Hovered() {
						ibtn.Background(d.Warning.Alpha(0.22))
					}
					ibtn.Children(func() {
						ui.Text(c, "中断").FontSize(11.5).FontWeight(600).TextColor(d.Warning).NoWrap()
					})
					if ibtn.Clicked() {
						if err := a.OnInterruptAI(m.Engine, m.Endpoint); err != nil {
							c.Toast("中断失败：" + err.Error())
						} else {
							c.Toast("已发送中断请求")
							a.Host.RefreshOne(instID)
						}
					}
				}
				if m.CanUnload && a.OnUnloadAI != nil {
					btnText := "卸载"
					tipText := "从显存卸载 " + m.Name
					okToast := "已卸载 " + m.Name
					if strings.EqualFold(m.Engine, "ComfyUI") {
						btnText = "释放显存"
						tipText = "释放 ComfyUI 驻留模型与显存缓存"
						okToast = "已释放 ComfyUI 显存"
					}
					btn := ui.ButtonBase(c).Label("卸载模型 "+m.Name).
						Tooltip(tipText).
						Padding(4, 9).Radius(7).Background(d.Danger.Alpha(0.12)).Shrink(0)
					if btn.Hovered() {
						btn.Background(d.Danger.Alpha(0.20))
					}
					btn.Children(func() {
						ui.Text(c, btnText).FontSize(11.5).FontWeight(600).TextColor(d.Danger).NoWrap()
					})
					if btn.Clicked() {
						if err := a.OnUnloadAI(m.Engine, m.Endpoint, m.Name); err != nil {
							c.Toast("卸载失败：" + err.Error())
						} else {
							c.Toast(okToast)
							a.Host.RefreshOne(instID)
						}
					}
				}
			})
		})
		if m.SizeBytes > 0 && m.VRAMBytes > 0 {
			gpuPct := clamp01(m.VRAMBytes / m.SizeBytes)
			ui.Box(c).Shrink(0).Height(6).Draw(func(pt *ui.Painter, rect ui.Rect) {
				drawBar(pt, rect, d.track, gpuPct, d.Accent)
			})
		}
	})
}

func (a *App) detailPhoneAudioBody(c *ui.Context, d dash, in *app.Instance, snap core.Snapshot) {
	devs := snap.AudioDevices
	var active *core.AudioDevice
	for i := range devs {
		if devs[i].Connected {
			active = &devs[i]
			break
		}
	}

	heroVal := "待连接"
	heroDot := d.muted
	heroCol := d.Text
	if active != nil {
		heroVal = "播放中"
		heroDot = d.mint
		heroCol = d.mintText
	} else if len(devs) == 0 {
		heroVal = "未配对"
	}

	ui.Scroll(c).Fill().Padding(12, dashGutter, dashBottom, dashGutter).Gap(14).Children(func() {
		dashSurface(c, d).Padding(16).Gap(10).Children(func() {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(4).Children(func() {
					ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(7).Children(func() {
						ui.Box(c).Shrink(0).Size(8, 8).Radius(4).Background(heroDot)
						ui.Text(c, heroVal).FontSize(22).FontWeight(600).TextColor(heroCol).NoWrap()
						if active == nil && len(devs) > 0 {
							ui.Text(c, fmt.Sprintf("%d 台可用", len(devs))).FontSize(12.5).TextColor(d.muted).NoWrap()
						}
					})
					if snap.Subtitle != "" {
						ui.Text(c, snap.Subtitle).FontSize(12).TextColor(d.secondary).Wrap()
					}
				})
				ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
					if active != nil && a.OnPhoneAudioDisconnect != nil {
						discBtn := ui.ButtonBase(c).Label("断开手机音频").Shrink(0).
							Padding(4, 10).Radius(7).Background(d.Danger.Alpha(0.12))
						if discBtn.Hovered() {
							discBtn.Background(d.Danger.Alpha(0.20))
						}
						discBtn.Children(func() {
							ui.Text(c, "断开").FontSize(12).FontWeight(600).TextColor(d.Danger).NoWrap()
						})
						if discBtn.Clicked() {
							if err := a.OnPhoneAudioDisconnect(); err != nil {
								c.Toast("断开失败：" + err.Error())
							} else {
								c.Toast("已断开手机音频")
							}
						}
					}
					refreshBtn := ui.ButtonBase(c).Label("刷新蓝牙音频设备").Shrink(0).Padding(4, 9).Radius(7)
					if refreshBtn.Hovered() {
						refreshBtn.Background(d.pill)
					}
					refreshBtn.Children(func() {
						ui.Text(c, "刷新").FontSize(12).FontWeight(500).TextColor(d.Accent).NoWrap()
					})
					if refreshBtn.Clicked() {
						a.Host.RefreshOne(in.ID)
					}
				})
			})
			if snap.Err != "" {
				ui.Text(c, snap.Err).FontSize(11.5).TextColor(d.Warning).Wrap()
			}
		})

		if len(devs) == 0 {
			dashSurface(c, d).Padding(16).Gap(10).Children(func() {
				ui.Text(c, "请先在 Windows 蓝牙设置中与手机完成配对，然后点上方「刷新」。").
					FontSize(12.5).TextColor(d.secondary).Wrap()
				if a.OnOpen != nil {
					ui.Row(c).Shrink(0).Children(func() {
						openBtn := ui.ButtonBase(c).Label("打开系统蓝牙设置").Shrink(0).
							Padding(6, 12).Radius(7).Background(d.Accent.Alpha(0.14))
						if openBtn.Hovered() {
							openBtn.Background(d.Accent.Alpha(0.22))
						}
						openBtn.Children(func() {
							ui.Text(c, "打开蓝牙设置").FontSize(12).FontWeight(600).TextColor(d.Accent).NoWrap()
						})
						if openBtn.Clicked() {
							if err := a.OnOpen("ms-settings:bluetooth"); err != nil {
								c.Toast("无法打开蓝牙设置：" + err.Error())
							}
						}
					})
				}
			})
			return
		}

		ui.Column(c).Shrink(0).Gap(6).Children(func() {
			detailSectionLabel(c, d, fmt.Sprintf("已配对音频设备（%d）", len(devs)))
			dashSurface(c, d).Padding(4, 12).Children(func() {
				for i, dev := range devs {
					if i > 0 {
						ui.Box(c).Shrink(0).Height(1).MarginX(4).Background(d.hairline)
					}
					a.phoneAudioDeviceRow(c, d, dev)
				}
			})
		})
	})
}

func (a *App) phoneAudioDeviceRow(c *ui.Context, d dash, dev core.AudioDevice) {
	dotCol := d.muted
	statusText := "未连接"
	if dev.Connected {
		dotCol = d.mint
		statusText = "正在播放手机声音"
	} else if dev.Connecting {
		dotCol = d.Accent
		statusText = "正在建立蓝牙连接…"
	}

	row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(10).Padding(10, 4).Radius(7)
	if row.Hovered() {
		row.Background(d.rowHover)
	}
	row.Children(func() {
		ui.Box(c).Shrink(0).Size(7, 7).Radius(4).Background(dotCol)
		ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(2).Children(func() {
			ui.Text(c, dev.Name).FontSize(13).FontWeight(600).TextColor(d.Text).MaxLines(1)
			ui.Text(c, statusText).FontSize(11.5).TextColor(d.muted).MaxLines(1)
		})
		switch {
		case dev.Connected && a.OnPhoneAudioDisconnect != nil:
			btn := ui.ButtonBase(c).Label("断开 "+dev.Name).Shrink(0).
				Padding(4, 10).Radius(7).Background(d.Danger.Alpha(0.12))
			if btn.Hovered() {
				btn.Background(d.Danger.Alpha(0.20))
			}
			btn.Children(func() {
				ui.Text(c, "断开").FontSize(11.5).FontWeight(600).TextColor(d.Danger).NoWrap()
			})
			if btn.Clicked() {
				if err := a.OnPhoneAudioDisconnect(); err != nil {
					c.Toast("断开失败：" + err.Error())
				} else {
					c.Toast("已断开 " + dev.Name)
				}
			}
		case dev.Connecting:
			ui.Box(c).Shrink(0).Padding(4, 10).Radius(7).Background(d.pill).Children(func() {
				ui.Text(c, "连接中…").FontSize(11.5).FontWeight(500).TextColor(d.muted).NoWrap()
			})
		case a.OnPhoneAudioConnect != nil:
			btn := ui.ButtonBase(c).Label("连接 "+dev.Name).Shrink(0).
				Padding(4, 10).Radius(7).Background(d.Accent.Alpha(0.14))
			if btn.Hovered() {
				btn.Background(d.Accent.Alpha(0.22))
			}
			btn.Children(func() {
				ui.Text(c, "连接").FontSize(11.5).FontWeight(600).TextColor(d.Accent).NoWrap()
			})
			if btn.Clicked() {
				if err := a.OnPhoneAudioConnect(dev.ID); err != nil {
					c.Toast("连接失败：" + err.Error())
				} else {
					c.Toast("正在连接 " + dev.Name)
				}
			}
		}
	})
}
