// SeeAll is a tray app that watches everything: the mouse on the desk and
// the computer it runs on, with room for anything else. Each kind of thing is
// a plugin; the panel is the same panel for all of them.
//
//	go run .
package main

import (
	"fmt"
	"image/color"
	"log"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"seeall/internal/app"
	"seeall/internal/awake"
	"seeall/internal/console"
	"seeall/internal/core"
	"seeall/internal/panel"
	"seeall/internal/paths"
	"seeall/internal/plugin"
	"seeall/internal/plugins/ai"
	"seeall/internal/plugins/docker"
	"seeall/internal/plugins/phoneaudio"
	"seeall/internal/plugins/system"
	"seeall/internal/powerwatch"
	"seeall/internal/tray"
)

// state is what main keeps: the host of the plugins, the panel's state, and
// the window and tray that show them.
type state struct {
	host     *app.Host
	panel    *panel.App
	win      *mygo.Window
	trayMenu *mygo.Window
	tray     *mygo.Tray

	metrics   panel.Metrics
	trayMu    sync.Mutex
	trayReady bool
	trayState tray.State
	tooltip   string
	quitting  atomic.Bool
	refresher *refreshCoalescer
	// keepAwake holds the screen on while the header's button is lit. The
	// request belongs to one of its threads, so the keeper lives with the app
	// rather than inside a page that is redrawn sixty times a second.
	keepAwake  *awake.Keeper
	powerWatch *powerwatch.Watcher

	applyingBounds   bool
	moveMu           sync.Mutex
	moveTimer        *time.Timer
	pendingMiniPos   *mygo.Point
	trimMu           sync.Mutex
	trimTimer        *time.Timer
	hotkey           string
	winVisible       atomic.Bool
	miniMode         atomic.Bool
	fsActive         atomic.Bool
	fullscreenHidden atomic.Bool
	fsQuit           chan struct{}
	fsWake           chan struct{}
}

// refreshCoalescer marshals background UI refresh requests onto the main thread
// without ever blocking callers (such as plugin Publish hooks), preventing
// AB-BA deadlocks between plugin locks/WaitGroups and MyGo's synchronous onMain.
type refreshCoalescer struct {
	ch   chan struct{}
	quit chan struct{}
	once sync.Once
}

func newRefreshCoalescer(dispatch func(func()), run func()) *refreshCoalescer {
	rc := &refreshCoalescer{
		ch:   make(chan struct{}, 1),
		quit: make(chan struct{}),
	}
	go func() {
		for {
			select {
			case <-rc.quit:
				return
			case <-rc.ch:
				dispatch(run)
			}
		}
	}()
	return rc
}

func (rc *refreshCoalescer) Trigger() {
	if rc == nil {
		return
	}
	select {
	case rc.ch <- struct{}{}:
	default:
	}
}

func (rc *refreshCoalescer) Close() {
	if rc == nil {
		return
	}
	rc.once.Do(func() { close(rc.quit) })
}

