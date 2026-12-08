// Package gamepad watches connected Xbox (XInput) and PlayStation
// DualSense/DualShock 4 (HID) wireless controllers and reports their battery
// levels. When no controller is connected, it stays offline and hidden
// (Manifest.HideWhenOffline).
package gamepad

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/hid"
	"seeall/internal/plugin"
)

const (
	sonyVendorID uint16 = 0x054C

	pidDS4V1       uint16 = 0x05C4
	pidDS4V2       uint16 = 0x09CC
	pidDualSense   uint16 = 0x0CE6
	pidDualSenseEd uint16 = 0x0DF2

	visibleActiveInterval = 10 * time.Second
	hiddenActiveInterval  = 30 * time.Second
	idleVisibleInterval   = 15 * time.Second
	idleHiddenInterval    = 45 * time.Second
)

type controller struct {
	Name     string
	Battery  int
	Link     string
	Charging bool
	Wired    bool
	Detail   string
}

// Manifest describes the gamepad battery plugin.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "gamepad",
		Name:            "手柄",
		Summary:         "Xbox / DualSense / DualShock 手柄电量",
		Kind:            plugin.KindDevice,
		Icon:            "bluetooth",
		DefaultInstance: "手柄",
		Combined:        true,
		HideWhenOffline: true,
	}
}

// Plugin is the gamepad battery monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return &instance{
		env:     env,
		visible: true,
		scan:    scanAllControllers,
	}
}

