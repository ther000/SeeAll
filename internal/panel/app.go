package panel

import (
	"sort"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

// App is the panel's state. The view is a function of it, and it changes only
// on the main thread, as MyGo requires.
type App struct {
	// Host runs the plugins.
	Host *app.Host
	// Select is called when the panel changes page: the app remembers the
	// choice for the tray menu.
	Select func(id string)
	// Size is the window's size, as the app worked it out for its display.
	Size Metrics

	// selected is the page the panel shows: a monitor, or SettingsPage. The
	// dashboard itself is one page, so it only says whether the settings are
	// open and which monitor the tray menu is about.
	selected string
	// drafts keeps each settings field's value while it is being typed, so
	// that a half-typed host name does not restart a poller.
	drafts map[string]string

	// Opacity is how solid the settings page is drawing the panel, from 0 to
	// 1. A drag changes it while the pointer is down; OnOpacity is what makes
	// the window follow, and the file is written once the pointer is up.
	Opacity float64
	// OnOpacity is called while the slider moves, so the window fades as the
	// user drags rather than when they let go.
	OnOpacity func(float64)
	// opacityDirty is set while a drag has changed the value but not saved it.
	opacityDirty bool

	// Acrylic enables the Windows 11 Acrylic backdrop, and AcrylicStrength
	// tunes the frosted tint density over it (0 = most clear, 1 = most frosted).
	Acrylic         bool
	AcrylicStrength float64
	OnAcrylic       func(bool)
	acrylicDirty    bool

	// PerPixelAlpha reports that the host window composites premultiplied
	// per-pixel alpha directly (DirectComposition on Windows 11 22H2+), so
	// Opacity fades only background surfaces while text and icons stay opaque.
	PerPixelAlpha bool

	// KeepAwake is whether the panel is holding the screen on, and
	// OnKeepAwake asks the machine for that. The app owns the request — a
	// hold belongs to a thread, and this one is the app's, not the panel's —
	// and the panel only keeps the state its button draws.
	KeepAwake     bool
	OnKeepAwake   func(bool) error
	KeepAwakeInfo func() (on bool, since, until time.Time)

	// Pinned keeps the panel open when focus leaves the window so it can sit
	// in the corner alongside work (paired with the opacity slider).
	Pinned bool
	OnPin  func(bool)

	// Mini collapses the panel into a draggable compact HUD bar.
	Mini   bool
	OnMini func(bool)

	// OnHotkey re-registers the OS global shortcut when changed in settings.
	OnHotkey func(string) error
	// OnAppearance updates the OS window appearance source ("auto"/"light"/"dark").
	OnAppearance func(string)
	// SystemDark reports whether the OS is currently in dark mode; nil falls
	// back to the UI context's theme dark flag.
	SystemDark func() bool

	// OnCopy writes text to the clipboard, OnOpen launches a path or tool,
	// OnReveal highlights a file in Explorer, and OnKillProcess terminates the
	// OS processes behind a process row. All are replaceable in tests.
	OnCopy         func(string)
	OnOpen         func(string) error
	OnReveal       func(string)
	OnKillProcess  func(core.Process) error
	OnSetProxy     func(bool) error
	OnFlushDNS     func() error
	OnFetchNetDiag func(deliver func(core.NetDiag))
	OnPowerPlan    func() string
	OnSetPowerPlan func(string) error
	OnOpenSSH      func(target string) error
	OnDockerAction func(pipePath, containerID, action string) error
	OnDockerLogs   func(pipePath, containerID string, deliver func(logs string, err error))
	OnUnloadAI             func(engine, endpoint, model string) error
	OnInterruptAI          func(engine, endpoint string) error
	OnPhoneAudioConnect    func(deviceID string) error
	OnPhoneAudioDisconnect func() error
	OnResetTraffic         func()
	OnHide         func()

	// detailTarget selects the drill-down detail page ("reading:<id>",
	// "device:<instanceID>", "power", or "procs"), or "" for the main dashboard.
	detailTarget string
	// detailReturn holds the parent detail target when drilling down a second
	// level (e.g. from the unified "power" screen into a single device's trend).
	detailReturn string
	// selectedServer tracks which remote server tab is active on the servers detail page.
	selectedServer string
	// procFilter filters the expanded process detail list by program name.
	procFilter string
	// portFilter filters local TCP listening ports on the network detail page.
	portFilter string
	// powerPlan caches the active Windows power plan when viewing CPU/battery detail.
	powerPlan string
	// confirmKill holds the program name awaiting a second click to terminate.
	confirmKill   string
	confirmKillAt time.Time
	// frozenProcOrder stabilizes process row ordering while the user hovers over
	// the list or confirms termination, preventing 2-second re-sorts from shifting
	// a row under the pointer.
	frozenProcOrder []string
	procListHovered bool
	// confirmKillPort holds the (port, pid) pair awaiting a second click to release.
	confirmKillPort   portConfirmKey
	confirmKillPortAt time.Time

	netDiagMu      sync.Mutex
	netDiag        core.NetDiag
	netDiagLoading bool
	netDiagGen     uint64

	dockerLogMu      sync.Mutex
	dockerLogID      string
	dockerLogName    string
	dockerLogText    string
	dockerLogErr     string
	dockerLogLoading bool
	dockerLogGen     uint64

	// procSort switches the process list between memory (default), CPU, and GPU
	// order when the user clicks the column header.
	procSort procSortMode
	// procGPUOnly filters the expanded process detail list to GPU-active rows.
	procGPUOnly bool
	// focusedField tracks which settings text field had focus on the previous
	// frame so losing focus commits the draft without requiring Enter.
	focusedField string
}

type procSortMode int

const (
	procSortMem procSortMode = iota
	procSortCPU
	procSortGPU
)

// New makes the panel's state.
func New(host *app.Host) *App {
	return &App{
		Host:      host,
		selected:  host.LastInstance(),
		drafts:    map[string]string{},
		Size:            Fit(1920, 1040, 1),
		Opacity:         host.PanelOpacity(),
		OnOpacity:       func(float64) {},
		Acrylic:         host.Acrylic(),
		AcrylicStrength: host.AcrylicStrength(),
		OnAcrylic:       func(bool) {},
		// A panel made on its own has no machine to hold: the app puts the
		// real request here.
		OnKeepAwake: func(bool) error { return nil },
		OnPin:       func(bool) {},
		OnMini:       func(bool) {},
		OnHotkey:     func(string) error { return nil },
		OnAppearance: func(string) {},
		OnCopy:      func(s string) { mygo.Clipboard.WriteText(s) },
		OnOpen:   func(p string) error { return mygo.Shell.OpenPath(p) },
		OnReveal: func(p string) { mygo.Shell.ShowItemInFolder(p) },
	}
}

// SyncOpacity reads how solid the panel should be from the host, which is what
// the app calls once the settings file has been read: the panel is made before
// the file, so its value is the default until then.
func (a *App) SyncOpacity() {
	a.Opacity = a.Host.PanelOpacity()
	a.OnOpacity(a.Opacity)
	a.Acrylic = a.Host.Acrylic()
	a.AcrylicStrength = a.Host.AcrylicStrength()
	a.OnAcrylic(a.Acrylic)
}

// SetSize changes the panel's size, as another display asks for.
func (a *App) SetSize(m Metrics) { a.Size = m }

// Selected returns the page the panel shows: the settings, or a monitor.
func (a *App) Selected() string {
	if a.selected == "" {
		if instances := a.Host.Instances(); len(instances) > 0 {
			return instances[0].ID
		}
		return SettingsPage
	}
	return a.selected
}

// SetSelected shows another page: the settings or a monitor. The panel
// remembers the monitor it was on, so that leaving the settings comes back to
// the machine rather than to a page nobody chose.
func (a *App) SetSelected(id string) {
	if a.selected == SettingsPage && id != SettingsPage {
		a.commitDrafts()
		a.focusedField = ""
	}
	a.selected = id
	if id == SettingsPage {
		a.detailTarget = ""
		a.detailReturn = ""
		a.selectedServer = ""
		a.confirmKill = ""
		a.confirmKillPort = portConfirmKey{}
		a.procFilter = ""
		a.portFilter = ""
		a.frozenProcOrder = nil
		a.procListHovered = false
	}
	if id != SettingsPage {
		a.Host.SetLastInstance(id)
	}
	if a.Select != nil {
		a.Select(id)
	}
}

// View builds the panel: the machine's dashboard, or the settings it opens.
func (a *App) View(c *ui.Context) {
	a.dashboard(c)
	a.handleKeys(c)
}

func (a *App) handleKeys(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyR) || c.Shortcut(0, ui.KeyF5) {
		a.Host.Refresh()
	}
	if c.Shortcut(ui.Cmd, ui.KeyP) {
		a.togglePin()
	}
	if c.Shortcut(ui.Cmd, ui.KeyM) {
		a.SetMini(!a.Mini)
	}
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.Selected() == SettingsPage:
			a.dashBack()
		case a.detailTarget != "":
			a.CloseDetail()
		case a.OnHide != nil:
			a.OnHide()
		}
	}
}

