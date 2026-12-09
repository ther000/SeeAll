package panel

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

const (
	// TrayMenuWidth is the fixed DIP width of the custom Acrylic tray flyout.
	TrayMenuWidth = 264

	trayMenuPad       = 8
	trayMenuGap       = 6
	trayMenuStatusH   = 44
	trayMenuDevRowH   = 28
	trayMenuTileH     = 48
	trayMenuTimerH    = 24
	trayMenuSegH      = 26
	trayMenuGridRowH  = 25
	trayMenuActionH   = 30
	trayMenuSectionH  = 15
)

// TrayMenuActions bridges clicks inside the custom tray flyout back to the
// host window and lifecycle in package main.
type TrayMenuActions struct {
	PanelVisible bool
	Hotkey       string
	AwakeOn      bool
	AwakeUntil   time.Time

	OnOpenDashboard func()
	OnOpenDevice    func(id string)
	OnTogglePanel   func()
	OnTogglePin     func()
	OnToggleMini    func()
	OnSetAwake      func(d time.Duration) // <0 off, 0 forever, >0 timed
	OnSetTrayMode   func(mode string)
	OnSetAppearance func(mode string)
	OnRefresh       func()
	OnOpenSettings  func()
	OnOpenLogs      func()
	OnQuit          func()
	OnDismiss       func()
}

// TrayMenuHeight computes the exact DIP height needed for the tray flyout so
// it fits cleanly with zero scrollbar and zero dead space.
func (a *App) TrayMenuHeight() int {
	_, devices := dashSplit(a.sorted(a.Host.Instances()))
	onlineDevs := trayOnlineDevices(devices)
	devRows := (len(onlineDevs) + 1) / 2

	h := trayMenuPad*2 +
		trayMenuStatusH + trayMenuGap +
		trayMenuTileH + 4 + trayMenuTimerH + trayMenuGap +
		1 + trayMenuGap + // hairline
		trayMenuSectionH + 4 + trayMenuGridRowH*2 + 4 + trayMenuGap + // tray mode 3x2
		trayMenuSectionH + 4 + trayMenuSegH + trayMenuGap + // appearance 3-way
		1 + trayMenuGap + // hairline
		trayMenuActionH*3 + 2*2 + trayMenuGap + // toggle, refresh, settings|logs
		1 + trayMenuGap + // hairline
		trayMenuActionH // quit

	if devRows > 0 {
		h += devRows*trayMenuDevRowH + (devRows-1)*4 + trayMenuGap
	}
	return h
}

// TrayMenuContent wraps TrayMenuView as a mygo.Content for NewFlyout.
func (a *App) TrayMenuContent(act TrayMenuActions) mygo.Content {
	return ui.View(func(c *ui.Context) {
		a.TrayMenuView(c, act)
	})
}

