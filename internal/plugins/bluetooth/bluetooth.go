// Package bluetooth watches connected Bluetooth devices (headphones, mice,
// keyboards, controllers) that report standard battery levels through Windows
// PnP device properties — no vendor drivers and no cgo.
package bluetooth

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	visiblePollInterval     = 15 * time.Second
	hiddenActiveInterval    = 30 * time.Second
	hiddenIdlePollInterval  = 60 * time.Second
)

// Device is one connected Bluetooth device reporting a battery percentage.
type Device struct {
	ID      string
	Name    string
	Battery int
}

// Manifest describes the Bluetooth battery plugin to the host.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "bluetooth",
		Name:            "蓝牙",
		Summary:         "已连接蓝牙耳机、键鼠等设备的电量",
		Kind:            plugin.KindDevice,
		Icon:            "bluetooth",
		DefaultInstance: "蓝牙",
		Combined:        true,
		HideWhenOffline: true,
	}
}

// Plugin is the Bluetooth battery monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return &instance{env: env, scan: scanDevices, visible: true}
}

type instance struct {
	env       *plugin.Env
	scan      func() ([]Device, error)
	mu        sync.Mutex
	started   bool
	visible   bool
	hasActive bool
	published bool
	lastDevs  []Device
	quit      chan struct{}
	wake      chan struct{}
	lastErr   string
}