func (a *App) togglePin() {
	a.Pinned = !a.Pinned
	if a.OnPin != nil {
		a.OnPin(a.Pinned)
	}
}

// SetMini switches between the full dashboard and the compact floating HUD bar.
func (a *App) SetMini(on bool) {
	if a.Mini == on {
		return
	}
	a.Mini = on
	if on {
		a.detailTarget = ""
		a.detailReturn = ""
		a.selectedServer = ""
		a.confirmKill = ""
		a.confirmKillPort = portConfirmKey{}
		a.procFilter = ""
		a.portFilter = ""
		a.frozenProcOrder = nil
		a.procListHovered = false
	}
	if a.OnMini != nil {
		a.OnMini(on)
	}
}

// DetailTarget reports the currently open detail page target, or "" on the main dashboard.
func (a *App) DetailTarget() string { return a.detailTarget }

// OpenDetail switches the dashboard into a drill-down detail page for one card.
func (a *App) OpenDetail(target string) {
	a.detailTarget = target
	a.detailReturn = ""
	a.confirmKill = ""
	a.confirmKillPort = portConfirmKey{}
	if target == "reading:net" {
		a.refreshNetDiag()
	}
	if (target == "reading:cpu" || target == "reading:battery" || target == "power") && a.OnPowerPlan != nil {
		a.powerPlan = a.OnPowerPlan()
	}
	if target != "procs" {
		a.procFilter = ""
	}
	if target != "reading:net" {
		a.portFilter = ""
	}
	a.frozenProcOrder = nil
	a.procListHovered = false
}