// TrayMenuView renders the Acrylic glass tray right-click flyout sharing the
// dashboard's light/dark palette and translucency controls.
func (a *App) TrayMenuView(c *ui.Context, act TrayMenuActions) {
	d := dashForSurface(c, a.effectiveDark(c), a.Acrylic, a.AcrylicStrength, a.Opacity, a.PerPixelAlpha)
	if d.transparentBg {
		c.Root().Background(ui.Transparent)
	}
	instances := a.sorted(a.Host.Instances())
	machine, devices := dashSplit(instances)
	var snap core.Snapshot
	if machine != nil {
		snap = machine.Snapshot()
	}
	onlineDevs := trayOnlineDevices(devices)

	root := ui.Column(c).Fill().Padding(trayMenuPad).Gap(trayMenuGap).
		Gradient(d.canvasTop, d.canvasBot, 165)

	dismiss := func() {
		if act.OnDismiss != nil {
			act.OnDismiss()
		}
	}

	root.Children(func() {
		// 1. Live machine status card (click -> main dashboard).
		trayStatusCard(c, d, snap, func() {
			dismiss()
			if act.OnOpenDashboard != nil {
				act.OnOpenDashboard()
			}
		})

		// 1b. Online peripheral/plugin chips (click -> device detail page).
		if len(onlineDevs) > 0 {
			trayDeviceGrid(c, d, onlineDevs, func(id string) {
				dismiss()
				if act.OnOpenDevice != nil {
					act.OnOpenDevice(id)
				}
			})
		}

		// 2. Quick toggle tiles (Pin / Mini / Keep Awake) + 1-click awake timer strip.
		ui.Column(c).Shrink(0).Gap(4).Children(func() {
			awakeSub := "常亮"
			if act.AwakeOn {
				if !act.AwakeUntil.IsZero() {
					if rem := time.Until(act.AwakeUntil); rem >= time.Minute {
						awakeSub = core.FormatSpan(rem)
					} else {
						awakeSub = "<1分"
					}
				} else {
					awakeSub = "常亮中"
				}
			}
			ui.Row(c).Shrink(0).Gap(5).Children(func() {
				if trayToggleTile(c, d, "固定面板", "固定", iconPin, a.Pinned).Clicked() {
					if act.OnTogglePin != nil {
						act.OnTogglePin()
					}
					dismiss()
				}
				if trayToggleTile(c, d, "迷你悬浮条", "迷你条", iconMini, a.Mini).Clicked() {
					if act.OnToggleMini != nil {
						act.OnToggleMini()
					}
					dismiss()
				}
				if trayToggleTile(c, d, "切换屏幕常亮", awakeSub, iconAwake, act.AwakeOn).Clicked() {
					if act.OnSetAwake != nil {
						if act.AwakeOn {
							act.OnSetAwake(-1)
						} else {
							act.OnSetAwake(0)
						}
					}
					dismiss()
				}
			})

			// 1-click timer bar for Keep Awake.
			foreverOn := act.AwakeOn && act.AwakeUntil.IsZero()
			timers := []struct {
				label string
				dur   time.Duration
				on    bool
			}{
				{"30分", 30 * time.Minute, false},
				{"1时", time.Hour, false},
				{"2时", 2 * time.Hour, false},
				{"一直", 0, foreverOn},
			}
			ui.Row(c).Shrink(0).Gap(4).Children(func() {
				for _, tm := range timers {
					dur := tm.dur
					if trayMiniChip(c, d, "定时常亮 "+tm.label, tm.label, tm.on).Clicked() {
						if act.OnSetAwake != nil {
							act.OnSetAwake(dur)
						}
						dismiss()
					}
				}
			})
		})

		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)

		// 3. Tray icon metric selector (3x2 grid).
		curMode := a.Host.TrayMode()
		ui.Column(c).Shrink(0).Gap(4).Children(func() {
			ui.Text(c, "托盘数字").FontSize(11).FontWeight(600).TextColor(d.muted).Padding(0, 4).NoWrap()
			rows := [][]struct{ mode, label string }{
				{
					{app.TrayAuto, "自动"},
					{app.TrayMouse, "鼠标"},
					{app.TrayHealth, "健康"},
				},
				{
					{app.TrayCPU, "CPU"},
					{app.TrayMem, "内存"},
					{app.TrayTemp, "温度"},
				},
			}
			for _, row := range rows {
				ui.Row(c).Shrink(0).Gap(4).Children(func() {
					for _, item := range row {
						m := item.mode
						if trayGridChip(c, d, "托盘显示 "+item.label, item.label, curMode == m).Clicked() {
							if act.OnSetTrayMode != nil {
								act.OnSetTrayMode(m)
							}
						}
					}
				})
			}
		})

		// 4. Appearance 3-way segmented control.
		curApp := a.Host.Appearance()
		ui.Column(c).Shrink(0).Gap(4).Children(func() {
			ui.Text(c, "外观").FontSize(11).FontWeight(600).TextColor(d.muted).Padding(0, 4).NoWrap()
			opts := []struct{ mode, label string }{
				{app.AppearanceAuto, "跟随系统"},
				{app.AppearanceLight, "浅色"},
				{app.AppearanceDark, "深色"},
			}
			ui.Row(c).Shrink(0).Height(trayMenuSegH).Padding(2).Radius(8).Background(d.well).Gap(2).Children(func() {
				for _, opt := range opts {
					m := opt.mode
					if traySegOption(c, d, "外观 "+opt.label, opt.label, curApp == m).Clicked() {
						if act.OnSetAppearance != nil {
							act.OnSetAppearance(m)
						}
					}
				}
			})
		})

		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)

		// 5. Primary app actions.
		toggleText := "显示面板"
		if act.PanelVisible {
			toggleText = "隐藏面板"
		}
		hkHint := formatHotkeyHint(act.Hotkey)
		ui.Column(c).Shrink(0).Gap(2).Children(func() {
			if trayActionRow(c, d, toggleText, iconExpand, hkHint, false).Clicked() {
				dismiss()
				if act.OnTogglePanel != nil {
					act.OnTogglePanel()
				}
			}
			if trayActionRow(c, d, "刷新全部", iconRefresh, "Ctrl+R", false).Clicked() {
				dismiss()
				if act.OnRefresh != nil {
					act.OnRefresh()
				}
			}
			ui.Row(c).Shrink(0).Gap(4).Children(func() {
				if traySplitAction(c, d, "设置", iconGear).Clicked() {
					dismiss()
					if act.OnOpenSettings != nil {
						act.OnOpenSettings()
					}
				}
				if traySplitAction(c, d, "日志目录", iconFolder).Clicked() {
					dismiss()
					if act.OnOpenLogs != nil {
						act.OnOpenLogs()
					}
				}
			})
		})

		ui.Box(c).Shrink(0).Height(1).Background(d.hairline)

		// 6. Quit action with danger hover tint.
		if trayActionRow(c, d, "退出 SeeAll", iconPower, "", true).Clicked() {
			dismiss()
			if act.OnQuit != nil {
				act.OnQuit()
			}
		}
	})
}

