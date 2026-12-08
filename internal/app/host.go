// Package app runs the plugins, keeps what they report and remembers the
// user's setup on disk.
package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

// Instance is one running monitor the app keeps: the mouse, the system.
type Instance struct {
	// ID is unique across the app: "mouse", "system".
	ID string
	// PluginID names the plugin that made it.
	PluginID string
	// Name is what the sidebar shows.
	Name string
	// Env is the instance's connection to the app.
	Env *plugin.Env

	mu      sync.RWMutex
	monitor plugin.Instance
	snap    core.Snapshot
	history map[string]*core.Ring
}

// Snapshot returns the instance's newest snapshot.
func (in *Instance) Snapshot() core.Snapshot {
	in.mu.RLock()
	defer in.mu.RUnlock()
	return in.snap
}

// History returns the values kept for one reading.
func (in *Instance) History(readingID string) []float64 {
	in.mu.RLock()
	ring := in.history[readingID]
	in.mu.RUnlock()
	if ring == nil {
		return nil
	}
	return ring.Values()
}

// Manifest returns the plugin's manifest.
func (in *Instance) Manifest() plugin.Manifest { return in.Env.Manifest() }

// Settings returns the instance's settings.
func (in *Instance) Settings() *plugin.Settings { return in.Env.Settings() }

// Host owns the plugins, the instances and the settings file.
type Host struct {
	mu        sync.RWMutex
	saveMu    sync.Mutex
	plugins   []plugin.Plugin
	instances []*Instance
	byID      map[string]*Instance
	storePath string
	saved     fileState
	// adoptLegacy lets Load take over a pre-move settings file from the
	// per-user folder. It is off unless the app asks: a host pointed at any
	// other folder — a test's temporary one — must see only what is there.
	adoptLegacy bool
	// initialHidden tells Load that the app is launching quietly into the tray
	// (e.g. open-at-login), so visibility-aware plugins start in hidden mode
	// without doing full-dashboard work on their initial sample.
	initialHidden bool

	// OnChange runs after a snapshot or a setting changes, on the goroutine
	// that changed it. The UI sets it to repaint.
	OnChange func()
	// Logf writes a line to the log file.
	Logf func(format string, args ...any)
}

// NewHost makes a host with the built-in plugins, reading the settings file
// in dir.
func NewHost(dir string) *Host {
	h := &Host{
		byID:      map[string]*Instance{},
		storePath: filepath.Join(dir, "seeall.json"),
		OnChange:  func() {},
		Logf:      func(string, ...any) {},
	}
	h.plugins = Builtin()
	return h
}

// Plugins returns the plugins the app knows.
func (h *Host) Plugins() []plugin.Plugin {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]plugin.Plugin, len(h.plugins))
	copy(out, h.plugins)
	return out
}

// Plugin finds a plugin by ID.
func (h *Host) Plugin(id string) plugin.Plugin {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, p := range h.plugins {
		if p.Manifest().ID == id {
			return p
		}
	}
	return nil
}

// Instances returns the running instances, in sidebar order.
func (h *Host) Instances() []*Instance {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*Instance, len(h.instances))
	copy(out, h.instances)
	return out
}

// Instance finds one by ID.
func (h *Host) Instance(id string) *Instance {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byID[id]
}

// Load reads the settings file and starts every plugin. There is nothing to
// add and nothing to remove: the panel always shows everything the app can
// watch, so the file carries the settings each plugin was given rather than a
// list of which ones to run.
func (h *Host) Load() error {
	state, err := h.readState()
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.saved = state
	h.mu.Unlock()

	for _, p := range h.Plugins() {
		m := p.Manifest()
		h.start(p, m.DefaultInstance, settingsOf(state, m.ID))
	}
	return nil
}

// settingsOf returns the settings a plugin was saved with, or nil for one the
// file has never seen.
func settingsOf(state fileState, pluginID string) map[string]string {
	for _, saved := range state.Instances {
		if saved.PluginID == pluginID {
			return saved.Settings
		}
	}
	return nil
}

