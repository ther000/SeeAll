package panel

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/plugin"
)

// settings renders a clean Apple-native inset grouped preferences screen:
// quiet section headings outside white/elevated cards, zero decorative chrome.
func (a *App) settings(c *ui.Context, p palette, instances []*app.Instance) {
	ui.Scroll(c).Fill().Padding(12, Gutter, dashBottom, Gutter).Gap(16).Children(func() {
		// Group 1: App appearance, launch, shortcut, opacity.
		ui.Column(c).Shrink(0).Gap(6).Children(func() {
			label(c, p, "应用")
			card(c, p).Children(func() {
				a.appearanceRow(c, p)
				hline(c, p)
				controlRow(c, p, "开机自启", "登录后在托盘里待命", func() {
					on := a.Host.StartAtLogin()
					if ui.Switch(c, &on).Label("开机自启").Changed() {
						if err := mygo.App.SetOpenAtLogin(on); err != nil {
							c.Toast("改不了开机自启：" + err.Error())
							return
						}
						a.Host.SetStartAtLogin(on)
					}
				})
				hline(c, p)
				a.hotkeyRow(c, p)
				hline(c, p)
				a.opacityRow(c, p)
				hline(c, p)
				a.acrylicRow(c, p)
			})
		})

		// Group 2: Tray icon & floating mini bar.
		ui.Column(c).Shrink(0).Gap(6).Children(func() {
			label(c, p, "托盘与悬浮条")
			card(c, p).Children(func() {
				a.trayModeRow(c, p)
				hline(c, p)
				a.trayAlertRow(c, p)
				hline(c, p)
				a.miniPresetRow(c, p)
				hline(c, p)
				a.fullscreenHideRow(c, p)
			})
		})

		// Group 3+: Built-in monitor plugin settings.
		for _, in := range a.sorted(instances) {
			if len(in.Manifest().Settings) == 0 {
				continue
			}
			a.instanceCard(c, p, in)
		}
	})
}

var appearanceOptions = []plugin.Option{
	{Value: app.AppearanceAuto, Label: "跟随系统"},
	{Value: app.AppearanceLight, Label: "浅色"},
	{Value: app.AppearanceDark, Label: "深色"},
}

func (a *App) appearanceRow(c *ui.Context, p palette) {
	labels, lookup := optionLabels(appearanceOptions)
	shown, ok := labelOf(appearanceOptions, a.Host.Appearance())
	if !ok {
		shown = appearanceOptions[0].Label
	}
	controlRow(c, p, "外观", "自动跟随 Windows 浅色与深色", func() {
		if ui.Select(c, &shown, labels).Label("外观").Changed() {
			next := lookup[shown]
			a.Host.SetAppearance(next)
			if a.OnAppearance != nil {
				a.OnAppearance(next)
			}
		}
	})
}

func (a *App) opacityRow(c *ui.Context, p palette) {
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "不透明度").FontSize(13).FontWeight(500).TextColor(p.Text).Grow(1)
			ui.Text(c, fmt.Sprintf("%d%%", int(a.Opacity*100+0.5))).
				FontSize(12.5).FontWeight(600).FontFeatures("tnum").
				TextColor(p.TextMuted).Width(38).TextAlign(ui.End).NoWrap()
		})
		value := a.Opacity * 100
		slider := ui.Slider(c, &value, app.MinPanelOpacity*100, 100).Label("面板不透明度").
			Step(1).FillWidth()
		if slider.Changed() {
			a.setOpacity(value/100, slider.Pressed())
		} else if !slider.Pressed() && a.opacityDirty {
			a.setOpacity(a.Opacity, false)
		}
	})
}

func (a *App) setOpacity(v float64, dragging bool) {
	a.Opacity = clamp01(v)
	a.OnOpacity(a.Opacity)
	a.opacityDirty = true
	if !dragging {
		a.opacityDirty = false
		a.Host.SetPanelOpacity(a.Opacity)
	}
}

func (a *App) acrylicRow(c *ui.Context, p palette) {
	ui.Column(c).Gap(8).Children(func() {
		controlRow(c, p, "亚克力背景", "Win11 毛玻璃半透明效果", func() {
			on := a.Acrylic
			if ui.Switch(c, &on).Label("切换亚克力背景").Changed() {
				a.Acrylic = on
				a.Host.SetAcrylic(on)
				if a.OnAcrylic != nil {
					a.OnAcrylic(on)
				}
			}
		})
		if !a.Acrylic {
			return
		}
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "亚克力程度").FontSize(13).FontWeight(500).TextColor(p.Text).Grow(1)
				ui.Text(c, fmt.Sprintf("%d%%", int(a.AcrylicStrength*100+0.5))).
					FontSize(12.5).FontWeight(600).FontFeatures("tnum").
					TextColor(p.TextMuted).Width(38).TextAlign(ui.End).NoWrap()
			})
			value := a.AcrylicStrength * 100
			slider := ui.Slider(c, &value, 0, 100).Label("亚克力程度").
				Step(1).FillWidth()
			if slider.Changed() {
				a.setAcrylicStrength(value/100, slider.Pressed())
			} else if !slider.Pressed() && a.acrylicDirty {
				a.setAcrylicStrength(a.AcrylicStrength, false)
			}
		})
	})
}