func trayOnlineDevices(devices []*app.Instance) []*app.Instance {
	out := make([]*app.Instance, 0, len(devices))
	for _, in := range devices {
		snap := in.Snapshot()
		if in.Manifest().HideWhenOffline && len(snap.Readings) == 0 {
			continue
		}
		out = append(out, in)
	}
	return out
}

func trayStatusCard(c *ui.Context, d dash, snap core.Snapshot, onClick func()) {
	btn := ui.ButtonBase(c).Label("打开主面板").Shrink(0).Height(trayMenuStatusH).
		Radius(10).Padding(0, 10).Background(d.well)
	if btn.Hovered() {
		btn.Background(d.wellHover)
	}
	btn.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Gap(8).Children(func() {
			dotCol := d.mint
			scoreText := "本机"
			if snap.Health > 0 {
				dotCol = dashScoreColor(d, snap.Health)
				scoreText = fmt.Sprintf("%d", snap.Health)
				if snap.HealthNote != "" {
					scoreText += " " + snap.HealthNote
				}
			}
			ui.Box(c).Shrink(0).Size(7, 7).Radius(3.5).Background(dotCol)
			ui.Text(c, scoreText).FontSize(13).FontWeight(600).FontFeatures("tnum").
				TextColor(d.Text).NoWrap()

			var metrics []string
			if r, ok := snap.Reading("cpu"); ok {
				if v := r.Format(); v != "" {
					metrics = append(metrics, "CPU "+v)
				}
			}
			if r, ok := snap.Reading("mem"); ok {
				if v := r.Format(); v != "" {
					metrics = append(metrics, "内存 "+v)
				}
			}
			ui.Row(c).Grow(1).Shrink(1).Basis(0).Justify(ui.End).AlignItems(ui.Center).Gap(4).Children(func() {
				if len(metrics) > 0 {
					ui.Text(c, strings.Join(metrics, " · ")).FontSize(11).FontFeatures("tnum").
						TextColor(d.secondary).MaxLines(1).MaxWidth(136)
				}
				ui.Icon(c, iconChevron).FontSize(11).TextColor(d.muted)
			})
		})
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
}