// SetVisible adapts Bluetooth polling cadence to panel visibility and triggers
// a fresh scan when the panel reopens.
func (in *instance) SetVisible(visible bool) {
	in.mu.Lock()
	changed := in.visible != visible
	in.visible = visible
	wake := in.wake
	in.mu.Unlock()
	if changed && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (in *instance) currentInterval() time.Duration {
	in.mu.Lock()
	vis, active := in.visible, in.hasActive
	in.mu.Unlock()
	if vis {
		return visiblePollInterval
	}
	if active {
		return hiddenActiveInterval
	}
	return hiddenIdlePollInterval
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	in.mu.Lock()
	if in.started {
		in.mu.Unlock()
		return
	}
	in.started = true
	in.quit = make(chan struct{})
	in.wake = make(chan struct{}, 1)
	quit, wake := in.quit, in.wake
	in.mu.Unlock()
	in.Poll()
	go func() {
		timer := time.NewTimer(in.currentInterval())
		defer timer.Stop()
		for {
			select {
			case <-quit:
				return
			case <-wake:
				in.mu.Lock()
				vis := in.visible
				in.mu.Unlock()
				if vis {
					in.Poll()
				}
				resetTimer(timer, in.currentInterval())
			case <-timer.C:
				in.Poll()
				resetTimer(timer, in.currentInterval())
			}
		}
	}()
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	in.mu.Lock()
	if !in.started {
		in.mu.Unlock()
		return
	}
	in.started = false
	quit := in.quit
	in.quit = nil
	in.wake = nil
	in.mu.Unlock()
	close(quit)
}

// OnResume refreshes Bluetooth device battery levels promptly after system wake.
func (in *instance) OnResume() {
	in.Poll()
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	devices, err := in.scan()
	if err != nil {
		in.mu.Lock()
		if in.lastErr != err.Error() {
			in.lastErr = err.Error()
			in.mu.Unlock()
			in.env.Logf("bluetooth: 读取蓝牙电量失败：%v", err)
			return
		}
		in.mu.Unlock()
		return
	}
	ordered := dedupeAndSort(devices)
	in.mu.Lock()
	in.lastErr = ""
	in.hasActive = len(ordered) > 0
	unchanged := in.published && slices.Equal(in.lastDevs, ordered)
	if !unchanged {
		in.published = true
		in.lastDevs = ordered
	}
	in.mu.Unlock()
	if unchanged {
		return
	}
	in.env.Publish(snapshotFor(ordered, time.Now()))
}

// snapshotFor turns the detected Bluetooth devices into one device card
// snapshot. When several devices are connected, the lowest-battery one leads
// so the user notices what needs charging first, while hover lists them all.
func snapshotFor(devices []Device, at time.Time) core.Snapshot {
	if len(devices) == 0 {
		return core.Snapshot{
			At:      at,
			Status:  core.StatusOffline,
			Primary: "battery",
		}
	}
	ordered := dedupeAndSort(devices)
	lead := ordered[0]
	sev := batterySeverity(lead.Battery)

	linkText := "蓝牙"
	var tooltip string
	if len(ordered) > 1 {
		linkText = fmt.Sprintf("蓝牙 · %d 台", len(ordered))
		lines := make([]string, 0, len(ordered))
		for _, d := range ordered {
			lines = append(lines, fmt.Sprintf("%s  %d%%", d.Name, d.Battery))
		}
		tooltip = strings.Join(lines, "\n")
	}

	readings := []core.Reading{
		{
			ID: "battery", Label: "电量", Value: float64(lead.Battery),
			Unit: core.UnitPercent, Severity: sev, Tooltip: tooltip,
		},
		{ID: "link", Label: "连接", Text: linkText, Severity: core.SeverityOK},
	}
	if len(ordered) > 1 {
		readings = append(readings, core.Reading{
			ID: "count", Label: "", Text: fmt.Sprintf("共 %d 台", len(ordered)),
			Severity: core.SeverityNone,
		})
	}
	peripherals := make([]core.Peripheral, 0, len(ordered))
	for _, d := range ordered {
		peripherals = append(peripherals, core.Peripheral{
			Name:    d.Name,
			Battery: d.Battery,
			Link:    "蓝牙",
		})
	}
	return core.Snapshot{
		At:          at,
		Status:      core.StatusOK,
		Title:       lead.Name,
		Subtitle:    fmt.Sprintf("%s · %d%%", lead.Name, lead.Battery),
		Primary:     "battery",
		Readings:    readings,
		Peripherals: peripherals,
	}
}

// dedupeAndSort collapses duplicate PnP interfaces that belong to the same
// physical Bluetooth device (same ContainerId or normalized name) and orders
// lowest battery first.
func dedupeAndSort(devices []Device) []Device {
	byKey := make(map[string]Device, len(devices))
	for _, d := range devices {
		name := cleanDeviceName(d.Name)
		if name == "" {
			name = "蓝牙设备"
		}
		bat := d.Battery
		if bat < 0 {
			bat = 0
		} else if bat > 100 {
			bat = 100
		}
		key := strings.ToLower(strings.TrimSpace(d.ID))
		if key == "" {
			key = strings.ToLower(name)
		}
		cur := Device{ID: key, Name: name, Battery: bat}
		if prev, exists := byKey[key]; !exists || len(cur.Name) < len(prev.Name) {
			byKey[key] = cur
		}
	}
	out := make([]Device, 0, len(byKey))
	for _, d := range byKey {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Battery != out[j].Battery {
			return out[i].Battery < out[j].Battery
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// cleanDeviceName strips Windows Bluetooth profile suffixes so a headset reads
// "AirPods Pro" instead of "AirPods Pro Hands-Free AG".
func cleanDeviceName(raw string) string {
	name := strings.TrimSpace(raw)
	for _, suffix := range []string{
		" Hands-Free AG Audio",
		" Hands-Free AG",
		" Hands-Free",
		" Avrcp Transport",
		" Stereo",
	} {
		if len(name) > len(suffix) && strings.HasSuffix(strings.ToLower(name), strings.ToLower(suffix)) {
			name = strings.TrimSpace(name[:len(name)-len(suffix)])
		}
	}
	return name
}

func batterySeverity(level int) core.Severity {
	switch {
	case level <= 10:
		return core.SeverityCritical
	case level <= 30:
		return core.SeverityWarn
	default:
		return core.SeverityOK
	}
}