// start makes and runs one plugin's instance. There is one per plugin: a
// monitor is part of the app rather than something the user arranges, so its
// name comes from the manifest and its settings from the file.
func (h *Host) start(p plugin.Plugin, name string, values map[string]string) *Instance {
	m := p.Manifest()
	if name == "" {
		name = m.DefaultInstance
	}
	settings := plugin.NewSettings(m.Settings)
	if values != nil {
		settings.Load(values)
	}
	env := plugin.NewEnv(m.ID, m, settings)
	env.SetDataDir(filepath.Dir(h.storePath))
	in := &Instance{ID: m.ID, PluginID: m.ID, Name: name, Env: env, history: map[string]*core.Ring{}}
	env.SetLog(h.Logf)
	env.SetPublishHook(h.storeSnapshot)
	in.monitor = p.New(env)
	env.Settings().OnChange(func(key, value string) {
		h.save()
		if in.monitor != nil {
			go in.monitor.Poll()
		}
		h.OnChange()
	})

	h.mu.Lock()
	h.instances = append(h.instances, in)
	h.byID[m.ID] = in
	visible := !h.initialHidden
	mini := h.saved.UI.MiniMode
	h.mu.Unlock()

	if in.monitor != nil {
		if ps, ok := in.monitor.(panelStateAware); ok {
			ps.SetPanelState(visible, mini)
		} else if v, ok := in.monitor.(visibilityAware); ok {
			v.SetVisible(visible && !mini)
		}
		in.monitor.Start()
	}
	h.save()
	h.OnChange()
	return in
}

// Refresh asks every instance for a snapshot now.
func (h *Host) Refresh() {
	for _, in := range h.Instances() {
		if in.monitor != nil {
			go in.monitor.Poll()
		}
	}
}

// RefreshOne asks one instance for a snapshot now.
func (h *Host) RefreshOne(id string) {
	if in := h.Instance(id); in != nil && in.monitor != nil {
		go in.monitor.Poll()
	}
}

// visibilityAware is an optional hook a plugin instance may implement when it
// can skip expensive work (such as enumerating every process) while the panel
// is hidden.
type visibilityAware interface {
	SetVisible(bool)
}

// panelStateAware is an optional richer visibility hook for plugins that
// distinguish the full dashboard, the compact mini HUD, and the hidden state.
type panelStateAware interface {
	SetPanelState(visible, mini bool)
}

// SetVisible tells plugins whether the full panel window is currently shown.
func (h *Host) SetVisible(visible bool) {
	h.SetPanelState(visible, false)
}

// SetPanelState tells plugins whether the window is visible and whether it is
// currently collapsed into the floating mini HUD bar.
func (h *Host) SetPanelState(visible, mini bool) {
	fullVisible := visible && !mini
	for _, in := range h.Instances() {
		if ps, ok := in.monitor.(panelStateAware); ok {
			ps.SetPanelState(visible, mini)
			continue
		}
		if v, ok := in.monitor.(visibilityAware); ok {
			v.SetVisible(fullVisible)
		}
	}
}

// resumeAware is an optional hook a plugin instance may implement to recover
// cleanly after the host machine wakes from sleep or Modern Standby.
type resumeAware interface {
	OnResume()
}

// NotifyResume tells every resume-aware plugin that the machine just woke from
// sleep so stale sockets, deltas, and caches recover immediately.
func (h *Host) NotifyResume() {
	for _, in := range h.Instances() {
		if r, ok := in.monitor.(resumeAware); ok {
			go r.OnResume()
		}
	}
}

type trafficResetter interface {
	ResetDailyTraffic()
}

// ResetDailyTraffic asks any plugin tracking daily traffic counters to zero
// today's totals immediately.
func (h *Host) ResetDailyTraffic() {
	for _, in := range h.Instances() {
		if tr, ok := in.monitor.(trafficResetter); ok {
			go tr.ResetDailyTraffic()
		}
	}
}

// Stop ends every instance, as quitting does.
func (h *Host) Stop() {
	for _, in := range h.Instances() {
		if in.monitor != nil {
			in.monitor.Stop()
		}
	}
}

