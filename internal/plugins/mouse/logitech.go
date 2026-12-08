package mouse

import (
	"math"
	"time"

	"seeall/internal/hid"
)

// Logitech HID++ 2.0 wireless battery support (Unifying, Bolt, Lightspeed).
//
// Logitech receivers expose vendor HID collections on UsagePage 0xFF00:
//   - Usage 0x0001: HID++ 1.0/2.0 short reports (Report ID 0x10, 7 bytes)
//   - Usage 0x0002: HID++ 2.0 long reports  (Report ID 0x11, 20 bytes)
//
// Battery queries use IRoot (feature index 0x00, function 0x00 GetFeature) to
// discover one of three standard HID++ 2.0 battery features:
//   - 0x1004 Unified Battery (G Pro X Superlight, MX Master 3S, Bolt/Lightspeed)
//   - 0x1000 Battery Status  (MX Master 2S, G502, Unifying)
//   - 0x1001 Battery Voltage (older Lightspeed / gaming mice)
const (
	logitechVendorID uint16 = 0x046D

	hidppShortID byte = 0x10
	hidppLongID  byte = 0x11
	hidppErrorID byte = 0x8F
	hidppSWID    byte = 0x0A // arbitrary software tag 1..15 to match our replies

	featUnifiedBattery uint16 = 0x1004
	featBatteryStatus  uint16 = 0x1000
	featBatteryVoltage uint16 = 0x1001
	featAdjustableDPI  uint16 = 0x2201
)

// IsLogitechHIDPP reports whether a HID collection is a Logitech HID++ vendor
// channel capable of answering HID++ 2.0 battery requests.
func IsLogitechHIDPP(i hid.Interface) bool {
	if i.VendorID != logitechVendorID || i.UsagePage != 0xFF00 {
		return false
	}
	return i.Usage == 0x0001 || i.Usage == 0x0002
}

// hidppUsesLong reports whether the HID++ collection speaks 20-byte long reports.
func hidppUsesLong(i hid.Interface) bool {
	return i.Usage == 0x0002 || i.OutputReportByteLength >= 20
}

// hidppGetFeatureReq builds an IRoot.GetFeature(featureID) request frame.
func hidppGetFeatureReq(devIdx, swID byte, featureID uint16, long bool) []byte {
	n := 7
	id := hidppShortID
	if long {
		n = 20
		id = hidppLongID
	}
	buf := make([]byte, n)
	buf[0] = id
	buf[1] = devIdx
	buf[2] = 0x00          // IRoot feature index
	buf[3] = swID & 0x0F   // function 0 (GetFeature) | swID
	buf[4] = byte(featureID >> 8)
	buf[5] = byte(featureID)
	return buf
}

// hidppBatteryReq builds a feature-specific battery status query frame.
func hidppBatteryReq(devIdx, featIdx byte, featureID uint16, swID byte, long bool) []byte {
	n := 7
	id := hidppShortID
	if long {
		n = 20
		id = hidppLongID
	}
	var funcID byte
	if featureID == featUnifiedBattery {
		funcID = 0x01 // UnifiedBattery.get_status() is function 1
	} else {
		funcID = 0x00 // BatteryStatus / BatteryVoltage get_status() is function 0
	}
	buf := make([]byte, n)
	buf[0] = id
	buf[1] = devIdx
	buf[2] = featIdx
	buf[3] = (funcID << 4) | (swID & 0x0F)
	return buf
}

// hidppDPIReq builds an AdjustableDPI.getSensorDpi(sensorIdx=0) query frame.
func hidppDPIReq(devIdx, featIdx, swID byte, long bool) []byte {
	n := 7
	id := hidppShortID
	if long {
		n = 20
		id = hidppLongID
	}
	buf := make([]byte, n)
	buf[0] = id
	buf[1] = devIdx
	buf[2] = featIdx
	buf[3] = (0x01 << 4) | (swID & 0x0F) // function 1: getSensorDpi
	buf[4] = 0x00                        // sensorIdx 0
	return buf
}