func (a *App) setAcrylicStrength(v float64, dragging bool) {
	a.AcrylicStrength = clamp01(v)
	a.acrylicDirty = true
	if !dragging {
		a.acrylicDirty = false
		a.Host.SetAcrylicStrength(a.AcrylicStrength)
	}
}

var trayModeOptions = []plugin.Option{
	{Value: app.TrayAuto, Label: "自动切换"},
	{Value: app.TrayMouse, Label: "鼠标电量"},
	{Value: app.TrayHealth, Label: "健康评分"},
	{Value: app.TrayCPU, Label: "CPU 占用"},
	{Value: app.TrayMem, Label: "内存占用"},
	{Value: app.TrayTemp, Label: "系统温度"},
}

func (a *App) trayModeRow(c *ui.Context, p palette) {
	labels, lookup := optionLabels(trayModeOptions)
	shown, ok := labelOf(trayModeOptions, a.Host.TrayMode())
	if !ok {
		shown = trayModeOptions[0].Label
	}
	controlRow(c, p, "托盘图标", "任务栏圆环里显示的数字", func() {
		if ui.Select(c, &shown, labels).Label("托盘图标").Changed() {
			a.Host.SetTrayMode(lookup[shown])
		}
	})
}

func (a *App) trayAlertRow(c *ui.Context, p palette) {
	controlRow(c, p, "异常优先提醒", "外设低电或本机告急时，托盘圆环自动标红接管", func() {
		on := a.Host.TrayAlert()
		if ui.Switch(c, &on).Label("异常优先提醒").Changed() {
			a.Host.SetTrayAlert(on)
		}
	})
}

var hotkeyOptions = []plugin.Option{
	{Value: app.HotkeyDefault, Label: "Alt+Shift+S"},
	{Value: app.HotkeyCtrlAlt, Label: "Ctrl+Alt+S"},
	{Value: app.HotkeyAltSpc, Label: "Alt+Space"},
	{Value: app.HotkeyCtrlShM, Label: "Ctrl+Shift+M"},
	{Value: app.HotkeyNone, Label: "禁用"},
}

func (a *App) hotkeyRow(c *ui.Context, p palette) {
	labels, lookup := optionLabels(hotkeyOptions)
	shown, ok := labelOf(hotkeyOptions, a.Host.Hotkey())
	if !ok {
		shown = hotkeyOptions[0].Label
	}
	controlRow(c, p, "全局快捷键", "随时呼出或隐藏面板", func() {
		if ui.Select(c, &shown, labels).Label("全局快捷键").Changed() {
			next := lookup[shown]
			if a.OnHotkey != nil {
				if err := a.OnHotkey(next); err != nil {
					c.Toast("注册快捷键失败：" + err.Error())
					return
				}
			}
			a.Host.SetHotkey(next)
		}
	})
}

var miniPresetOptions = []plugin.Option{
	{Value: app.MiniBalanced, Label: "均衡（默认）"},
	{Value: app.MiniGaming, Label: "性能与温控"},
	{Value: app.MiniNetwork, Label: "网络双速"},
}

func (a *App) miniPresetRow(c *ui.Context, p palette) {
	labels, lookup := optionLabels(miniPresetOptions)
	shown, ok := labelOf(miniPresetOptions, a.Host.MiniPreset())
	if !ok {
		shown = miniPresetOptions[0].Label
	}
	controlRow(c, p, "悬浮条指标", "迷你悬浮条上展示的指标组合", func() {
		if ui.Select(c, &shown, labels).Label("悬浮条指标").Changed() {
			a.Host.SetMiniPreset(lookup[shown])
		}
	})
}

func (a *App) fullscreenHideRow(c *ui.Context, p palette) {
	controlRow(c, p, "全屏自动隐身", "全屏游戏或播放视频时自动隐藏迷你悬浮条", func() {
		on := a.Host.FullscreenHide()
		if ui.Switch(c, &on).Label("全屏自动隐身").Changed() {
			a.Host.SetFullscreenHide(on)
		}
	})
}

func (a *App) instanceCard(c *ui.Context, p palette, in *app.Instance) {
	m := in.Manifest()
	drafts := a.draftsFor(in)

	ui.Column(c).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Baseline).Gap(6).Padding(2, 4, 0, 4).Children(func() {
			ui.Text(c, in.Name).FontSize(12).FontWeight(600).TextColor(p.TextMuted).NoWrap()
			if m.Summary != "" {
				ui.Text(c, m.Summary).FontSize(11).TextColor(p.TextMuted.Alpha(0.78)).
					Grow(1).Shrink(1).Basis(0).MaxLines(1)
			}
		})
		card(c, p).Children(func() {
			shown := 0
			for _, def := range m.Settings {
				if def.Type == plugin.SettingChoice {
					options := choiceOptions(def)
					current := drafts[def.Key]
					if _, ok := labelOf(options, current); !ok && current != "" {
						options = append(options, plugin.Option{Value: current, Label: missingChoice})
					}
					if len(options) < 2 {
						continue
					}
				}
				if shown > 0 {
					hline(c, p)
				}
				a.settingField(c, p, in, def, drafts)
				shown++
			}
		})
	})
}