// storeSnapshot keeps a snapshot and its history, then repaints the panel.
func (h *Host) storeSnapshot(instanceID string, snap core.Snapshot) {
	in := h.Instance(instanceID)
	if in == nil {
		return
	}
	in.mu.Lock()
	in.snap = snap
	if in.history == nil {
		in.history = map[string]*core.Ring{}
	}
	for _, r := range snap.Readings {
		// A reading made of words has no series to keep — "无线" does not
		// move. One that carries both a number and its wording does: the
		// network's rate is a number of bytes per second written as "1.7
		// KB/s", and the card's chart has nothing to draw without it.
		if r.Text != "" && r.Value == 0 {
			continue
		}
		ring := in.history[r.ID]
		if ring == nil {
			ring = core.NewRing(120)
			in.history[r.ID] = ring
		}
		ring.Push(r.Value)
	}
	in.mu.Unlock()
	h.OnChange()
}

// now is time.Now, replaceable by tests.
var now = time.Now

// ---- settings file ----

type fileState struct {
	Version   int          `json:"version"`
	Instances []savedEntry `json:"instances"`
	UI        savedUI      `json:"ui"`
}

type savedEntry struct {
	PluginID string            `json:"plugin"`
	Name     string            `json:"name"`
	Settings map[string]string `json:"settings"`
}

type savedPos struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type savedUI struct {
	LastInstance string `json:"lastInstance"`
	StartAtLogin *bool  `json:"startAtLogin"`
	// Opacity is how solid the panel is, from MinPanelOpacity to 1; nil on a
	// file written before the slider existed, which means opaque.
	Opacity *float64 `json:"opacity,omitempty"`
	// TrayMode picks what number the tray ring shows when the panel is closed.
	TrayMode string `json:"trayMode,omitempty"`
	// TrayAlert lets critical readings or <=15% peripheral batteries take over
	// the tray ring in red even when another metric is pinned. Nil means on.
	TrayAlert *bool `json:"trayAlert,omitempty"`
	// Hotkey is the global shortcut that toggles the panel ("none" disables it).
	Hotkey string `json:"hotkey,omitempty"`
	// MiniMode keeps the panel collapsed into a draggable mini HUD bar.
	MiniMode bool `json:"miniMode,omitempty"`
	// MiniPos remembers where the user last dragged the mini HUD bar (in DIPs).
	MiniPos *savedPos `json:"miniPos,omitempty"`
	// MiniPreset picks which metrics appear in the floating mini HUD bar.
	MiniPreset string `json:"miniPreset,omitempty"`
	// FullscreenHide automatically hides the mini HUD during full-screen games
	// or video playback. Nil means enabled by default.
	FullscreenHide *bool `json:"fullscreenHide,omitempty"`
	// Appearance picks light, dark, or system-following ("auto") panel look.
	Appearance string `json:"appearance,omitempty"`
	// Acrylic toggles Windows 11 Acrylic translucent backdrop (nil means on).
	Acrylic *bool `json:"acrylic,omitempty"`
	// AcrylicStrength tunes the frosted tint density over Acrylic from 0 (most
	// translucent) to 1 (most frosted); nil means DefaultAcrylicStrength.
	AcrylicStrength *float64 `json:"acrylicStrength,omitempty"`
}

func (h *Host) readState() (fileState, error) {
	var state fileState
	data, err := os.ReadFile(h.storePath)
	if err != nil {
		if !os.IsNotExist(err) {
			return state, err
		}
		if h.adoptLegacy {
			return h.adoptLegacyState()
		}
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		// A corrupt file is renamed rather than thrown away, so the user
		// can look at it.
		_ = os.Rename(h.storePath, h.storePath+".broken")
		return fileState{}, nil
	}
	return state, nil
}

// executablePath is os.Executable, replaceable by tests that must not touch
// the real executable folder.
var executablePath = os.Executable

// AdoptLegacySettings turns on the one-time move of a settings file written by
// an earlier build that kept its files beside the executable. Only the real app
// calls it: a host made for a test must not read the machine's own settings.
func (h *Host) AdoptLegacySettings() { h.adoptLegacy = true }

// SetInitialHidden configures whether plugins should start in hidden mode when
// Load starts them (used for quiet open-at-login launches).
func (h *Host) SetInitialHidden(hidden bool) { h.initialHidden = hidden }