// parseHIDPPDPI parses an AdjustableDPI.getSensorDpi response:
// p0 = sensorIdx, p1..p2 = current DPI (big-endian u16).
func parseHIDPPDPI(report []byte, expectDev, expectFeatIdx byte) (int, bool) {
	if len(report) < 7 {
		return 0, false
	}
	if report[0] != hidppShortID && report[0] != hidppLongID {
		return 0, false
	}
	if report[1] != expectDev || report[2] != expectFeatIdx || report[2] == 0 || report[2] == hidppErrorID {
		return 0, false
	}
	dpi := int(report[5])<<8 | int(report[6])
	if dpi < 100 || dpi > 50000 {
		return 0, false
	}
	return dpi, true
}

// parseHIDPPFeatureReply parses an IRoot.GetFeature response and returns the
// discovered feature index (>0) when supported by the device.
func parseHIDPPFeatureReply(report []byte, expectDev, expectSW byte) (byte, bool) {
	if len(report) < 7 {
		return 0, false
	}
	if report[0] != hidppShortID && report[0] != hidppLongID {
		return 0, false
	}
	if report[1] != expectDev || report[2] == hidppErrorID || report[2] != 0x00 {
		return 0, false
	}
	if (report[3] & 0x0F) != (expectSW & 0x0F) {
		return 0, false
	}
	featIdx := report[4]
	if featIdx == 0 {
		return 0, false
	}
	return featIdx, true
}

// parseHIDPPBattery parses a HID++ 2.0 battery status reply or unsolicited
// battery broadcast event for UnifiedBattery (0x1004), BatteryStatus (0x1000),
// or BatteryVoltage (0x1001).
func parseHIDPPBattery(report []byte, featureID uint16, expectDev, expectFeatIdx byte) (Frame, bool) {
	if len(report) < 7 {
		return Frame{}, false
	}
	if report[0] != hidppShortID && report[0] != hidppLongID {
		return Frame{}, false
	}
	if report[1] != expectDev || report[2] != expectFeatIdx || report[2] == 0 {
		return Frame{}, false
	}
	if report[2] == hidppErrorID {
		return Frame{}, false
	}

	switch featureID {
	case featUnifiedBattery:
		// p0 = state_of_charge (0..100), p1 = level bitmap, p2 = charging_status
		// (0=discharging, 1=recharging, 2=charging_in_final_stage, 3=charging_complete)
		level := int(report[4])
		if level == 0 && report[5] != 0 {
			level = unifiedLevelFallback(report[5])
		}
		if level < 0 || level > 100 {
			return Frame{}, false
		}
		link := byte(0x01)
		if report[6] >= 1 && report[6] <= 3 {
			link = 0x02
		}
		return Frame{
			Battery:   level,
			DeviceTag: expectDev,
			Link:      link,
			Raw:       append([]byte(nil), report...),
		}, true

	case featBatteryStatus:
		// p0 = discharge_level (0..100), p1 = next_level, p2 = status
		// (0=discharging, 1=recharging, 2=almost_full, 3=full, 4=slow_recharge)
		level := int(report[4])
		if level < 0 || level > 100 {
			return Frame{}, false
		}
		link := byte(0x01)
		if report[6] >= 1 && report[6] <= 4 {
			link = 0x02
		}
		return Frame{
			Battery:   level,
			DeviceTag: expectDev,
			Link:      link,
			Raw:       append([]byte(nil), report...),
		}, true

	case featBatteryVoltage:
		// p0..p1 = voltage in mV (big-endian), p2 bit7 = external power / charging
		mv := int(report[4])<<8 | int(report[5])
		if mv < 3000 || mv > 4500 {
			return Frame{}, false
		}
		level := voltageToPercent(mv)
		link := byte(0x01)
		if report[6]&0x80 != 0 {
			link = 0x02
		}
		return Frame{
			Battery:   level,
			DeviceTag: expectDev,
			Link:      link,
			Raw:       append([]byte(nil), report...),
		}, true
	}
	return Frame{}, false
}

// unifiedLevelFallback maps the HID++ 0x1004 battery_level bitmap when a
// device does not report an exact state-of-charge percentage.
func unifiedLevelFallback(bitmap byte) int {
	switch {
	case bitmap&0x08 != 0:
		return 100
	case bitmap&0x04 != 0:
		return 50
	case bitmap&0x02 != 0:
		return 20
	case bitmap&0x01 != 0:
		return 5
	default:
		return -1
	}
}