func main() {
	// A "go build" without -H=windowsgui makes a console program, which
	// opens a black window beside the tray icon. Hide it when it is ours
	// alone; a shell that started us keeps its own console.
	console.HideIfOwned()

	// SeeAll is a low-frequency tray dashboard (2s updates when open, idle
	// when tucked away). Defaulting MyGo to software rasterization avoids
	// mapping ~80MB+ of GPU driver DLLs and dozens of driver threads into a
	// background tray process, and enables MyGo's automatic 2s idle framebuffer
	// release. Respect an explicit MYGO_GPU override when set.
	if _, set := os.LookupEnv("MYGO_GPU"); !set {
		_ = os.Setenv("MYGO_GPU", "0")
	}
	// Cap Go scheduler concurrency and tighten GC growth so idle threads and
	// heap stay minimal without affecting runtime.NumCPU() hardware reporting.
	if n := runtime.NumCPU(); n > 2 {
		runtime.GOMAXPROCS(2)
	}
	debug.SetGCPercent(35)

	s := &state{}

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.SetName("SeeAll")

	// Runtime files (seeall.json, traffic.json, logs/seeall.log) live in the
	// OS per-user app data directory (%AppData%\SeeAll on Windows), keeping the
	// executable folder clean. Rotate oversized logs on startup so long-lived
	// installs never accumulate unbounded log files.
	if path, err := paths.Log(); err == nil {
		rotateLogIfNeeded(path, maxLogBytes)
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			log.SetOutput(f)
			defer f.Close()
		}
	}

	dataDir, err := paths.Data()
	if err != nil {
		dataDir = "."
	}
	s.host = app.NewHost(dataDir)
	// A settings (and daily traffic) file left beside the executable by an
	// earlier build is taken over once, so moving into the OS data folder costs
	// the user nothing.
	s.host.AdoptLegacySettings()
	s.host.Logf = func(format string, args ...any) { log.Printf(format, args...) }
	s.panel = panel.New(s.host)
	s.panel.PerPixelAlpha = supportsPerPixelAlpha()
	s.panel.Select = func(string) { s.refresh() }
	// On Windows 11 22H2+ (DirectComposition per-pixel alpha), keep the window
	// itself at full opacity and only repaint the background surfaces so text
	// and icons stay 100% sharp; older OSes fall back to window-level opacity.
	s.panel.OnOpacity = func(v float64) {
		if s.win == nil {
			return
		}
		if s.panel.PerPixelAlpha {
			s.win.Invalidate()
			return
		}
		s.win.SetOpacity(v)
	}
	s.panel.OnAcrylic = func(on bool) {
		if s.win == nil {
			return
		}
		if on {
			s.win.SetVibrancy(mygo.VibrancyAcrylic)
		} else {
			s.win.SetVibrancy(mygo.VibrancyNone)
		}
		s.win.Invalidate()
	}
	s.keepAwake = awake.New()
	s.keepAwake.OnExpire = func() {
		mygo.RunOnMain(func() {
			if s.quitting.Load() {
				return
			}
			s.panel.KeepAwake = false
			s.refresh()
		})
	}
	// The hold is not remembered between runs: a machine that stayed awake
	// through last night's session should not stay awake tonight because of it.
	s.panel.OnKeepAwake = func(on bool) error {
		if err := s.keepAwake.Set(on); err != nil {
			return err
		}
		s.refresh()
		return nil
	}
	s.panel.KeepAwakeInfo = s.keepAwake.Status
	s.panel.OnPin = func(bool) {
		if s.win != nil {
			s.win.Invalidate()
		}
	}
	s.panel.OnMini = s.applyMini
	s.panel.OnHotkey = s.applyHotkey
	s.panel.OnAppearance = s.applyAppearance
	s.panel.SystemDark = mygo.Theme.IsDark
	s.panel.OnKillProcess = func(p core.Process) error {
		return system.TerminatePIDs(p.Name, p.PIDs)
	}
	s.panel.OnSetProxy = system.SetSystemProxy
	s.panel.OnFlushDNS = system.FlushDNS
	s.panel.OnFetchNetDiag = func(deliver func(core.NetDiag)) {
		go func() {
			diag := system.CollectNetDiag()
			deliver(diag)
			if s.winVisible.Load() {
				s.requestRefresh()
			}
		}()
	}
	s.panel.OnPowerPlan = system.ActivePowerPlan
	s.panel.OnSetPowerPlan = system.SetPowerPlan
	s.panel.OnOpenSSH = openSSHTerminal
	s.panel.OnDockerAction = func(pipePath, containerID, action string) error {
		go func() {
			if err := docker.ContainerAction(pipePath, containerID, action); err != nil {
				log.Printf("docker %s %s 失败：%v", action, containerID, err)
			}
			s.host.RefreshOne("docker")
		}()
		return nil
	}
	s.panel.OnDockerLogs = func(pipePath, containerID string, deliver func(string, error)) {
		go func() {
			logs, err := docker.ContainerLogs(pipePath, containerID, 30)
			deliver(logs, err)
			if s.winVisible.Load() {
				s.requestRefresh()
			}
		}()
	}
	s.panel.OnUnloadAI = func(engine, endpoint, model string) error {
		go func() {
			if err := ai.UnloadModel(engine, endpoint, model); err != nil {
				log.Printf("ai 卸载 %s 失败：%v", model, err)
			}
			s.host.RefreshOne("ai")
		}()
		return nil
	}
	s.panel.OnInterruptAI = func(engine, endpoint string) error {
		go func() {
			if strings.EqualFold(engine, "ComfyUI") {
				if err := ai.InterruptComfyUI(endpoint); err != nil {
					log.Printf("ai 中断 ComfyUI 任务失败：%v", err)
				}
				s.host.RefreshOne("ai")
			}
		}()
		return nil
	}
	s.panel.OnPhoneAudioConnect = func(deviceID string) error {
		go func() {
			if err := phoneaudio.Connect(deviceID); err != nil {
				log.Printf("手机音频连接失败：%v", err)
			}
		}()
		return nil
	}
	s.panel.OnPhoneAudioDisconnect = func() error {
		go func() {
			if err := phoneaudio.Disconnect(); err != nil {
				log.Printf("手机音频断开失败：%v", err)
			}
		}()
		return nil
	}
	s.panel.OnResetTraffic = func() {
		s.host.ResetDailyTraffic()
	}
	s.panel.OnHide = func() {
		if s.win != nil {
			s.win.Hide()
		}
	}

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		s.quitting.Store(true)
		s.cancelIdleTrim()
		if s.refresher != nil {
			s.refresher.Close()
		}
		if s.fsQuit != nil {
			close(s.fsQuit)
			s.fsQuit = nil
		}
		s.flushMiniPosSave()
		mygo.GlobalShortcut.UnregisterAll()
		s.host.Stop()
		if s.powerWatch != nil {
			s.powerWatch.Close()
			s.powerWatch = nil
		}
		if s.keepAwake != nil {
			s.keepAwake.Close()
		}
		if s.tray != nil {
			s.tray.Destroy()
		}
		s.closeTrayMenu()
	})
	mygo.App.WhenReady(s.ready)

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (s *state) ready() {
	s.host.SetInitialHidden(mygo.App.WasOpenedAtLogin())
	if err := s.host.Load(); err != nil {
		log.Printf("读取设置失败：%v", err)
	}
	s.refresher = newRefreshCoalescer(mygo.RunOnMain, s.refresh)
	s.host.OnChange = s.requestRefresh
	// The panel was made before the settings file was read, so how solid it
	// should be is only known now.
	s.panel.SyncOpacity()
	s.panel.Mini = s.host.MiniMode()
	s.miniMode.Store(s.panel.Mini)
	s.applyAppearance(s.host.Appearance())
	mygo.Theme.OnUpdated(func() {
		if s.win != nil && s.winVisible.Load() {
			s.win.Invalidate()
		}
	})

	// Apply the saved choice; a machine that has never run SeeAll starts
	// with it on, as the panel's switch shows.
	if err := mygo.App.SetOpenAtLogin(s.host.StartAtLogin()); err != nil {
		log.Printf("设置开机自启失败：%v", err)
	}

	s.createTray()
	s.createWindow()
	s.fsQuit = make(chan struct{})
	s.fsWake = make(chan struct{}, 1)
	s.syncFullscreenWatch()
	go s.watchFullscreen(s.fsQuit, s.fsWake)
	s.powerWatch = powerwatch.Start(func() {
		log.Printf("powerwatch: 系统唤醒，重建连接并刷新监控状态")
		s.host.NotifyResume()
	})
	if err := s.applyHotkey(s.host.Hotkey()); err != nil {
		log.Printf("注册全局快捷键 %s 失败：%v", s.host.Hotkey(), err)
	}
	s.refresh()

	// The panel opens on the first launch, so a new install shows what it
	// found instead of an icon in a corner. A launch at login stays quiet.
	if !mygo.App.WasOpenedAtLogin() {
		s.show()
	} else {
		s.winVisible.Store(false)
		s.host.SetPanelState(false, s.panel.Mini)
		s.scheduleIdleTrim()
	}
}