func (a *App) draftsFor(in *app.Instance) map[string]string {
	if a.drafts == nil {
		a.drafts = map[string]string{}
	}
	out := map[string]string{}
	for _, def := range in.Manifest().Settings {
		key := in.ID + "/" + def.Key
		v, ok := a.drafts[key]
		if !ok {
			v = in.Settings().Get(def.Key)
			if v == "" {
				v = def.Default
			}
			a.drafts[key] = v
		}
		out[def.Key] = v
	}
	return out
}

func (a *App) commit(in *app.Instance, key, value string) {
	a.drafts[in.ID+"/"+key] = value
	if in.Settings().Get(key) == value {
		return
	}
	in.Settings().Set(key, value)
}

func (a *App) commitDrafts() {
	if len(a.drafts) == 0 || a.Host == nil {
		return
	}
	for _, in := range a.Host.Instances() {
		for _, def := range in.Manifest().Settings {
			if def.Type != plugin.SettingText && def.Type != plugin.SettingNumber {
				continue
			}
			v, ok := a.drafts[in.ID+"/"+def.Key]
			if !ok {
				continue
			}
			if def.Type == plugin.SettingNumber && v != "" && !parsesNumber(v) {
				continue
			}
			a.commit(in, def.Key, v)
		}
	}
}

func (a *App) settingField(c *ui.Context, p palette, in *app.Instance, def plugin.Setting, drafts map[string]string) {
	switch def.Type {
	case plugin.SettingBool:
		on := in.Settings().Bool(def.Key, def.Default == "true")
		controlRow(c, p, def.Label, def.Description, func() {
			if ui.Switch(c, &on).Label(def.Label).Changed() {
				a.commit(in, def.Key, strconv.FormatBool(on))
			}
		})
	case plugin.SettingChoice:
		options := choiceOptions(def)
		current := drafts[def.Key]
		if _, ok := labelOf(options, current); !ok && current != "" {
			options = append(options, plugin.Option{Value: current, Label: missingChoice})
		}
		if len(options) < 2 {
			return
		}
		labels, lookup := optionLabels(options)
		shown, _ := labelOf(options, current)
		controlRow(c, p, def.Label, def.Description, func() {
			if ui.Select(c, &shown, labels).Label(def.Label).Changed() {
				a.commit(in, def.Key, lookup[shown])
			}
		})
	default:
		value := drafts[def.Key]
		fieldKey := in.ID + "/" + def.Key
		renderInput := func(wide bool) {
			field := ui.TextInput(c, &value).Placeholder(def.Placeholder).Label("输入 " + def.Label)
			if wide {
				field.FillWidth()
			} else {
				field.Width(controlW)
			}
			if value != drafts[def.Key] {
				a.drafts[fieldKey] = value
				if def.Type == plugin.SettingNumber && (value == "" || parsesNumber(value)) {
					a.commit(in, def.Key, value)
				}
			}
			if field.Focused() {
				a.focusedField = fieldKey
			} else if a.focusedField == fieldKey {
				a.focusedField = ""
				if def.Type != plugin.SettingNumber || value == "" || parsesNumber(value) {
					a.commit(in, def.Key, value)
				}
			}
			if field.Submitted() {
				a.commit(in, def.Key, value)
			}
		}
		if def.Wide {
			ui.Column(c).Gap(6).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, def.Label).FontSize(13).FontWeight(500).TextColor(p.Text)
					if def.Description != "" {
						ui.Text(c, def.Description).FontSize(11).TextColor(p.TextMuted).Wrap()
					}
				})
				renderInput(true)
			})
		} else {
			controlRow(c, p, def.Label, def.Description, func() {
				renderInput(false)
			})
		}
	}
}

func controlRow(c *ui.Context, p palette, title, detail string, control func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Text)
			if detail != "" {
				ui.Text(c, detail).FontSize(11).TextColor(p.TextMuted).Wrap()
			}
		})
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Children(control)
	})
}

func choiceOptions(def plugin.Setting) []plugin.Option {
	if def.OptionsFor != nil {
		return def.OptionsFor()
	}
	return def.Options
}

func optionLabels(options []plugin.Option) ([]string, map[string]string) {
	labels := make([]string, 0, len(options))
	lookup := make(map[string]string, len(options))
	for _, o := range options {
		labels = append(labels, o.Label)
		lookup[o.Label] = o.Value
	}
	return labels, lookup
}

func labelOf(options []plugin.Option, value string) (string, bool) {
	for _, o := range options {
		if o.Value == value {
			return o.Label, true
		}
	}
	return "", false
}

const missingChoice = "未找到"

func parsesNumber(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil
}