// voltageToPercent converts a single-cell Li-ion battery voltage (mV) to an
// approximate 0..100 charge percentage.
func voltageToPercent(mv int) int {
	// Typical 3.50V (empty) .. 4.18V (full) discharge curve for wireless mice.
	const minMV, maxMV = 3500.0, 4180.0
	pct := 100.0 * (float64(mv) - minMV) / (maxMV - minMV)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return int(math.Round(pct))
}

// selectMouseCollections keeps Rapoo/CompX collections and deduplicates
// Logitech HID++ (preferring Usage 0x0002 long reports) and Razer feature
// collections per device to avoid spawning competing pollers on one dongle.
func selectMouseCollections(intfs []hid.Interface) []hid.Interface {
	type devKey struct {
		vid, pid uint16
		product  string
	}
	bestLogi := map[devKey]int{}
	seenRazer := map[devKey]bool{}
	out := make([]hid.Interface, 0, len(intfs))
	for _, intf := range intfs {
		if IsLogitechHIDPP(intf) {
			k := devKey{vid: intf.VendorID, pid: intf.ProductID, product: intf.Product}
			if prevIdx, exists := bestLogi[k]; exists {
				if intf.Usage == 0x0002 && out[prevIdx].Usage != 0x0002 {
					out[prevIdx] = intf
				}
				continue
			}
			bestLogi[k] = len(out)
			out = append(out, intf)
			continue
		}
		if IsRazerBattery(intf) {
			k := devKey{vid: intf.VendorID, pid: intf.ProductID, product: intf.Product}
			if seenRazer[k] {
				continue
			}
			seenRazer[k] = true
			out = append(out, intf)
			continue
		}
		out = append(out, intf)
	}
	return out
}

type logitechSlot struct {
	devIdx     byte
	featureID  uint16
	featIdx    byte
	dpiFeatIdx byte
	dpiChecked bool
	valid      bool
}

// readLogitech polls a Logitech HID++ 2.0 collection for battery readings.
// Unlike Rapoo receivers (which passively broadcast state frames), Logitech
// receivers answer explicit HID++ 2.0 feature requests over the vendor channel.
func (in *instance) readLogitech(reader *hid.Reader, intf hid.Interface, name string) {
	defer in.wg.Done()
	long := hidppUsesLong(intf)
	var cached logitechSlot

	queryDPI := func(slot *logitechSlot) int {
		if !slot.dpiChecked {
			slot.dpiChecked = true
			req := hidppGetFeatureReq(slot.devIdx, hidppSWID, featAdjustableDPI, long)
			if err := hid.SendOutputReport(intf, req); err == nil {
				if idx, ok, err := readHIDPPFeature(reader, slot.devIdx, hidppSWID, 120*time.Millisecond); err == nil && ok {
					slot.dpiFeatIdx = idx
				}
			}
		}
		if slot.dpiFeatIdx == 0 {
			return 0
		}
		dreq := hidppDPIReq(slot.devIdx, slot.dpiFeatIdx, hidppSWID, long)
		if err := hid.SendOutputReport(intf, dreq); err != nil {
			return 0
		}
		dpi, ok, err := readHIDPPDPI(reader, slot.devIdx, slot.dpiFeatIdx, 150*time.Millisecond)
		if err != nil || !ok {
			return 0
		}
		return dpi
	}

	querySlot := func(slot *logitechSlot) (Frame, bool, error) {
		breq := hidppBatteryReq(slot.devIdx, slot.featIdx, slot.featureID, hidppSWID, long)
		if err := hid.SendOutputReport(intf, breq); err != nil {
			return Frame{}, false, err
		}
		f, ok, err := readHIDPPBattery(reader, slot.featureID, slot.devIdx, slot.featIdx, 200*time.Millisecond)
		if err != nil || !ok {
			return f, ok, err
		}
		if dpi := queryDPI(slot); dpi > 0 {
			f.DPI = dpi
		}
		return f, true, nil
	}

	probe := func(quit <-chan struct{}) (Frame, bool, error) {
		if cached.valid {
			f, ok, err := querySlot(&cached)
			if err != nil {
				return Frame{}, false, err
			}
			if ok {
				return f, true, nil
			}
			cached.valid = false
		}
		// Try direct/Bluetooth device index 0xFF first, then receiver slots 1..6.
		for _, devIdx := range []byte{0xFF, 1, 2, 3, 4, 5, 6} {
			for _, fid := range []uint16{featUnifiedBattery, featBatteryStatus, featBatteryVoltage} {
				select {
				case <-quit:
					return Frame{}, false, nil
				default:
				}
				req := hidppGetFeatureReq(devIdx, hidppSWID, fid, long)
				if err := hid.SendOutputReport(intf, req); err != nil {
					return Frame{}, false, err
				}
				featIdx, ok, err := readHIDPPFeature(reader, devIdx, hidppSWID, 120*time.Millisecond)
				if err != nil {
					return Frame{}, false, err
				}
				if !ok {
					continue
				}
				slot := logitechSlot{devIdx: devIdx, featureID: fid, featIdx: featIdx, valid: true}
				f, ok, err := querySlot(&slot)
				if err != nil {
					return Frame{}, false, err
				}
				if ok {
					cached = slot
					return f, true, nil
				}
			}
		}
		return Frame{}, false, nil
	}

	publishFrame := func(frame Frame) {
		in.mu.Lock()
		in.frame = frame
		in.hasFrame = true
		in.lastAt = time.Now()
		// Logitech receivers are polled every 30s, so allow two missed cycles
		// before marking the mouse disconnected.
		in.staleAfter = 75 * time.Second
		in.problem = ""
		if name != "" {
			in.device = name
		}
		in.mu.Unlock()
		in.publish()
	}

	in.mu.Lock()
	quit := in.quit
	in.mu.Unlock()
	if quit == nil {
		return
	}

	if f, ok, err := probe(quit); err != nil {
		in.dropReader(reader)
		return
	} else if ok {
		publishFrame(f)
	}

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-quit:
			return
		case <-ticker.C:
			f, ok, err := probe(quit)
			if err != nil {
				in.dropReader(reader)
				return
			}
			if ok {
				publishFrame(f)
			} else {
				// Republish so stale detection marks the mouse offline after
				// consecutive missed polls while asleep or out of range.
				in.mu.Lock()
				had := in.hasFrame
				in.mu.Unlock()
				if had {
					in.publish()
				}
			}
		}
	}
}