func (s *state) applyHotkey(hk string) error {
	mygo.GlobalShortcut.UnregisterAll()
	if hk == "" || hk == app.HotkeyNone {
		s.hotkey = app.HotkeyNone
		return nil
	}
	if err := mygo.GlobalShortcut.Register(hk, s.toggle); err != nil {
		if s.hotkey != "" && s.hotkey != app.HotkeyNone && s.hotkey != hk {
			if rbErr := mygo.GlobalShortcut.Register(s.hotkey, s.toggle); rbErr != nil {
				s.hotkey = app.HotkeyNone
			}
		} else {
			s.hotkey = app.HotkeyNone
		}
		return err
	}
	s.hotkey = hk
	return nil
}

func (s *state) applyAppearance(mode string) {
	switch mode {
	case app.AppearanceLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case app.AppearanceDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
	if s.win != nil && s.winVisible.Load() {
		s.win.Invalidate()
	}
}

// display is the one the panel docks into: the one holding the tray icon, or
// the primary display when the icon reports no bounds, as AppIndicator does on
// Linux. Its scale turns the panel's pixel design into the DIPs a window takes.
//
// It reads the displays, so it only runs once the app is ready.
func (s *state) display() mygo.Display {
	if s.tray != nil {
		if anchor := s.tray.Bounds(); anchor.Width > 0 && anchor.Height > 0 {
			return mygo.Screen.DisplayNearestPoint(mygo.Point{
				X: anchor.X + anchor.Width/2,
				Y: anchor.Y + anchor.Height/2,
			})
		}
	}
	return mygo.Screen.PrimaryDisplay()
}

// dockArea is the room the panel may fill: the work area less the margin that
// keeps it off the screen edge and above the taskbar.
func (s *state) dockArea(d mygo.Display) mygo.Rectangle {
	return tray.Inset(d.WorkArea, panel.MarginDIP(d.ScaleFactor))
}

func (s *state) windowBounds(mini bool) (panel.Metrics, int, int) {
	if mini {
		if sx, sy, ok := s.host.MiniPos(); ok {
			d := mygo.Screen.DisplayNearestPoint(mygo.Point{
				X: sx + panel.MiniWidth/2,
				Y: sy + panel.MiniHeight/2,
			})
			area := s.dockArea(d)
			m := panel.FitMini(area.Width, area.Height)
			x, y := tray.Clamp(area, sx, sy, m.Width, m.Height)
			return m, x, y
		}
		d := s.display()
		area := s.dockArea(d)
		m := panel.FitMini(area.Width, area.Height)
		x, y := tray.Dock(area, m.Width, m.Height)
		return m, x, y
	}
	d := s.display()
	area := s.dockArea(d)
	m := panel.Fit(area.Width, area.Height, d.ScaleFactor)
	x, y := tray.Dock(area, m.Width, m.Height)
	return m, x, y
}

func (s *state) createWindow() {
	m, x, y := s.windowBounds(s.panel.Mini)
	s.metrics = m
	s.panel.SetSize(s.metrics)

	winOpacity := 1.0
	if !s.panel.PerPixelAlpha {
		winOpacity = s.panel.Opacity
	}
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:             "SeeAll",
		Opacity:           winOpacity,
		Width:             s.metrics.Width,
		Height:            s.metrics.Height,
		X:                 x,
		Y:                 y,
		Hidden:            true,
		Frameless:         true,
		Panel:             true,
		Transparent:       true,
		Vibrancy:          mygo.VibrancyAcrylic,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		Content:           panel.Content(s.panel),
	})
	if !s.panel.PerPixelAlpha {
		s.win.SetOpacity(s.panel.Opacity)
	}
	if !s.panel.Acrylic {
		s.win.SetVibrancy(mygo.VibrancyNone)
	}
	s.win.OnBlur(func() {
		if !s.panel.Pinned && !s.panel.Mini {
			s.win.Hide()
		}
	})
	s.win.OnShow(func() {
		s.winVisible.Store(true)
		s.cancelIdleTrim()
		s.host.SetPanelState(true, s.panel.Mini)
		s.win.Invalidate()
	})
	s.win.OnHide(func() {
		s.winVisible.Store(false)
		s.panel.ClearTransient()
		s.host.SetPanelState(false, s.panel.Mini)
		s.scheduleIdleTrim()
	})
	s.win.OnMove(func() {
		if !s.panel.Mini || s.applyingBounds || s.win == nil || !s.win.IsVisible() {
			return
		}
		mx, my := s.win.Position()
		s.scheduleMiniPosSave(mx, my)
	})
	s.win.OnClose(func(e *mygo.CloseEvent) {
		// Alt+F4 and Escape put the panel away; quitting still closes it.
		if !s.quitting.Load() {
			e.PreventDefault()
			s.win.Hide()
		}
	})

	// A display plugged in, unplugged or rescaled moves and resizes the
	// panel: it stays docked in the corner of its display.
	mygo.Screen.OnDisplaysChanged(func() {
		s.refit()
		s.refreshTrayIcon()
	})
}

func (s *state) scheduleMiniPosSave(x, y int) {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	pt := mygo.Point{X: x, Y: y}
	s.pendingMiniPos = &pt
	if s.moveTimer != nil {
		s.moveTimer.Stop()
	}
	s.moveTimer = time.AfterFunc(300*time.Millisecond, func() {
		mygo.RunOnMain(s.flushMiniPosSave)
	})
}

