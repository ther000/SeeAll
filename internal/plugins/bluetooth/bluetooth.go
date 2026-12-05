// Package bluetooth watches connected Bluetooth devices (headphones, mice,
// keyboards, controllers) that report standard battery levels through Windows
// PnP device properties — no vendor drivers and no cgo.
package bluetooth

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

// pollInterval is how often Bluetooth battery levels are queried. Battery
// percentages change slowly, so 10 seconds keeps background cost negligible.
const pollInterval = 10 * time.Second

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
	return &instance{env: env, scan: scanDevices}
}

type instance struct {
	env     *plugin.Env
	scan    func() ([]Device, error)
	started bool
	quit    chan struct{}
	lastErr string
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	if in.started {
		return
	}
	in.started = true
	in.quit = make(chan struct{})
	in.Poll()
	go func(quit <-chan struct{}) {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
				in.Poll()
			}
		}
	}(in.quit)
}

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	if !in.started {
		return
	}
	in.started = false
	close(in.quit)
	in.quit = nil
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	devices, err := in.scan()
	if err != nil {
		if in.lastErr != err.Error() {
			in.lastErr = err.Error()
			in.env.Logf("bluetooth: 读取蓝牙电量失败：%v", err)
		}
		return
	}
	in.lastErr = ""
	in.env.Publish(snapshotFor(devices, time.Now()))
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