func trayDeviceGrid(c *ui.Context, d dash, devices []*app.Instance, onOpen func(id string)) {
	ui.Column(c).Shrink(0).Gap(4).Children(func() {
		for i := 0; i < len(devices); i += 2 {
			row := devices[i:min(i+2, len(devices))]
			ui.Row(c).Shrink(0).Gap(4).Children(func() {
				for _, in := range row {
					id := in.ID
					snap := in.Snapshot()
					val := ""
					if r, ok := snap.Lead(); ok {
						val = r.Format()
					}
					if val == "" {
						val = snap.Status.String()
					}
					btn := ui.ButtonBase(c).Label("查看" + in.Name).Grow(1).Shrink(1).Basis(0).
						Height(trayMenuDevRowH).Radius(8).Padding(0, 8).Background(d.well)
					if btn.Hovered() {
						btn.Background(d.wellHover)
					}
					btn.Children(func() {
						ui.Row(c).Fill().AlignItems(ui.Center).Gap(5).Children(func() {
							ui.Icon(c, trayDeviceIcon(in.ID, snap)).FontSize(12).TextColor(d.secondary)
							ui.Text(c, in.Name).FontSize(11.5).FontWeight(500).TextColor(d.Text).
								Grow(1).Shrink(1).Basis(0).MaxLines(1)
							ui.Text(c, val).FontSize(11.5).FontWeight(600).FontFeatures("tnum").
								TextColor(d.secondary).NoWrap()
						})
					})
					if btn.Clicked() && onOpen != nil {
						onOpen(id)
					}
				}
			})
		}
	})
}

func trayDeviceIcon(id string, snap core.Snapshot) *ui.SVG {
	switch id {
	case "mouse":
		return iconMouse
	case "bluetooth":
		if len(snap.Peripherals) > 0 && snap.Peripherals[0].Kind == "headphones" {
			return iconHeadphones
		}
		return iconBluetooth
	case "gamepad":
		return iconGamepad
	case "phoneaudio":
		return iconPhoneAudio
	case "servers":
		return iconServer
	case "services":
		return iconService
	case "docker":
		return iconDocker
	case "ai":
		return iconAI
	default:
		return iconGauge
	}
}

func trayToggleTile(c *ui.Context, d dash, label, title string, icon *ui.SVG, on bool) ui.Element {
	btn := ui.ButtonBase(c).Label(label).Grow(1).Shrink(1).Basis(0).
		Height(trayMenuTileH).Radius(9).Center()
	fg := d.secondary
	bg := d.well
	activeAlpha := float32(0.16)
	if d.Dark {
		activeAlpha = 0.24
	}
	switch {
	case on && btn.Hovered():
		bg = d.Accent.Alpha(activeAlpha + 0.08)
		fg = d.Accent
	case on:
		bg = d.Accent.Alpha(activeAlpha)
		fg = d.Accent
	case btn.Hovered():
		bg = d.wellHover
		fg = d.Text
	}
	btn.Background(bg)
	btn.Children(func() {
		ui.Column(c).Center().Gap(3).Children(func() {
			ui.Icon(c, icon).FontSize(15).TextColor(fg)
			ui.Text(c, title).FontSize(11).FontWeight(500).TextColor(fg).MaxLines(1)
		})
	})
	return btn
}