// flushMiniPosSave runs on the main UI thread (from OnBeforeQuit or RunOnMain)
// so reading/writing applyingBounds, metrics, panel.Mini and win.SetPosition
// never races with refit/OnMove.
func (s *state) flushMiniPosSave() {
	s.moveMu.Lock()
	if s.moveTimer != nil {
		s.moveTimer.Stop()
		s.moveTimer = nil
	}
	pt := s.pendingMiniPos
	s.pendingMiniPos = nil
	s.moveMu.Unlock()
	if pt != nil {
		x, y := pt.X, pt.Y
		if s.win != nil && s.panel.Mini && !s.quitting.Load() {
			d := mygo.Screen.DisplayNearestPoint(mygo.Point{
				X: x + s.metrics.Width/2,
				Y: y + s.metrics.Height/2,
			})
			area := s.dockArea(d)
			sx, sy := tray.Snap(area, x, y, s.metrics.Width, s.metrics.Height, 16)
			if sx != x || sy != y {
				x, y = sx, sy
				s.applyingBounds = true
				s.win.SetPosition(x, y)
				s.applyingBounds = false
			}
		}
		s.host.SetMiniPos(x, y)
	}
}

func (s *state) scheduleIdleTrim() {
	s.trimMu.Lock()
	defer s.trimMu.Unlock()
	if s.trimTimer != nil {
		s.trimTimer.Stop()
	}
	s.trimTimer = time.AfterFunc(3*time.Second, func() {
		if s.quitting.Load() || s.winVisible.Load() {
			return
		}
		runtime.GC()
		debug.FreeOSMemory()
		trimWorkingSet()
	})
}

func (s *state) cancelIdleTrim() {
	s.trimMu.Lock()
	if s.trimTimer != nil {
		s.trimTimer.Stop()
		s.trimTimer = nil
	}
	s.trimMu.Unlock()
}

func (s *state) syncFullscreenWatch() {
	want := s.miniMode.Load() && s.host != nil && s.host.FullscreenHide()
	prev := s.fsActive.Swap(want)
	if prev != want && s.fsWake != nil {
		select {
		case s.fsWake <- struct{}{}:
		default:
		}
	}
}

func (s *state) watchFullscreen(quit <-chan struct{}, wake <-chan struct{}) {
	var ticker *time.Ticker
	stopTicker := func() {
		if ticker != nil {
			ticker.Stop()
			ticker = nil
		}
	}
	defer stopTicker()

	syncTicker := func() {
		if s.fsActive.Load() {
			if ticker == nil {
				ticker = time.NewTicker(2 * time.Second)
			}
			return
		}
		stopTicker()
		if !s.fullscreenHidden.Load() {
			return
		}
		mygo.RunOnMain(func() {
			if s.win == nil || s.quitting.Load() {
				return
			}
			if s.fullscreenHidden.Swap(false) && s.panel.Mini {
				s.win.ShowInactive()
			}
		})
	}

	syncTicker()
	for {
		var tick <-chan time.Time
		if ticker != nil {
			tick = ticker.C
		}
		select {
		case <-quit:
			return
		case <-wake:
			syncTicker()
		case <-tick:
			if !s.fsActive.Load() {
				syncTicker()
				continue
			}
			// Check whether full-screen mode is active off the main thread,
			// then touch window/panel state exclusively inside RunOnMain to
			// avoid AB-BA deadlocks and data races.
			fs := system.IsFullscreenActive()
			if !fs && !s.fullscreenHidden.Load() {
				continue
			}
			mygo.RunOnMain(func() {
				if s.win == nil || s.quitting.Load() {
					return
				}
				if !s.panel.Mini || !s.host.FullscreenHide() {
					wasHidden := s.fullscreenHidden.Swap(false)
					if wasHidden && s.panel.Mini {
						s.win.ShowInactive()
					}
					return
				}
				if fs && !s.fullscreenHidden.Load() && s.win.IsVisible() {
					s.fullscreenHidden.Store(true)
					s.win.Hide()
				} else if !fs && s.fullscreenHidden.Swap(false) {
					s.win.ShowInactive()
				}
			})
		}
	}
}

func (s *state) applyMini(on bool) {
	s.fullscreenHidden.Store(false)
	s.miniMode.Store(on)
	s.host.SetMiniMode(on)
	s.syncFullscreenWatch()
	if s.win == nil {
		return
	}
	s.refit()
	if s.win.IsVisible() {
		s.host.SetPanelState(true, on)
		if !on {
			s.win.Focus()
		}
	}
}

// refit re-measures the display and keeps the panel in its corner or saved mini HUD spot.
func (s *state) refit() {
	if s.win == nil {
		return
	}
	m, x, y := s.windowBounds(s.panel.Mini)
	if m.Width == 0 || m.Height == 0 {
		return
	}
	s.applyingBounds = true
	if m.Width != s.metrics.Width || m.Height != s.metrics.Height {
		s.metrics = m
		s.panel.SetSize(m)
		s.win.SetSize(m.Width, m.Height)
	}
	s.win.SetPosition(x, y)
	s.applyingBounds = false
	if s.winVisible.Load() {
		s.win.Invalidate()
	}
}

func (s *state) createTray() {
	t, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "seeall",
		Icon:    tray.Icon(tray.State{Level: -1, Waiting: true, Dark: true}),
		ToolTip: "SeeAll",
	})
	if err != nil {
		log.Printf("托盘图标失败：%v", err)
		return
	}
	s.tray = t
	s.tray.OnClick(func() {
		s.closeTrayMenu()
		s.toggle()
	})
	s.tray.OnRightClick(s.toggleTrayMenu)
	// The icon's ink follows the taskbar: white on a dark one.
	s.tray.OnAppearanceChange(s.refreshTrayIcon)
}

// requestRefresh coalesces background refresh requests (e.g. from plugin
// Publish hooks) onto the main thread without ever blocking the caller.
func (s *state) requestRefresh() {
	if s.quitting.Load() {
		return
	}
	s.refresher.Trigger()
}

