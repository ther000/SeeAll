package bluetooth

import (
	"fmt"
	"strconv"
	"strings"
)

// OPO v1 (HeyMelody / OPPO Enco / OnePlus Buds / realme Buds) Tlsp RFCOMM
// control channel UUID: 0000079A-D102-11E1-9B23-00025B00A5A5.
const tlspServiceUUIDToken = "{0000079A-D102-11E1-9B23-00025B00A5A5}"

var (
	opoHelloFrame        = []byte{0xAA, 0x07, 0x00, 0x00, 0x00, 0x01, 0x23, 0x00, 0x00, 0x12}
	opoBatteryQueryFrame = []byte{0xAA, 0x05, 0x00, 0x00, 0x06, 0x01, 0x01, 0x00, 0x00}
)

// SplitBattery holds per-component battery telemetry (left earbud, right
// earbud, charging case) reported by TWS headsets over proprietary channels.
type SplitBattery struct {
	Left          int
	HasLeft       bool
	LeftCharging  bool
	Right         int
	HasRight      bool
	RightCharging bool
	Case          int
	HasCase       bool
	CaseCharging  bool
}

// HasEarbuds reports whether at least one individual earbud level is known.
func (s SplitBattery) HasEarbuds() bool {
	return s.HasLeft || s.HasRight
}

// MinEarbud returns the lowest known earbud percentage for headline reporting.
func (s SplitBattery) MinEarbud() (int, bool) {
	switch {
	case s.HasLeft && s.HasRight:
		if s.Left <= s.Right {
			return s.Left, true
		}
		return s.Right, true
	case s.HasLeft:
		return s.Left, true
	case s.HasRight:
		return s.Right, true
	default:
		return 0, false
	}
}

// DetailSummary formats a concise Chinese breakdown such as "左 70% · 右 70%".
func (s SplitBattery) DetailSummary() string {
	var parts []string
	if s.HasLeft {
		t := fmt.Sprintf("左 %d%%", s.Left)
		if s.LeftCharging {
			t += " 充电"
		}
		parts = append(parts, t)
	}
	if s.HasRight {
		t := fmt.Sprintf("右 %d%%", s.Right)
		if s.RightCharging {
			t += " 充电"
		}
		parts = append(parts, t)
	}
	if s.HasCase {
		t := fmt.Sprintf("盒 %d%%", s.Case)
		if s.CaseCharging {
			t += " 充电"
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, " · ")
}

// parseOPOBatteryStream scans an RFCOMM byte stream for an OPO v1 battery
// response frame (SOF 0xAA, Category 0x06, Sub 0x81) and extracts left, right,
// and charging-case percentages + charging flags.
//
// Verified on real hardware (OPPO Enco Air2 Pro):
//
//	aa 0f 00 00 06 81 01 08 00 00 03 01 46 02 46 03 00
//	│  │        │  │  │  └─┬─┘ │  │  └──┬──┘└──┬──┘└──┬──┘
//	│  │        │  │  │    │   │  │     L     R     Case
//	│  │        │  │  │    │   │  └─ count = 3
//	│  │        │  │  │    │   └──── status = 0x00 (OK)
//	│  │        │  │  │    └──────── payload len LE = 8
//	│  │        │  │  └───────────── seq
//	│  │        │  └──────────────── sub = 0x81 (response)
//	│  │        └─────────────────── cat = 0x06 (battery)
//	│  └──────────────────────────── frame body len (total - 2)
//	└─────────────────────────────── SOF 0xAA
func parseOPOBatteryStream(buf []byte) (SplitBattery, bool) {
	for i := 0; i+11 <= len(buf); i++ {
		if buf[i] != 0xAA {
			continue
		}
		if buf[i+4] != 0x06 || buf[i+5] != 0x81 {
			continue
		}
		payloadLen := int(buf[i+7]) | int(buf[i+8])<<8
		if payloadLen < 2 || i+9+payloadLen > len(buf) {
			continue
		}
		payload := buf[i+9 : i+9+payloadLen]
		if payload[0] != 0x00 {
			continue
		}
		count := int(payload[1])
		if count <= 0 || 2+count*2 > len(payload) {
			continue
		}
		var sb SplitBattery
		for c := 0; c < count; c++ {
			comp := payload[2+c*2]
			raw := payload[2+c*2+1]
			charging := (raw & 0x80) != 0
			pct := int(raw & 0x7F)
			// 0x00 (not charging) or >100 (e.g. 0x7F / 0xFF) indicates an
			// absent or sleeping component such as a closed charging case.
			if pct > 100 || (pct == 0 && !charging) {
				continue
			}
			switch comp {
			case 0x01:
				sb.Left, sb.HasLeft, sb.LeftCharging = pct, true, charging
			case 0x02:
				sb.Right, sb.HasRight, sb.RightCharging = pct, true, charging
			case 0x03:
				sb.Case, sb.HasCase, sb.CaseCharging = pct, true, charging
			}
		}
		if sb.HasEarbuds() || sb.HasCase {
			return sb, true
		}
	}
	return SplitBattery{}, false
}

// isTlspNode reports whether a Windows Bluetooth PnP InstanceID exposes the
// OPPO/OnePlus/realme OPO v1 Tlsp control service UUID.
func isTlspNode(instanceID string) bool {
	return strings.Contains(strings.ToUpper(instanceID), tlspServiceUUIDToken)
}

// parseBluetoothAddrFromInstance extracts the 48-bit Bluetooth MAC address from
// a Windows PnP InstanceID such as:
//
//	BTHENUM\DEV_84D352864DA4\9&146CFE7E&0&BLUETOOTHDEVICE_84D352864DA4
func parseBluetoothAddrFromInstance(instanceID string) (uint64, bool) {
	upper := strings.ToUpper(strings.TrimSpace(instanceID))
	for _, prefix := range []string{`BTHENUM\DEV_`, `BTHLE\DEV_`} {
		if rest, ok := strings.CutPrefix(upper, prefix); ok && len(rest) >= 12 {
			addr, err := strconv.ParseUint(rest[:12], 16, 64)
			if err == nil && addr != 0 {
				return addr, true
			}
		}
	}
	return 0, false
}
