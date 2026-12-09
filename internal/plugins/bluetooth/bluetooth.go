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
	visiblePollInterval    = 15 * time.Second
	hiddenActiveInterval   = 30 * time.Second
	hiddenIdlePollInterval = 60 * time.Second
	tlspRefreshInterval    = 30 * time.Second
	tlspCacheMaxAge        = 3 * time.Minute
)

// Device is one connected Bluetooth device reporting a battery percentage.
type Device struct {
	ID      string
	Name    string
	Battery int
	Kind    string // "headphones" for Bluetooth headsets/earbuds, "" otherwise
	Address uint64 // 48-bit Bluetooth MAC address when known from PnP
	HasTlsp bool   // true when the device exposes OPPO/OnePlus/realme Tlsp UUID
	Split   SplitBattery
}

// pnpNode is one raw Bluetooth PnP node enumerated from the OS stack before
// container-level connection correlation and deduplication.
type pnpNode struct {
	InstanceID     string
	ContainerID    string
	Name           string
	Battery        int
	HasBattery     bool
	Connected      bool
	ConnectedKnown bool
}

// resolveNodes correlates Bluetooth PnP nodes by ContainerID so Classic
// Bluetooth headsets (HFP) work reliably on Windows: Windows attaches
// DEVPKEY_Bluetooth_Battery to the HFP Hands-Free AG child node (whose own
// DEVPKEY_Device_IsConnected is often false) while marking the sibling primary
// BTHENUM\DEV_* node in the same ContainerID as connected.
func resolveNodes(nodes []pnpNode) []Device {
	connectedByContainer := make(map[string]bool)
	connKnownByContainer := make(map[string]bool)
	primaryNameByContainer := make(map[string]string)
	headsetByContainer := make(map[string]bool)
	addrByContainer := make(map[string]uint64)
	tlspByContainer := make(map[string]bool)

	for _, n := range nodes {
		cid := strings.ToLower(strings.TrimSpace(n.ContainerID))
		if cid == "" {
			continue
		}
		if n.ConnectedKnown {
			connKnownByContainer[cid] = true
			if n.Connected {
				connectedByContainer[cid] = true
			}
		}
		if isPrimaryBluetoothNode(n.InstanceID) {
			if name := cleanDeviceName(n.Name); name != "" {
				primaryNameByContainer[cid] = name
			}
			if addr, ok := parseBluetoothAddrFromInstance(n.InstanceID); ok {
				addrByContainer[cid] = addr
			}
		}
		if isHeadsetNode(n.InstanceID, n.Name) {
			headsetByContainer[cid] = true
		}
		if isTlspNode(n.InstanceID) {
			tlspByContainer[cid] = true
		}
	}

	var out []Device
	for _, n := range nodes {
		if !n.HasBattery {
			continue
		}
		cid := strings.ToLower(strings.TrimSpace(n.ContainerID))
		if !isNodeConnected(n, cid, connectedByContainer, connKnownByContainer) {
			continue
		}
		name := cleanDeviceName(n.Name)
		if cid != "" {
			if primary := primaryNameByContainer[cid]; primary != "" {
				name = primary
			}
		}
		kind := ""
		if isHeadsetNode(n.InstanceID, n.Name) || (cid != "" && headsetByContainer[cid]) {
			kind = "headphones"
		}
		out = append(out, Device{
			ID:      cid,
			Name:    name,
			Battery: n.Battery,
			Kind:    kind,
			Address: addrByContainer[cid],
			HasTlsp: tlspByContainer[cid],
		})
	}
	return out
}

func isNodeConnected(n pnpNode, cid string, connectedByContainer, connKnownByContainer map[string]bool) bool {
	if n.ConnectedKnown && n.Connected {
		return true
	}
	if cid != "" {
		if connectedByContainer[cid] {
			return true
		}
		if connKnownByContainer[cid] {
			return false
		}
	}
	if n.ConnectedKnown {
		return n.Connected
	}
	return true
}

func isPrimaryBluetoothNode(instanceID string) bool {
	upper := strings.ToUpper(strings.TrimSpace(instanceID))
	return strings.HasPrefix(upper, `BTHENUM\DEV_`) || strings.HasPrefix(upper, `BTHLE\DEV_`)
}

// isHeadsetNode detects Bluetooth headsets/earbuds from standard Bluetooth
// audio profile UUIDs (HFP 0x111E, A2DP Sink 0x110B, HSP 0x1108, BTHHFENUM)
// with a conservative name fallback for synthetic/cross-platform inputs.
func isHeadsetNode(instanceID, name string) bool {
	upper := strings.ToUpper(instanceID)
	for _, token := range []string{
		"BTHHFENUM\\",
		"{0000111E-", // Hands-Free Profile (HFP)
		"{0000110B-", // Audio Sink (A2DP)
		"{00001108-", // Headset Profile (HSP)
	} {
		if strings.Contains(upper, token) {
			return true
		}
	}
	return isHeadsetName(name)
}

func isHeadsetName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	for _, kw := range []string{
		"hands-free", "headset", "headphone", "earbud", "earphone",
		"airpods", "freebuds", "galaxy buds", "pixel buds", "enco", "buds",
		"耳机", "免提",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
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
	return &instance{
		env:       env,
		scan:      scanDevices,
		queryTlsp: queryOPOTlspBattery,
		tlspCache: make(map[uint64]tlspCacheEntry),
		visible:   true,
	}
}