// refresh recomputes what the icon and the tooltip say and asks the panel
// for a frame only while the window is actually visible. Keeping hidden windows
// out of Invalidate() prevents waking the UI thread on every background tick
// and lets MyGo's 2s idle timer free its software framebuffer.
//
// Must be called on the main UI thread.
func (s *state) refresh() {
	if s.quitting.Load() || s.tray == nil || s.win == nil {
		return
	}
	s.syncFullscreenWatch()
	s.refreshTrayIcon()
	if s.winVisible.Load() {
		s.win.Invalidate()
	}
}

// normalizeTrayState quantizes Level to the exact integer rendered by tray.Icon
// so fractional fluctuations (e.g. 12.2% -> 12.4%) do not re-rasterize and
// upload an identical PNG icon.
func normalizeTrayState(st tray.State) tray.State {
	if st.Waiting || st.Offline || st.Level < 0 {
		st.Level = -1
		return st
	}
	n := math.Round(st.Level)
	if n < 0 {
		n = 0
	} else if n > 100 {
		n = 100
	}
	st.Level = n
	return st
}

// refreshTrayIcon repaints the tray icon and tooltip independently when either
// changes for the newest snapshot.
func (s *state) refreshTrayIcon() {
	if s.tray == nil {
		return
	}
	st, tip := s.state()
	visual := normalizeTrayState(st)
	s.trayMu.Lock()
	iconChanged := !s.trayReady || visual != s.trayState
	tipChanged := !s.trayReady || tip != s.tooltip
	s.trayReady = true
	s.trayState, s.tooltip = visual, tip
	s.trayMu.Unlock()
	if iconChanged {
		if err := s.tray.SetIcon(tray.Icon(visual), false); err != nil {
			log.Printf("画托盘图标失败：%v", err)
		}
	}
	if tipChanged {
		s.tray.SetToolTip(tip)
	}
}

// state says what the icon shows: a device's battery when there is one,
// otherwise the worst state among the sources, and the tooltip lists them.
func (s *state) state() (tray.State, string) {
	dark := true
	if s.tray != nil {
		dark = s.tray.Dark()
	}
	instances := s.host.Instances()
	if len(instances) == 0 {
		return tray.State{Level: -1, Waiting: true, Dark: dark}, "SeeAll · 还没有监控项"
	}

	lines := make([]string, 0, len(instances)+2)
	lines = append(lines, "SeeAll")
	for _, in := range instances {
		snap := in.Snapshot()
		if in.Manifest().HideWhenOffline && len(snap.Readings) == 0 {
			continue
		}
		value := panel.Headline(snap)
		if value == "" {
			value = snap.Status.String()
		}
		lines = append(lines, in.Name+" · "+value)
	}
	if line := s.awakeTooltipLine(); line != "" {
		lines = append(lines, line)
	}
	tooltip := strings.Join(lines, "\n")

	if st, ok := trayMetric(instances, s.host.TrayMode(), s.host.TrayAlert(), dark); ok {
		return st, tooltip
	}

	worst := core.StatusOK
	for _, in := range instances {
		snap := in.Snapshot()
		if in.Manifest().HideWhenOffline && len(snap.Readings) == 0 {
			continue
		}
		if st := snap.Status; statusRank(st) > statusRank(worst) {
			worst = st
		}
	}
	st := tray.State{Level: -1, Color: statusColor(worst, dark), Dark: dark}
	if worst == core.StatusOffline {
		st.Offline = true
	}
	return st, tooltip
}

// trayMetric picks the ring number and color for the chosen tray mode. When
// alertOverride is true, an urgent low peripheral battery (<=15%) or a critical
// system reading temporarily takes over the ring in red/amber so trouble is
// noticed without spawning notification popups.
func trayMetric(instances []*app.Instance, mode string, alertOverride, dark bool) (tray.State, bool) {
	var onlineDev, anyDev, sysInst *app.Instance
	for _, in := range instances {
		snap := in.Snapshot()
		if in.Manifest().Kind == plugin.KindDevice {
			if _, ok := snap.Reading("battery"); ok {
				if anyDev == nil {
					anyDev = in
				}
				if onlineDev == nil && snap.Status == core.StatusOK {
					onlineDev = in
				}
			}
		}
		if sysInst == nil && in.Manifest().Kind == plugin.KindSystem {
			sysInst = in
		}
	}

	if alertOverride {
		if st, ok := urgentTrayState(instances, dark); ok {
			return st, true
		}
	}

	deviceState := func(dev *app.Instance) (tray.State, bool) {
		if dev == nil {
			return tray.State{}, false
		}
		snap := dev.Snapshot()
		reading, ok := snap.Reading("battery")
		if !ok {
			return tray.State{}, false
		}
		st := tray.State{
			Level: reading.Value,
			Color: severityColor(reading.Severity, dark),
			Dark:  dark,
		}
		switch snap.Status {
		case core.StatusOffline:
			st.Offline = true
		case core.StatusStarting:
			st.Waiting = true
		}
		return st, true
	}

	healthState := func() (tray.State, bool) {
		if sysInst == nil {
			return tray.State{}, false
		}
		h := sysInst.Snapshot().Health
		if h <= 0 {
			return tray.State{}, false
		}
		sev := core.SeverityOK
		switch {
		case h < 60:
			sev = core.SeverityCritical
		case h < 75:
			sev = core.SeverityWarn
		}
		return tray.State{Level: float64(h), Color: severityColor(sev, dark), Dark: dark}, true
	}

	readingState := func(id string) (tray.State, bool) {
		if sysInst == nil {
			return tray.State{}, false
		}
		r, ok := sysInst.Snapshot().Reading(id)
		if !ok {
			return tray.State{}, false
		}
		return tray.State{Level: r.Value, Color: severityColor(r.Severity, dark), Dark: dark}, true
	}

	switch mode {
	case app.TrayMouse:
		if onlineDev != nil {
			return deviceState(onlineDev)
		}
		return deviceState(anyDev)
	case app.TrayHealth:
		return healthState()
	case app.TrayCPU:
		return readingState("cpu")
	case app.TrayMem:
		return readingState("mem")
	case app.TrayTemp:
		return readingState("temp")
	default: // app.TrayAuto
		if onlineDev != nil {
			return deviceState(onlineDev)
		}
		if st, ok := healthState(); ok {
			return st, true
		}
		return deviceState(anyDev)
	}
}