func trayMiniChip(c *ui.Context, d dash, label, text string, on bool) ui.Element {
	btn := ui.ButtonBase(c).Label(label).Grow(1).Shrink(1).Basis(0).
		Height(trayMenuTimerH).Radius(6).Center()
	fg := d.muted
	bg := d.well
	if on {
		alpha := float32(0.16)
		if d.Dark {
			alpha = 0.24
		}
		bg = d.Accent.Alpha(alpha)
		fg = d.Accent
	} else if btn.Hovered() {
		bg = d.wellHover
		fg = d.Text
	}
	btn.Background(bg)
	btn.Children(func() {
		ui.Text(c, text).FontSize(10.5).FontWeight(500).TextColor(fg).NoWrap()
	})
	return btn
}

func trayGridChip(c *ui.Context, d dash, label, text string, active bool) ui.Element {
	btn := ui.ButtonBase(c).Label(label).Grow(1).Shrink(1).Basis(0).
		Height(trayMenuGridRowH).Radius(7).Center()
	fg := d.secondary
	bg := d.well
	weight := 500
	if active {
		alpha := float32(0.16)
		if d.Dark {
			alpha = 0.26
		}
		bg = d.Accent.Alpha(alpha)
		fg = d.Accent
		weight = 600
	} else if btn.Hovered() {
		bg = d.wellHover
		fg = d.Text
	}
	btn.Background(bg)
	btn.Children(func() {
		ui.Text(c, text).FontSize(11.5).FontWeight(weight).TextColor(fg).NoWrap()
	})
	return btn
}

func traySegOption(c *ui.Context, d dash, label, text string, active bool) ui.Element {
	btn := ui.ButtonBase(c).Label(label).Grow(1).Shrink(1).Basis(0).
		Fill().Radius(6).Center()
	fg := d.secondary
	weight := 500
	if active {
		btn.Background(d.thumbBg)
		fg = d.Text
		weight = 600
	} else if btn.Hovered() {
		fg = d.Text
	}
	btn.Children(func() {
		ui.Text(c, text).FontSize(11.5).FontWeight(weight).TextColor(fg).NoWrap()
	})
	return btn
}

func trayActionRow(c *ui.Context, d dash, text string, icon *ui.SVG, shortcut string, danger bool) ui.Element {
	btn := ui.ButtonBase(c).Label(text).Shrink(0).Height(trayMenuActionH).
		Radius(7).Padding(0, 8)
	fg := d.Text
	ic := d.secondary
	if btn.Hovered() {
		if danger {
			btn.Background(d.Danger.Alpha(0.14))
			fg = d.Danger
			ic = d.Danger
		} else {
			btn.Background(d.rowHover)
			ic = d.Text
		}
	}
	btn.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icon).FontSize(13.5).TextColor(ic)
			ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(fg).
				Grow(1).Shrink(1).Basis(0).MaxLines(1)
			if shortcut != "" {
				ui.Text(c, shortcut).FontSize(10.5).FontFeatures("tnum").TextColor(d.muted).NoWrap()
			}
		})
	})
	return btn
}

func traySplitAction(c *ui.Context, d dash, text string, icon *ui.SVG) ui.Element {
	btn := ui.ButtonBase(c).Label(text).Grow(1).Shrink(1).Basis(0).
		Height(trayMenuActionH).Radius(7).Padding(0, 8)
	ic := d.secondary
	if btn.Hovered() {
		btn.Background(d.rowHover)
		ic = d.Text
	}
	btn.Children(func() {
		ui.Row(c).Fill().Center().Gap(6).Children(func() {
			ui.Icon(c, icon).FontSize(13).TextColor(ic)
			ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(d.Text).NoWrap()
		})
	})
	return btn
}

func formatHotkeyHint(hk string) string {
	if hk == "" || hk == app.HotkeyNone {
		return ""
	}
	s := strings.ReplaceAll(hk, "CmdOrCtrl", "Ctrl")
	s = strings.ReplaceAll(s, "CommandOrControl", "Ctrl")
	return s
}
