package mouse

import (
	"math"
	"time"

	"seeall/internal/hid"
)

// Additional verified wireless mouse HID battery protocols:
//   1. Razer Wireless Mice (VID 0x1532): 90-byte HID Feature Report (class 0x07,
//      cmd 0x80 battery level 0..255, cmd 0x84 charging state, XOR CRC at byte 88).
//   2. CompX / Nordic 2.4G OEM Family (VID 0x3554 — VGN / VXE / ATK / Scyrox):
//      UsagePage 0xFF02 / Usage 0x0002, 17-byte Report ID 0x08 cmd 0x04 with
//      additive checksum (sum of all 17 bytes == 0x55 mod 256).

const (
	razerVendorID       uint16 = 0x1532
	compxVendorID       uint16 = 0x3554
	steelSeriesVendorID uint16 = 0x1038

	razerReportLen = 90
	razerCmdClass  = 0x07
	razerCmdBat    = 0x80
	razerCmdCharge = 0x84

	compxReportID  = 0x08
	compxCmdBat    = 0x04
	compxReportLen = 17
	compxCheckSum  = 0x55

	steelSeriesCmdBat    = 0x92
	steelSeriesReportLen = 65
)

// IsRazerBattery reports whether a HID collection exposes the 90-byte Razer
// vendor feature report channel used for wireless battery queries.
func IsRazerBattery(i hid.Interface) bool {
	return i.VendorID == razerVendorID && i.FeatureReportByteLength >= razerReportLen
}

// IsCompXBattery reports whether a HID collection matches the CompX/Nordic
// 2.4G vendor battery channel (VGN / VXE / ATK / Scyrox).
func IsCompXBattery(i hid.Interface) bool {
	return i.VendorID == compxVendorID && i.UsagePage == 0xFF02 && i.Usage == 0x0002
}

// IsSteelSeriesBattery reports whether a HID collection matches SteelSeries
// 2.4G wireless mice (Aerox / Prime / Rival) vendor control channel.
func IsSteelSeriesBattery(i hid.Interface) bool {
	return i.VendorID == steelSeriesVendorID &&
		(i.UsagePage == 0xFFC0 || i.UsagePage == 0xFF00) &&
		i.OutputReportByteLength >= 64
}

// razerCRC computes Razer's XOR checksum over payload bytes 2..87 inclusive.
func razerCRC(payload []byte) byte {
	var crc byte
	for i := 2; i < 88 && i < len(payload); i++ {
		crc ^= payload[i]
	}
	return crc
}

// razerBatteryReq constructs a 91-byte HID Feature Report (Report ID 0x00 +
// 90-byte Razer command payload) for cmdID (0x80 battery / 0x84 charging).
func razerBatteryReq(txID, cmdID byte) []byte {
	buf := make([]byte, razerReportLen+1)
	buf[0] = 0x00 // HID report ID
	p := buf[1:]
	p[0] = 0x00          // status: new command
	p[1] = txID          // transaction ID (0x1F / 0x3F / 0x9F)
	p[5] = 0x02          // data size
	p[6] = razerCmdClass // power management class 0x07
	p[7] = cmdID         // 0x80 get battery / 0x84 get charging
	p[88] = razerCRC(p)
	return buf
}

// parseRazerReply validates a 90- or 91-byte Razer feature report response and
// returns arg[1] (payload byte 9) when status is success (0x02) and CRC matches.
func parseRazerReply(resp []byte, wantCmd byte) (byte, bool) {
	var p []byte
	switch {
	case len(resp) >= razerReportLen+1 && resp[0] == 0x00:
		p = resp[1 : razerReportLen+1]
	case len(resp) >= razerReportLen:
		p = resp[:razerReportLen]
	default:
		return 0, false
	}
	if p[0] != 0x02 || p[6] != razerCmdClass || p[7] != wantCmd {
		return 0, false
	}
	if p[88] != razerCRC(p) {
		return 0, false
	}
	return p[9], true
}