// urgentTrayState returns an alert ring when any connected peripheral battery
// drops to <=15% or any key system metric reaches critical severity.
func urgentTrayState(instances []*app.Instance, dark bool) (tray.State, bool) {
	lowestBat := 101.0
	var batState tray.State
	hasLowBat := false
	for _, in := range instances {
		if in.Manifest().Kind != plugin.KindDevice {
			continue
		}
		snap := in.Snapshot()
		if snap.Status == core.StatusOffline {
			continue
		}
		if _, charging := snap.Reading("charging"); charging {
			continue
		}
		if r, ok := snap.Reading("battery"); ok && r.Value <= 15 && r.Value < lowestBat {
			lowestBat = r.Value
			sev := core.SeverityWarn
			if r.Value <= 10 {
				sev = core.SeverityCritical
			}
			batState = tray.State{Level: r.Value, Color: severityColor(sev, dark), Dark: dark}
			hasLowBat = true
		}
	}
	if hasLowBat {
		return batState, true
	}
	for _, in := range instances {
		if in.Manifest().Kind != plugin.KindSystem {
			continue
		}
		snap := in.Snapshot()
		for _, id := range []string{"temp", "cpu", "mem", "battery"} {
			if r, ok := snap.Reading(id); ok && r.Severity == core.SeverityCritical {
				return tray.State{Level: r.Value, Color: severityColor(core.SeverityCritical, dark), Dark: dark}, true
			}
		}
	}
	for _, in := range instances {
		if in.Manifest().Kind != plugin.KindNetwork {
			continue
		}
		snap := in.Snapshot()
		if snap.Status == core.StatusError {
			if r, ok := snap.Lead(); ok {
				return tray.State{Level: r.Value, Color: severityColor(core.SeverityCritical, dark), Dark: dark}, true
			}
		}
	}
	return tray.State{}, false
}

func statusRank(s core.Status) int {
	switch s {
	case core.StatusError:
		return 3
	case core.StatusWarn:
		return 2
	case core.StatusOffline:
		return 1
	}
	return 0
}

// severityColor and statusColor match the panel's palette, for the icon the
// tray draws outside of it.
func severityColor(s core.Severity, dark bool) color.NRGBA {
	switch s {
	case core.SeverityWarn:
		return tint(dark, 0xFB, 0xBF, 0x24, 0xB4, 0x53, 0x09)
	case core.SeverityCritical:
		return tint(dark, 0xF8, 0x71, 0x71, 0xDC, 0x26, 0x26)
	case core.SeverityOffline:
		return tint(dark, 0x71, 0x71, 0x7A, 0xA1, 0xA1, 0xAA)
	default:
		return tint(dark, 0x34, 0xD3, 0x99, 0x0F, 0x9D, 0x63)
	}
}

func statusColor(s core.Status, dark bool) color.NRGBA {
	switch s {
	case core.StatusWarn:
		return severityColor(core.SeverityWarn, dark)
	case core.StatusError:
		return severityColor(core.SeverityCritical, dark)
	case core.StatusOffline:
		return severityColor(core.SeverityOffline, dark)
	default:
		return severityColor(core.SeverityOK, dark)
	}
}

func tint(dark bool, dr, dg, db, lr, lg, lb uint8) color.NRGBA {
	if dark {
		return color.NRGBA{R: dr, G: dg, B: db, A: 255}
	}
	return color.NRGBA{R: lr, G: lg, B: lb, A: 255}
}

// toggle shows the panel docked in its corner, or puts it away.
func (s *state) toggle() {
	if s.quitting.Load() || s.win == nil {
		return
	}
	s.fullscreenHidden.Store(false)
	if s.win.IsVisible() {
		s.win.Hide()
		return
	}
	s.show()
}

func (s *state) show() {
	if s.quitting.Load() || s.win == nil {
		return
	}
	s.closeTrayMenu()
	s.refit()
	s.win.Show()
	s.win.Focus()
}

func (s *state) closeTrayMenu() {
	if s.trayMenu != nil {
		m := s.trayMenu
		s.trayMenu = nil
		m.Close()
	}
}