func readHIDPPDPI(reader *hid.Reader, devIdx, featIdx byte, timeout time.Duration) (int, bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return 0, false, nil
		}
		rep, err := reader.Read(rem)
		if err != nil {
			return 0, false, err
		}
		if rep == nil {
			return 0, false, nil
		}
		if dpi, ok := parseHIDPPDPI(rep, devIdx, featIdx); ok {
			return dpi, true, nil
		}
		if len(rep) >= 4 && (rep[0] == hidppShortID || rep[0] == hidppLongID) && rep[1] == devIdx && rep[2] == hidppErrorID {
			return 0, false, nil
		}
	}
}

func readHIDPPFeature(reader *hid.Reader, devIdx, swID byte, timeout time.Duration) (byte, bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return 0, false, nil
		}
		rep, err := reader.Read(rem)
		if err != nil {
			return 0, false, err
		}
		if rep == nil {
			return 0, false, nil
		}
		if idx, ok := parseHIDPPFeatureReply(rep, devIdx, swID); ok {
			return idx, true, nil
		}
		// Stop waiting immediately if the receiver reports an error for this devIdx.
		if len(rep) >= 4 && (rep[0] == hidppShortID || rep[0] == hidppLongID) && rep[1] == devIdx && rep[2] == hidppErrorID {
			return 0, false, nil
		}
	}
}

func readHIDPPBattery(reader *hid.Reader, fid uint16, devIdx, featIdx byte, timeout time.Duration) (Frame, bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return Frame{}, false, nil
		}
		rep, err := reader.Read(rem)
		if err != nil {
			return Frame{}, false, err
		}
		if rep == nil {
			return Frame{}, false, nil
		}
		if f, ok := parseHIDPPBattery(rep, fid, devIdx, featIdx); ok {
			return f, true, nil
		}
		if len(rep) >= 4 && (rep[0] == hidppShortID || rep[0] == hidppLongID) && rep[1] == devIdx && rep[2] == hidppErrorID {
			return Frame{}, false, nil
		}
	}
}