func razerRawToPercent(raw byte) int {
	pct := int(math.Round(float64(raw) * 100.0 / 255.0))
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// compxBatteryReq builds the 17-byte CompX battery query report:
// 08 04 00 ... 00 49 (sum of all 17 bytes == 0x55 mod 256).
func compxBatteryReq() []byte {
	buf := make([]byte, compxReportLen)
	buf[0] = compxReportID
	buf[1] = compxCmdBat
	var sum byte
	for i := 0; i < compxReportLen-1; i++ {
		sum += buf[i]
	}
	buf[compxReportLen-1] = compxCheckSum - sum
	return buf
}

// parseCompXBattery parses a 17-byte CompX/Nordic battery response frame.
func parseCompXBattery(report []byte) (Frame, bool) {
	if len(report) < compxReportLen {
		return Frame{}, false
	}
	if report[0] != compxReportID || report[1] != compxCmdBat {
		return Frame{}, false
	}
	var sum byte
	for i := 0; i < compxReportLen; i++ {
		sum += report[i]
	}
	if sum != compxCheckSum {
		return Frame{}, false
	}
	level := int(report[6])
	if level == 0 {
		mv := int(report[8]) | int(report[9])<<8
		if mv >= 3000 && mv <= 4500 {
			level = voltageToPercent(mv)
		}
	}
	if level < 0 || level > 100 {
		return Frame{}, false
	}
	link := byte(0x01)
	charging := false
	if report[7] == 0x01 {
		link = 0x02
		charging = true
	}
	return Frame{
		Battery:  level,
		Link:     link,
		Charging: charging,
		Raw:      append([]byte(nil), report[:compxReportLen]...),
	}, true
}

// steelSeriesBatteryReq builds the 65-byte Output Report (Report ID 0x00 +
// command 0x92) used by SteelSeries Aerox/Prime/Rival 2.4G receivers.
func steelSeriesBatteryReq() []byte {
	buf := make([]byte, steelSeriesReportLen)
	buf[0] = 0x00
	buf[1] = steelSeriesCmdBat
	return buf
}

// parseSteelSeriesBattery parses a SteelSeries 0x92 battery response frame.
// Response layout: [0x00 (optional report ID)], 0x92, rawLevel (1..100 or
// bit7=charging + low7=level). Values outside 1..100 are ignored.
func parseSteelSeriesBattery(report []byte) (Frame, bool) {
	p := report
	if len(p) >= 3 && p[0] == 0x00 && p[1] == steelSeriesCmdBat {
		p = p[1:]
	}
	if len(p) < 2 || p[0] != steelSeriesCmdBat {
		return Frame{}, false
	}
	raw := p[1]
	charging := (raw & 0x80) != 0
	level := int(raw & 0x7F)
	if level == 0 || level > 100 {
		return Frame{}, false
	}
	link := byte(0x01)
	if charging {
		link = 0x02
	}
	return Frame{
		Battery:  level,
		Link:     link,
		Charging: charging,
	}, true
}

func (in *instance) readSteelSeries(reader *hid.Reader, intf hid.Interface, name string) {
	defer in.wg.Done()

	pollOnce := func() (Frame, bool, error) {
		if err := hid.SendOutputReport(intf, steelSeriesBatteryReq()); err != nil {
			return Frame{}, false, err
		}
		deadline := time.Now().Add(250 * time.Millisecond)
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
			if f, ok := parseSteelSeriesBattery(rep); ok {
				return f, true, nil
			}
		}
	}

	publishFrame := func(frame Frame) {
		in.mu.Lock()
		in.frame = frame
		in.hasFrame = true
		in.lastAt = time.Now()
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

	if f, ok, err := pollOnce(); err != nil {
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
			f, ok, err := pollOnce()
			if err != nil {
				in.dropReader(reader)
				return
			}
			if ok {
				publishFrame(f)
			} else {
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

func (in *instance) readCompX(reader *hid.Reader, intf hid.Interface, name string) {
	defer in.wg.Done()

	pollOnce := func() (Frame, bool, error) {
		if err := hid.SendOutputReport(intf, compxBatteryReq()); err != nil {
			return Frame{}, false, err
		}
		deadline := time.Now().Add(250 * time.Millisecond)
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
			if f, ok := parseCompXBattery(rep); ok {
				return f, true, nil
			}
		}
	}

	publishFrame := func(frame Frame) {
		in.mu.Lock()
		in.frame = frame
		in.hasFrame = true
		in.lastAt = time.Now()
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

	if f, ok, err := pollOnce(); err != nil {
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
			f, ok, err := pollOnce()
			if err != nil {
				in.dropReader(reader)
				return
			}
			if ok {
				publishFrame(f)
			} else {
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

func (in *instance) readRazer(intf hid.Interface, name string) {
	defer in.wg.Done()
	defer in.dropFeaturePath(intf.Path)

	var cachedTx byte
	queryCmd := func(txID, cmdID byte) (byte, bool, error) {
		if err := hid.SendFeatureReport(intf, razerBatteryReq(txID, cmdID)); err != nil {
			return 0, false, err
		}
		time.Sleep(60 * time.Millisecond)
		resp, err := hid.GetFeatureReport(intf, 0x00, razerReportLen+1)
		if err != nil {
			return 0, false, err
		}
		v, ok := parseRazerReply(resp, cmdID)
		return v, ok, nil
	}

	pollOnce := func(quit <-chan struct{}) (Frame, bool, error) {
		txList := []byte{0x1F, 0x3F, 0x9F}
		if cachedTx != 0 {
			txList = []byte{cachedTx, 0x1F, 0x3F, 0x9F}
		}
		for _, tx := range txList {
			select {
			case <-quit:
				return Frame{}, false, nil
			default:
			}
			rawBat, ok, err := queryCmd(tx, razerCmdBat)
			if err != nil {
				return Frame{}, false, err
			}
			if !ok {
				continue
			}
			cachedTx = tx
			link := byte(0x01)
			charging := false
			if chg, okChg, errChg := queryCmd(tx, razerCmdCharge); errChg == nil && okChg && chg == 1 {
				link = 0x02
				charging = true
			}
			return Frame{
				Battery:  razerRawToPercent(rawBat),
				Link:     link,
				Charging: charging,
			}, true, nil
		}
		return Frame{}, false, nil
	}

	publishFrame := func(frame Frame) {
		in.mu.Lock()
		in.frame = frame
		in.hasFrame = true
		in.lastAt = time.Now()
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

	if f, ok, err := pollOnce(quit); err != nil {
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
			f, ok, err := pollOnce(quit)
			if err != nil {
				return
			}
			if ok {
				publishFrame(f)
			} else {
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