func (s *state) toggleTrayMenu() {
	if s.quitting.Load() || s.tray == nil {
		return
	}
	if s.trayMenu != nil {
		s.closeTrayMenu()
		return
	}
	if s.win != nil && !s.panel.Pinned && !s.panel.Mini {
		s.win.Hide()
	}
	awakeOn, _, awakeUntil := false, time.Time{}, time.Time{}
	if s.keepAwake != nil {
		awakeOn, _, awakeUntil = s.keepAwake.Status()
	}
	var menu *mygo.Window
	act := panel.TrayMenuActions{
		PanelVisible: s.winVisible.Load(),
		Hotkey:       s.host.Hotkey(),
		AwakeOn:      awakeOn,
		AwakeUntil:   awakeUntil,
		OnOpenDashboard: func() {
			s.panel.SetMini(false)
			s.panel.CloseDetail()
			s.show()
		},
		OnOpenDevice: func(id string) {
			s.panel.SetMini(false)
			s.panel.OpenDetail("device:" + id)
			s.show()
		},
		OnTogglePanel: s.toggle,
		OnTogglePin: func() {
			s.panel.Pinned = !s.panel.Pinned
			if s.panel.Pinned {
				s.show()
			}
			s.refresh()
		},
		OnToggleMini: func() {
			s.panel.SetMini(!s.panel.Mini)
			s.show()
		},
		OnSetAwake: s.setAwakeFor,
		OnSetTrayMode: func(mode string) {
			s.host.SetTrayMode(mode)
			s.refreshTrayIcon()
			if menu != nil {
				menu.Invalidate()
			}
		},
		OnSetAppearance: func(mode string) {
			s.host.SetAppearance(mode)
			s.applyAppearance(mode)
			s.refresh()
			if menu != nil {
				menu.Invalidate()
			}
		},
		OnRefresh: func() { s.host.Refresh() },
		OnOpenSettings: func() {
			s.panel.SetMini(false)
			s.panel.CloseDetail()
			s.panel.SetSelected(panel.SettingsPage)
			s.show()
		},
		OnOpenLogs: func() {
			if path, err := paths.Log(); err == nil {
				mygo.Shell.ShowItemInFolder(path)
			}
		},
		OnQuit: func() { mygo.App.Quit() },
		OnDismiss: func() {
			s.closeTrayMenu()
		},
	}
	menuH := s.panel.TrayMenuHeight()
	menu = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      s.tray,
		Placement: mygo.PlacementRightEnd,
		Gap:       6,
		Width:     panel.TrayMenuWidth,
		Height:    menuH,
		Hidden:    true,
		Focusable: true,
		Shadow:    true,
		Vibrancy:  mygo.VibrancyAcrylic,
		Content:   s.panel.TrayMenuContent(act),
	})
	if !s.panel.Acrylic {
		menu.SetVibrancy(mygo.VibrancyNone)
	}
	d := s.display()
	x, y := trayMenuPos(s.tray.Bounds(), s.dockArea(d), panel.TrayMenuWidth, menuH)
	menu.SetPosition(x, y)
	menu.Show()
	menu.Focus()
	menu.OnClose(func(*mygo.CloseEvent) {
		if s.trayMenu == menu {
			s.trayMenu = nil
		}
	})
	s.trayMenu = menu
}

// trayMenuPos places the custom tray menu to the right of the tray icon
// without flipping to its left; when the icon sits near the screen's right
// edge, the menu clamps flush against the work area's right edge.
func trayMenuPos(anchor, area mygo.Rectangle, w, h int) (int, int) {
	if anchor.Width <= 0 || anchor.Height <= 0 {
		return tray.Dock(area, w, h)
	}
	const gap = 6
	x := anchor.X + anchor.Width + gap
	if maxX := area.X + area.Width - w; x > maxX {
		x = maxX
	}
	if x < area.X {
		x = area.X
	}
	var y int
	switch {
	case anchor.Y+anchor.Height <= area.Y:
		// Top taskbar: open directly below it.
		y = area.Y
	case anchor.Y >= area.Y+area.Height:
		// Bottom taskbar: sit directly above it.
		y = area.Y + area.Height - h
	default:
		// Tray overflow flyout inside the work area: bottom-align with the icon.
		y = anchor.Y + anchor.Height - h
	}
	if maxY := area.Y + area.Height - h; y > maxY {
		y = maxY
	}
	if y < area.Y {
		y = area.Y
	}
	return x, y
}

func (s *state) awakeTooltipLine() string {
	if s.keepAwake == nil {
		return ""
	}
	on, since, until := s.keepAwake.Status()
	if !on {
		return ""
	}
	now := time.Now()
	if !until.IsZero() {
		rem := until.Sub(now)
		if rem < time.Minute {
			return "屏幕常亮中 · 剩余不足 1 分钟"
		}
		return fmt.Sprintf("屏幕常亮中 · 剩余 %s", core.FormatSpan(rem))
	}
	if !since.IsZero() && now.Sub(since) >= time.Minute {
		return fmt.Sprintf("屏幕常亮中 · 已持续 %s", core.FormatSpan(now.Sub(since)))
	}
	return "屏幕常亮中"
}

func (s *state) setAwakeFor(d time.Duration) {
	if s.keepAwake == nil {
		return
	}
	var err error
	if d < 0 {
		err = s.keepAwake.Set(false)
		if err == nil {
			s.panel.KeepAwake = false
		}
	} else {
		err = s.keepAwake.SetFor(d)
		if err == nil {
			s.panel.KeepAwake = true
		}
	}
	if err != nil {
		log.Printf("切换屏幕常亮失败：%v", err)
		return
	}
	s.refresh()
}

// traySummaryLabel formats a compact, scannable status line for a monitor in
// the tray right-click menu.
func traySummaryLabel(in *app.Instance, snap core.Snapshot) string {
	if !in.Manifest().Combined {
		var parts []string
		if snap.Health > 0 {
			h := fmt.Sprintf("%d", snap.Health)
			if snap.HealthNote != "" {
				h += " " + snap.HealthNote
			}
			parts = append(parts, h)
		}
		if r, ok := snap.Reading("cpu"); ok {
			if v := r.Format(); v != "" {
				parts = append(parts, "CPU "+v)
			}
		}
		if r, ok := snap.Reading("mem"); ok {
			if v := r.Format(); v != "" {
				parts = append(parts, "内存 "+v)
			}
		}
		if len(parts) > 0 {
			return in.Name + "  " + strings.Join(parts, " · ")
		}
	}
	if value := panel.Headline(snap); value != "" {
		return in.Name + "  " + value
	}
	return in.Name + " · " + snap.Status.String()
}

// buildMenu is the tray's right-click menu: live status shortcuts, panel
// controls, quick tray/appearance switches, and app actions.
func (s *state) buildMenu() *mygo.Menu {
	return mygo.NewMenu(s.buildMenuItems())
}