// openSubDetail drills down from a parent detail screen (such as "power") so
// that Back/Escape returns to the parent screen before the main dashboard.
func (a *App) openSubDetail(target, returnTo string) {
	a.OpenDetail(target)
	a.detailReturn = returnTo
}

// CloseDetail returns from a card drill-down page back to its parent detail
// screen or the main dashboard.
func (a *App) CloseDetail() {
	if a.detailReturn != "" {
		back := a.detailReturn
		a.OpenDetail(back)
		return
	}
	a.detailTarget = ""
	a.detailReturn = ""
	a.selectedServer = ""
	a.confirmKill = ""
	a.confirmKillPort = portConfirmKey{}
	a.procFilter = ""
	a.procGPUOnly = false
	a.portFilter = ""
	a.frozenProcOrder = nil
	a.procListHovered = false
	a.dockerLogMu.Lock()
	a.dockerLogID = ""
	a.dockerLogName = ""
	a.dockerLogText = ""
	a.dockerLogErr = ""
	a.dockerLogLoading = false
	a.dockerLogMu.Unlock()
}

// ClearTransient resets transient confirmation state when the window hides.
func (a *App) ClearTransient() {
	a.confirmKill = ""
	a.confirmKillPort = portConfirmKey{}
	a.frozenProcOrder = nil
	a.procListHovered = false
}

type portConfirmKey struct {
	port uint16
	pid  uint32
}

// SetNetDiag stores the latest on-demand network diagnostic snapshot safely
// from any goroutine.
func (a *App) SetNetDiag(d core.NetDiag) {
	a.netDiagMu.Lock()
	a.netDiag = d
	a.netDiagLoading = false
	a.netDiagMu.Unlock()
}

// setNetProxyEnabled updates only the proxy toggle flag without disturbing an
// in-flight diagnostic probe, advancing netDiagGen so stale probe results
// cannot overwrite the user's new proxy choice.
func (a *App) setNetProxyEnabled(on bool) {
	a.netDiagMu.Lock()
	a.netDiagGen++
	a.netDiag.ProxyEnabled = on
	a.netDiagMu.Unlock()
}

func (a *App) netDiagState() (core.NetDiag, bool) {
	a.netDiagMu.Lock()
	defer a.netDiagMu.Unlock()
	return a.netDiag, a.netDiagLoading
}

func (a *App) refreshNetDiag() {
	if a.OnFetchNetDiag == nil {
		return
	}
	a.netDiagMu.Lock()
	if a.netDiagLoading {
		a.netDiagMu.Unlock()
		return
	}
	a.netDiagLoading = true
	a.netDiagGen++
	gen := a.netDiagGen
	a.netDiagMu.Unlock()
	a.OnFetchNetDiag(func(d core.NetDiag) {
		a.netDiagMu.Lock()
		if a.netDiagGen == gen {
			a.netDiag = d
			a.netDiagLoading = false
		} else {
			// A newer proxy toggle happened mid-flight: keep the new proxy flag
			// while still adopting the fresh latency/port readings.
			d.ProxyEnabled = a.netDiag.ProxyEnabled
			a.netDiag = d
			a.netDiagLoading = false
		}
		a.netDiagMu.Unlock()
	})
}

// sorted puts the monitors in a stable order: by kind, then by name, so the
// page does not reorder itself as snapshots arrive.
func (a *App) sorted(instances []*app.Instance) []*app.Instance {
	out := append([]*app.Instance(nil), instances...)
	sort.SliceStable(out, func(i, j int) bool {
		ki, kj := out[i].Manifest().Kind.Order(), out[j].Manifest().Kind.Order()
		if ki != kj {
			return ki < kj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// emptyDetail is the page for a panel with no monitors at all.
func (a *App) emptyDetail(c *ui.Context, p palette) {
	ui.Column(c).Fill().Center().Gap(8).Padding(24).Children(func() {
		ui.Icon(c, iconGauge).FontSize(28).TextColor(p.TextMuted)
		ui.Text(c, "没有监控项").FontSize(13).Bold()
		ui.Text(c, "暂无可用监控数据源").FontSize(11).TextColor(p.TextMuted)
	})
}