type tlspCacheEntry struct {
	split    SplitBattery
	hasSplit bool
	at       time.Time
	fails    int
	lastErr  string
}

type instance struct {
	env       *plugin.Env
	scan      func() ([]Device, error)
	queryTlsp func(uint64) (SplitBattery, error)
	mu        sync.Mutex
	started   bool
	visible   bool
	hasActive bool
	published bool
	lastDevs  []Device
	tlspCache map[uint64]tlspCacheEntry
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
	in.poll(false, false, nil)
	go func() {
		// Brief defer before opening an RFCOMM socket so immediate Stop()
		// calls (e.g. reloads/tests) never dial hardware unnecessarily.
		select {
		case <-quit:
			return
		case <-time.After(150 * time.Millisecond):
		}
		in.poll(true, false, quit)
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
					in.poll(true, false, quit)
				}
				resetTimer(timer, in.currentInterval())
			case <-timer.C:
				in.poll(true, false, quit)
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
	in.poll(true, true, nil)
}

func (in *instance) poll(allowRFCOMM, forceRFCOMM bool, quit <-chan struct{}) {
	if quit != nil {
		select {
		case <-quit:
			return
		default:
		}
	}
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
	in.enrichTlsp(ordered, allowRFCOMM, forceRFCOMM)
	// Re-sort after Tlsp enrichment in case exact earbud levels reordered lowest first.
	ordered = dedupeAndSort(ordered)
	// Never publish from a background goroutine after Stop() has fired.
	if quit != nil {
		select {
		case <-quit:
			return
		default:
		}
	}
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

func (in *instance) enrichTlsp(devices []Device, allowRFCOMM, force bool) {
	if in.queryTlsp == nil {
		return
	}
	now := time.Now()
	in.mu.Lock()
	vis := in.visible
	if in.tlspCache == nil {
		in.tlspCache = make(map[uint64]tlspCacheEntry)
	}
	in.mu.Unlock()

	for i := range devices {
		d := &devices[i]
		if !d.HasTlsp || d.Address == 0 {
			continue
		}
		in.mu.Lock()
		cached := in.tlspCache[d.Address]
		in.mu.Unlock()

		needQuery := allowRFCOMM && (force || (vis && (!cached.hasSplit || now.Sub(cached.at) >= tlspRefreshInterval)))
		if needQuery {
			sb, err := in.queryTlsp(d.Address)
			if err == nil && sb.HasEarbuds() {
				cached = tlspCacheEntry{split: sb, hasSplit: true, at: now}
				in.mu.Lock()
				in.tlspCache[d.Address] = cached
				in.mu.Unlock()
			} else if err != nil {
				cached.fails++
				logErr := cached.lastErr != err.Error()
				cached.lastErr = err.Error()
				if cached.fails >= 3 {
					cached.hasSplit = false
				}
				in.mu.Lock()
				in.tlspCache[d.Address] = cached
				in.mu.Unlock()
				if logErr {
					in.env.Logf("bluetooth: Tlsp 左右耳查询失败（回退 HFP 单值）：%v", err)
				}
			}
		}

		if cached.hasSplit && now.Sub(cached.at) <= tlspCacheMaxAge {
			d.Split = cached.split
			if minPct, ok := cached.split.MinEarbud(); ok {
				d.Battery = minPct
			}
		}
	}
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
	if lead.Kind == "headphones" {
		linkText = "蓝牙耳机"
	}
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
		pLink := "蓝牙"
		if d.Kind == "headphones" {
			pLink = "蓝牙耳机"
		}
		peripherals = append(peripherals, core.Peripheral{
			Name:          d.Name,
			Battery:       d.Battery,
			Link:          pLink,
			Detail:        d.Split.DetailSummary(),
			Kind:          d.Kind,
			LeftBattery:   d.Split.Left,
			HasLeft:       d.Split.HasLeft,
			LeftCharging:  d.Split.LeftCharging,
			RightBattery:  d.Split.Right,
			HasRight:      d.Split.HasRight,
			RightCharging: d.Split.RightCharging,
			CaseBattery:   d.Split.Case,
			HasCase:       d.Split.HasCase,
			CaseCharging:  d.Split.CaseCharging,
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
		kind := d.Kind
		if kind == "" && isHeadsetName(d.Name) {
			kind = "headphones"
		}
		cur := Device{
			ID:      key,
			Name:    name,
			Battery: bat,
			Kind:    kind,
			Address: d.Address,
			HasTlsp: d.HasTlsp,
			Split:   d.Split,
		}
		if prev, exists := byKey[key]; !exists {
			byKey[key] = cur
		} else {
			merged := prev
			if len(cur.Name) < len(prev.Name) {
				merged.Name = cur.Name
			}
			if cur.Battery < prev.Battery {
				merged.Battery = cur.Battery
			}
			if merged.Kind == "" {
				merged.Kind = cur.Kind
			}
			if merged.Address == 0 {
				merged.Address = cur.Address
			}
			if cur.HasTlsp {
				merged.HasTlsp = true
			}
			if !merged.Split.HasEarbuds() && cur.Split.HasEarbuds() {
				merged.Split = cur.Split
			}
			byKey[key] = merged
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
		" Hands-Free HF Audio",
		" Hands-Free Audio",
		" Hands-Free AG",
		" Hands-Free HF",
		" Hands-Free",
		" Avrcp Transport",
		" Avrcp 传输",
		" Stereo",
		" 立体声",
		" 免提 AG 音频",
		" 免提音频",
		" 免提",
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