func (s *state) buildMenuItems() []*mygo.MenuItem {
	instances := s.host.Instances()
	items := make([]*mygo.MenuItem, 0, len(instances)+16)
	shown := 0
	for _, in := range instances {
		snap := in.Snapshot()
		if in.Manifest().HideWhenOffline && len(snap.Readings) == 0 {
			continue
		}
		shown++
		id := in.ID
		combined := in.Manifest().Combined
		items = append(items, &mygo.MenuItem{
			Label: traySummaryLabel(in, snap),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				s.panel.SetMini(false)
				if combined {
					s.panel.OpenDetail("device:" + id)
				} else {
					s.panel.CloseDetail()
					s.panel.SetSelected(id)
				}
				s.show()
			},
		})
	}
	if shown == 0 {
		items = append(items, &mygo.MenuItem{Label: "还没有监控项", Disabled: true})
	}

	awakeOn, _, awakeUntil := false, time.Time{}, time.Time{}
	if s.keepAwake != nil {
		awakeOn, _, awakeUntil = s.keepAwake.Status()
	}
	awakeLabel := "屏幕常亮"
	awakeForever := awakeOn && awakeUntil.IsZero()
	if awakeOn {
		if !awakeUntil.IsZero() {
			if rem := time.Until(awakeUntil); rem >= time.Minute {
				awakeLabel = fmt.Sprintf("屏幕常亮（剩余 %s）", core.FormatSpan(rem))
			} else {
				awakeLabel = "屏幕常亮（不足 1 分钟）"
			}
		} else {
			awakeLabel = "屏幕常亮（已开启）"
		}
	}

	hkAccel := s.host.Hotkey()
	if hkAccel == app.HotkeyNone {
		hkAccel = ""
	}
	toggleLabel := "显示面板"
	if s.winVisible.Load() {
		toggleLabel = "隐藏面板"
	}

	curTrayMode := s.host.TrayMode()
	trayModeSpecs := []struct {
		mode, label string
	}{
		{app.TrayAuto, "自动切换"},
		{app.TrayMouse, "鼠标电量"},
		{app.TrayHealth, "健康评分"},
		{app.TrayCPU, "CPU 占用"},
		{app.TrayMem, "内存占用"},
		{app.TrayTemp, "系统温度"},
	}
	trayModeItems := make([]*mygo.MenuItem, 0, len(trayModeSpecs))
	for _, spec := range trayModeSpecs {
		m := spec.mode
		trayModeItems = append(trayModeItems, &mygo.MenuItem{
			Label:   spec.label,
			Type:    mygo.MenuItemRadio,
			Checked: curTrayMode == m,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				s.host.SetTrayMode(m)
				s.refreshTrayIcon()
			},
		})
	}

	curAppearance := s.host.Appearance()
	appearanceSpecs := []struct {
		mode, label string
	}{
		{app.AppearanceAuto, "跟随系统"},
		{app.AppearanceLight, "浅色"},
		{app.AppearanceDark, "深色"},
	}
	appearanceItems := make([]*mygo.MenuItem, 0, len(appearanceSpecs))
	for _, spec := range appearanceSpecs {
		m := spec.mode
		appearanceItems = append(appearanceItems, &mygo.MenuItem{
			Label:   spec.label,
			Type:    mygo.MenuItemRadio,
			Checked: curAppearance == m,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				s.host.SetAppearance(m)
				s.applyAppearance(m)
				s.refresh()
			},
		})
	}

	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: toggleLabel, Accelerator: hkAccel,
			Click: func(*mygo.MenuItem, *mygo.Window) { s.toggle() }},
		&mygo.MenuItem{
			Label:   "固定面板",
			Type:    mygo.MenuItemCheckbox,
			Checked: s.panel.Pinned,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				s.panel.Pinned = !s.panel.Pinned
				if s.panel.Pinned {
					s.show()
				}
				s.refresh()
			},
		},
		&mygo.MenuItem{
			Label:       "迷你悬浮条",
			Accelerator: "CmdOrCtrl+M",
			Type:        mygo.MenuItemCheckbox,
			Checked:     s.panel.Mini,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				s.panel.SetMini(!s.panel.Mini)
				s.show()
			},
		},
		&mygo.MenuItem{
			Label: awakeLabel,
			Submenu: []*mygo.MenuItem{
				{Label: "关闭", Type: mygo.MenuItemRadio, Checked: !awakeOn, Disabled: !awakeOn,
					Click: func(*mygo.MenuItem, *mygo.Window) { s.setAwakeFor(-1) }},
				mygo.Separator(),
				{Label: "30 分钟", Click: func(*mygo.MenuItem, *mygo.Window) { s.setAwakeFor(30 * time.Minute) }},
				{Label: "1 小时", Click: func(*mygo.MenuItem, *mygo.Window) { s.setAwakeFor(time.Hour) }},
				{Label: "2 小时", Click: func(*mygo.MenuItem, *mygo.Window) { s.setAwakeFor(2 * time.Hour) }},
				{Label: "一直常亮", Type: mygo.MenuItemRadio, Checked: awakeForever,
					Click: func(*mygo.MenuItem, *mygo.Window) { s.setAwakeFor(0) }},
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{Label: "托盘显示", Submenu: trayModeItems},
		&mygo.MenuItem{Label: "外观", Submenu: appearanceItems},
		mygo.Separator(),
		&mygo.MenuItem{Label: "刷新全部", Accelerator: "CmdOrCtrl+R",
			Click: func(*mygo.MenuItem, *mygo.Window) { s.host.Refresh() }},
		&mygo.MenuItem{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) {
			s.panel.SetMini(false)
			s.panel.CloseDetail()
			s.panel.SetSelected(panel.SettingsPage)
			s.show()
		}},
		&mygo.MenuItem{Label: "打开日志目录", Click: func(*mygo.MenuItem, *mygo.Window) {
			if path, err := paths.Log(); err == nil {
				mygo.Shell.ShowItemInFolder(path)
			}
		}},
		mygo.Separator(),
		&mygo.MenuItem{Label: "退出 SeeAll", Role: mygo.RoleQuit},
	)
	return items
}