// adoptLegacyState reads the settings a build that kept its files beside the
// executable left there, and marks those files as taken.
//
// It runs only when the app's own file in the OS user data folder is missing,
// and it moves the old one aside as it reads it. Marking it is what makes this
// a move rather than a fallback: only a file that has not been taken yet can be
// a first-run migration.
func (h *Host) adoptLegacyState() (fileState, error) {
	var state fileState
	legacy := h.legacyStorePath()
	if legacy == "" {
		return state, nil
	}
	data, err := os.ReadFile(legacy)
	if err != nil {
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return fileState{}, nil
	}
	// Taken. A file that cannot be moved is left alone rather than read
	// again next launch: the settings already came across.
	_ = os.Rename(legacy, legacy+".migrated")
	h.adoptLegacyTraffic(filepath.Dir(legacy))
	return state, nil
}

// adoptLegacyTraffic moves an existing daily traffic counter beside the
// executable into the new data directory if none exists there yet.
func (h *Host) adoptLegacyTraffic(legacyDir string) {
	oldPath := filepath.Join(legacyDir, "traffic.json")
	newDir := filepath.Dir(h.storePath)
	newPath := filepath.Join(newDir, "traffic.json")
	if samePath(oldPath, newPath) {
		return
	}
	if _, err := os.Stat(newPath); err == nil {
		return
	}
	data, err := os.ReadFile(oldPath)
	if err != nil {
		return
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return
	}
	if err := os.WriteFile(newPath, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(oldPath, oldPath+".migrated")
}

// legacyStorePath is where an earlier build that kept its files beside the
// executable wrote the settings, or "" when that is the same place the app uses
// now.
func (h *Host) legacyStorePath() string {
	exe, err := executablePath()
	if err != nil || exe == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	old := filepath.Join(filepath.Dir(exe), "seeall.json")
	if samePath(old, h.storePath) {
		return ""
	}
	return old
}

// samePath reports whether two paths name the same file, allowing for the
// slashes and letter case Windows treats as the same.
func samePath(a, b string) bool {
	clean := func(p string) string {
		return strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
	}
	return clean(a) == clean(b)
}

// save writes the settings file. It runs on whichever goroutine changed
// something, and never blocks the UI for long: the file is a few hundred
// bytes.
func (h *Host) save() {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()

	state := fileState{Version: 1}
	h.mu.RLock()
	state.UI = h.saved.UI
	for _, in := range h.instances {
		state.Instances = append(state.Instances, savedEntry{
			PluginID: in.PluginID,
			Name:     in.Name,
			Settings: in.Env.Settings().All(),
		})
	}
	h.mu.RUnlock()
	state.Instances = append([]savedEntry(nil), state.Instances...)

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(h.storePath), 0o755); err != nil {
		return
	}
	tmp := h.storePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, h.storePath)
}

// StartAtLogin reports whether the app starts with Windows.
func (h *Host) StartAtLogin() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.StartAtLogin == nil {
		return true
	}
	return *h.saved.UI.StartAtLogin
}

// SetStartAtLogin remembers the choice.
func (h *Host) SetStartAtLogin(on bool) {
	h.mu.Lock()
	h.saved.UI.StartAtLogin = &on
	h.mu.Unlock()
	h.save()
}

// MinPanelOpacity is how faint the panel may get. Below it the text stops
// being readable, and a panel the user cannot read is worse than one they
// cannot see through.
const MinPanelOpacity = 0.4

// PanelOpacity returns how solid the panel is, from MinPanelOpacity to 1.
func (h *Host) PanelOpacity() float64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.Opacity == nil {
		return 1
	}
	return clampOpacity(*h.saved.UI.Opacity)
}

// SetPanelOpacity remembers how solid the panel is.
func (h *Host) SetPanelOpacity(v float64) {
	h.mu.Lock()
	value := clampOpacity(v)
	if h.saved.UI.Opacity != nil && *h.saved.UI.Opacity == value {
		h.mu.Unlock()
		return
	}
	h.saved.UI.Opacity = &value
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// ClampOpacityForTest is clampOpacity, for the panel's tests to check the
// floor a slider cannot cross.
func ClampOpacityForTest(v float64) float64 { return clampOpacity(v) }

// clampOpacity keeps a panel solid enough to read.
func clampOpacity(v float64) float64 {
	if v < MinPanelOpacity {
		return MinPanelOpacity
	}
	if v > 1 {
		return 1
	}
	return v
}

// DefaultAcrylicStrength is the balanced frosted tint density over Win11 Acrylic.
const DefaultAcrylicStrength = 0.5

// Acrylic reports whether the Windows 11 Acrylic backdrop is enabled.
func (h *Host) Acrylic() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.Acrylic == nil {
		return true
	}
	return *h.saved.UI.Acrylic
}