type instance struct {
	env  *plugin.Env
	scan func() []controller

	mu             sync.Mutex
	started        bool
	visible        bool
	active         bool
	publishedEmpty bool
	lastSig        string
	quit           chan struct{}
	wake           chan struct{}
	wg             sync.WaitGroup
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
	in.wg.Add(1)
	in.mu.Unlock()

	go func() {
		defer in.wg.Done()
		in.runOnce()
		timer := time.NewTimer(in.nextInterval())
		defer timer.Stop()
		for {
			select {
			case <-quit:
				return
			case <-wake:
				in.runOnce()
				resetTimer(timer, in.nextInterval())
			case <-timer.C:
				in.runOnce()
				resetTimer(timer, in.nextInterval())
			}
		}
	}()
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
	if quit != nil {
		close(quit)
	}
	in.wg.Wait()
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	in.mu.Lock()
	wake := in.wake
	in.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// SetVisible lowers scan cadence while the panel is hidden.
func (in *instance) SetVisible(visible bool) {
	in.mu.Lock()
	changed := in.visible != visible
	in.visible = visible
	wake := in.wake
	in.mu.Unlock()
	if changed && visible && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// OnResume refreshes connected controllers promptly after wake.
func (in *instance) OnResume() { in.Poll() }

func (in *instance) nextInterval() time.Duration {
	in.mu.Lock()
	vis, active := in.visible, in.active
	in.mu.Unlock()
	if !active {
		if vis {
			return idleVisibleInterval
		}
		return idleHiddenInterval
	}
	if vis {
		return visibleActiveInterval
	}
	return hiddenActiveInterval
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

func (in *instance) runOnce() {
	list := in.scan()
	if len(list) == 0 {
		in.mu.Lock()
		in.active = false
		already := in.publishedEmpty
		in.publishedEmpty = true
		in.lastSig = ""
		in.mu.Unlock()
		if !already {
			in.env.Publish(core.Snapshot{
				At:      time.Now(),
				Status:  core.StatusOffline,
				Primary: "battery",
			})
		}
		return
	}

	sig := controllersSignature(list)
	in.mu.Lock()
	in.active = true
	in.publishedEmpty = false
	same := sig == in.lastSig
	in.lastSig = sig
	in.mu.Unlock()
	if same {
		return
	}
	in.env.Publish(snapshotFor(list, time.Now()))
}

func controllersSignature(list []controller) string {
	var b strings.Builder
	for _, c := range list {
		fmt.Fprintf(&b, "%s:%d:%s:%t|", c.Name, c.Battery, c.Link, c.Charging)
	}
	return b.String()
}

func scanAllControllers() []controller {
	out := scanXInput()
	out = append(out, scanSonyHID()...)
	return out
}

// IsSonyGamepad reports whether a HID collection is a DualSense or DualShock 4.
func IsSonyGamepad(i hid.Interface) bool {
	if i.VendorID != sonyVendorID {
		return false
	}
	switch i.ProductID {
	case pidDS4V1, pidDS4V2, pidDualSense, pidDualSenseEd:
		return i.UsagePage == 0x0001 && i.Usage == 0x0005
	default:
		return false
	}
}

func scanSonyHID() []controller {
	intfs, err := hid.Enumerate(IsSonyGamepad)
	if err != nil || len(intfs) == 0 {
		return nil
	}
	var out []controller
	for _, intf := range intfs {
		reader, err := hid.OpenReader(intf)
		if err != nil {
			continue
		}
		rep, err := reader.Read(150 * time.Millisecond)
		reader.Close()
		if err != nil || len(rep) == 0 {
			continue
		}
		pct, charging, wired, ok := parseSonyGamepadReport(intf.ProductID, rep)
		if !ok {
			continue
		}
		name := strings.TrimSpace(intf.Product)
		if name == "" {
			if intf.ProductID == pidDualSense || intf.ProductID == pidDualSenseEd {
				name = "DualSense"
			} else {
				name = "DualShock 4"
			}
		}
		link := "无线"
		if charging {
			link = "充电中"
		} else if wired {
			link = "有线"
		}
		out = append(out, controller{
			Name:     name,
			Battery:  pct,
			Link:     link,
			Charging: charging,
			Wired:    wired,
		})
	}
	return out
}

// parseSonyGamepadReport extracts battery percentage (0..100), charging flag,
// and wired flag from DualSense / DualShock 4 HID input reports.
func parseSonyGamepadReport(pid uint16, report []byte) (pct int, charging, wired, ok bool) {
	if len(report) == 0 {
		return 0, false, false, false
	}
	switch pid {
	case pidDualSense, pidDualSenseEd:
		var raw byte
		switch {
		case report[0] == 0x01 && len(report) >= 54:
			raw = report[53]
			wired = true
		case report[0] == 0x31 && len(report) >= 55:
			raw = report[54]
		default:
			return 0, false, false, false
		}
		level := int(raw & 0x0F)
		state := (raw >> 4) & 0x0F
		switch state {
		case 0x01:
			charging = true
		case 0x02:
			return 100, false, wired, true
		}
		if level > 10 {
			level = 10
		}
		pct = level*10 + 5
		if pct > 100 {
			pct = 100
		}
		return pct, charging, wired, true

	case pidDS4V1, pidDS4V2:
		var raw byte
		switch {
		case report[0] == 0x01 && len(report) >= 31:
			raw = report[30]
			wired = true
		case report[0] == 0x11 && len(report) >= 33:
			raw = report[32]
		default:
			return 0, false, false, false
		}
		cable := (raw & 0x10) != 0
		level := int(raw & 0x0F)
		if cable {
			wired = true
			if level >= 10 {
				return 100, false, true, true
			}
			charging = true
		}
		if level > 10 {
			level = 10
		}
		pct = level * 10
		if !cable {
			pct += 5
		}
		if pct > 100 {
			pct = 100
		}
		return pct, charging, wired, true
	}
	return 0, false, false, false
}

// parseXInputBattery maps XInput BATTERY_TYPE / BATTERY_LEVEL bytes into a
// controller reading.
func parseXInputBattery(name string, batType, batLevel byte) (controller, bool) {
	switch batType {
	case 0x00: // BATTERY_TYPE_DISCONNECTED
		return controller{}, false
	case 0x01: // BATTERY_TYPE_WIRED
		return controller{Name: name, Battery: 100, Link: "有线", Wired: true}, true
	case 0x02, 0x03: // ALKALINE / NIMH
		pct := 60
		switch batLevel {
		case 0x00:
			pct = 5
		case 0x01:
			pct = 25
		case 0x02:
			pct = 60
		case 0x03:
			pct = 100
		}
		return controller{Name: name, Battery: pct, Link: "无线"}, true
	default:
		return controller{Name: name, Battery: 100, Link: "已连接"}, true
	}
}

func snapshotFor(list []controller, at time.Time) core.Snapshot {
	sorted := append([]controller(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Battery != sorted[j].Battery {
			return sorted[i].Battery < sorted[j].Battery
		}
		return sorted[i].Name < sorted[j].Name
	})

	lead := sorted[0]
	sev := batterySeverity(lead.Battery, lead.Charging)
	status := core.StatusOK
	if !lead.Charging && lead.Battery <= 15 {
		status = core.StatusError
	} else if !lead.Charging && lead.Battery <= 30 {
		status = core.StatusWarn
	}

	var tipLines []string
	peripherals := make([]core.Peripheral, 0, len(sorted))
	for _, c := range sorted {
		tipLines = append(tipLines, fmt.Sprintf("%s · %d%% (%s)", c.Name, c.Battery, c.Link))
		peripherals = append(peripherals, core.Peripheral{
			Name:    c.Name,
			Battery: c.Battery,
			Link:    c.Link,
			Detail:  c.Detail,
		})
	}

	title := lead.Name
	if len(sorted) > 1 {
		title = fmt.Sprintf("%s 等 %d 台", lead.Name, len(sorted))
	}

	return core.Snapshot{
		At:       at,
		Status:   status,
		Title:    title,
		Subtitle: fmt.Sprintf("%s · %d%%", lead.Link, lead.Battery),
		Primary:  "battery",
		Readings: []core.Reading{
			{
				ID:       "battery",
				Label:    "电量",
				Value:    float64(lead.Battery),
				Unit:     core.UnitPercent,
				Severity: sev,
				Tooltip:  strings.Join(tipLines, "\n"),
				At:       at,
			},
			{
				ID:       "link",
				Label:    "连接",
				Text:     lead.Link,
				Severity: sev,
				At:       at,
			},
		},
		Peripherals: peripherals,
	}
}

func batterySeverity(pct int, charging bool) core.Severity {
	if charging {
		return core.SeverityOK
	}
	switch {
	case pct <= 15:
		return core.SeverityCritical
	case pct <= 30:
		return core.SeverityWarn
	default:
		return core.SeverityOK
	}
}