// SetAcrylic persists whether the Acrylic backdrop is enabled.
func (h *Host) SetAcrylic(on bool) {
	h.mu.Lock()
	if h.saved.UI.Acrylic != nil && *h.saved.UI.Acrylic == on {
		h.mu.Unlock()
		return
	}
	h.saved.UI.Acrylic = &on
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// AcrylicStrength returns the frosted tint density over Acrylic, from 0 to 1.
func (h *Host) AcrylicStrength() float64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.AcrylicStrength == nil {
		return DefaultAcrylicStrength
	}
	return clampUnit(*h.saved.UI.AcrylicStrength)
}

// SetAcrylicStrength persists the frosted tint density over Acrylic (0 to 1).
func (h *Host) SetAcrylicStrength(v float64) {
	h.mu.Lock()
	value := clampUnit(v)
	if h.saved.UI.AcrylicStrength != nil && *h.saved.UI.AcrylicStrength == value {
		h.mu.Unlock()
		return
	}
	h.saved.UI.AcrylicStrength = &value
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Tray icon display modes persisted in ui.trayMode.
const (
	TrayAuto   = "auto"
	TrayMouse  = "mouse"
	TrayHealth = "health"
	TrayCPU    = "cpu"
	TrayMem    = "mem"
	TrayTemp   = "temp"
)

func normalizeTrayMode(mode string) string {
	switch mode {
	case TrayAuto, TrayMouse, TrayHealth, TrayCPU, TrayMem, TrayTemp:
		return mode
	default:
		return TrayAuto
	}
}

// TrayMode returns which metric the tray icon ring displays.
func (h *Host) TrayMode() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return normalizeTrayMode(h.saved.UI.TrayMode)
}

// SetTrayMode saves which metric the tray icon ring displays and refreshes UI.
func (h *Host) SetTrayMode(mode string) {
	mode = normalizeTrayMode(mode)
	h.mu.Lock()
	if normalizeTrayMode(h.saved.UI.TrayMode) == mode && h.saved.UI.TrayMode == mode {
		h.mu.Unlock()
		return
	}
	h.saved.UI.TrayMode = mode
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// TrayAlert reports whether urgent battery/system states override the tray ring.
func (h *Host) TrayAlert() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.TrayAlert == nil {
		return true
	}
	return *h.saved.UI.TrayAlert
}

// SetTrayAlert saves whether urgent states take over the tray ring.
func (h *Host) SetTrayAlert(on bool) {
	h.mu.Lock()
	if h.saved.UI.TrayAlert != nil && *h.saved.UI.TrayAlert == on {
		h.mu.Unlock()
		return
	}
	h.saved.UI.TrayAlert = &on
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// Supported global shortcut presets persisted in ui.hotkey.
const (
	HotkeyDefault = "Alt+Shift+S"
	HotkeyCtrlAlt = "Ctrl+Alt+S"
	HotkeyAltSpc  = "Alt+Space"
	HotkeyCtrlShM = "Ctrl+Shift+M"
	HotkeyNone    = "none"
)

func normalizeHotkey(hk string) string {
	switch hk {
	case HotkeyDefault, HotkeyCtrlAlt, HotkeyAltSpc, HotkeyCtrlShM, HotkeyNone:
		return hk
	default:
		return HotkeyDefault
	}
}

// Hotkey returns the active global panel toggle shortcut, or HotkeyNone.
func (h *Host) Hotkey() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return normalizeHotkey(h.saved.UI.Hotkey)
}

// SetHotkey persists the global toggle shortcut.
func (h *Host) SetHotkey(hk string) {
	hk = normalizeHotkey(hk)
	h.mu.Lock()
	if normalizeHotkey(h.saved.UI.Hotkey) == hk && h.saved.UI.Hotkey == hk {
		h.mu.Unlock()
		return
	}
	h.saved.UI.Hotkey = hk
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// MiniMode reports whether the panel is collapsed into the floating mini HUD.
func (h *Host) MiniMode() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.saved.UI.MiniMode
}

// SetMiniMode persists whether the floating mini HUD is active.
func (h *Host) SetMiniMode(on bool) {
	h.mu.Lock()
	if h.saved.UI.MiniMode == on {
		h.mu.Unlock()
		return
	}
	h.saved.UI.MiniMode = on
	h.mu.Unlock()
	h.save()
}

// MiniPos returns the saved top-left position of the mini HUD in DIPs.
func (h *Host) MiniPos() (x, y int, ok bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.MiniPos == nil {
		return 0, 0, false
	}
	return h.saved.UI.MiniPos.X, h.saved.UI.MiniPos.Y, true
}

// SetMiniPos persists the mini HUD's top-left screen position in DIPs.
func (h *Host) SetMiniPos(x, y int) {
	h.mu.Lock()
	if h.saved.UI.MiniPos != nil && h.saved.UI.MiniPos.X == x && h.saved.UI.MiniPos.Y == y {
		h.mu.Unlock()
		return
	}
	h.saved.UI.MiniPos = &savedPos{X: x, Y: y}
	h.mu.Unlock()
	h.save()
}

// Mini HUD metric presets persisted in ui.miniPreset.
const (
	MiniBalanced = "balanced" // CPU, GPU, MEM, NET, Device/Battery
	MiniGaming   = "gaming"   // CPU, GPU, TEMP, MEM, NET
	MiniNetwork  = "network"  // DL, UL, CPU, MEM, Device/Battery
)

func normalizeMiniPreset(p string) string {
	switch p {
	case MiniBalanced, MiniGaming, MiniNetwork:
		return p
	default:
		return MiniBalanced
	}
}

// MiniPreset returns the active floating mini HUD metric preset.
func (h *Host) MiniPreset() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return normalizeMiniPreset(h.saved.UI.MiniPreset)
}

// SetMiniPreset persists which metrics appear on the floating mini HUD bar.
func (h *Host) SetMiniPreset(preset string) {
	preset = normalizeMiniPreset(preset)
	h.mu.Lock()
	if normalizeMiniPreset(h.saved.UI.MiniPreset) == preset && h.saved.UI.MiniPreset == preset {
		h.mu.Unlock()
		return
	}
	h.saved.UI.MiniPreset = preset
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// FullscreenHide reports whether the mini HUD automatically hides during
// full-screen apps, games, or presentations.
func (h *Host) FullscreenHide() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.saved.UI.FullscreenHide == nil {
		return true
	}
	return *h.saved.UI.FullscreenHide
}

// SetFullscreenHide persists whether the mini HUD hides during full-screen apps.
func (h *Host) SetFullscreenHide(on bool) {
	h.mu.Lock()
	if h.saved.UI.FullscreenHide != nil && *h.saved.UI.FullscreenHide == on {
		h.mu.Unlock()
		return
	}
	h.saved.UI.FullscreenHide = &on
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// Appearance modes persisted in ui.appearance.
const (
	AppearanceAuto  = "auto"  // follow Windows light/dark appearance
	AppearanceLight = "light" // light Apple native look
	AppearanceDark  = "dark"  // dark Apple native look
)

func normalizeAppearance(mode string) string {
	switch mode {
	case AppearanceAuto, AppearanceLight, AppearanceDark:
		return mode
	default:
		return AppearanceAuto
	}
}

// Appearance returns the user's chosen panel appearance mode.
func (h *Host) Appearance() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return normalizeAppearance(h.saved.UI.Appearance)
}

// SetAppearance persists the user's chosen light/dark/auto appearance mode.
func (h *Host) SetAppearance(mode string) {
	mode = normalizeAppearance(mode)
	h.mu.Lock()
	if normalizeAppearance(h.saved.UI.Appearance) == mode && h.saved.UI.Appearance == mode {
		h.mu.Unlock()
		return
	}
	h.saved.UI.Appearance = mode
	h.mu.Unlock()
	h.save()
	h.OnChange()
}

// LastInstance returns the instance the panel showed last, or "".
func (h *Host) LastInstance() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.saved.UI.LastInstance
}

// SetLastInstance remembers which instance the panel showed.
func (h *Host) SetLastInstance(id string) {
	h.mu.Lock()
	if h.saved.UI.LastInstance == id {
		h.mu.Unlock()
		return
	}
	h.saved.UI.LastInstance = id
	h.mu.Unlock()
	h.save()
}
