package system

import "encoding/binary"

// diskSMART carries NVMe SMART / Health Information (Log Page 0x02) fields
// queried through Windows' driverless IOCTL_STORAGE_QUERY_PROPERTY path.
type diskSMART struct {
	HasHealth       bool
	HealthPct       int
	WrittenBytes    float64
	PowerOnHours    uint64
	CriticalWarning uint8
}

// parseNVMeHealthLog decodes the standard 512-byte NVMe SMART / Health
// Information Log (Log Page 0x02, NVMe Base Spec §5.14.1.2).
//
// Layout:
//   - Byte 0:      Critical Warning bitmask
//   - Bytes 1..2:  Composite Temperature (Kelvin, uint16 LE)
//   - Byte 3:      Available Spare (%)
//   - Byte 5:      Percentage Used (0..255, may exceed 100%)
//   - Bytes 48..63:  Data Units Written (128-bit LE, 1 unit = 1000 * 512 bytes)
//   - Bytes 128..143: Power On Hours (128-bit LE)
func parseNVMeHealthLog(buf []byte) (diskSMART, bool) {
	if len(buf) < 144 {
		return diskSMART{}, false
	}
	crit := buf[0]
	tempK := binary.LittleEndian.Uint16(buf[1:3])
	availSpare := buf[3]
	pctUsed := buf[5]

	writtenLo := binary.LittleEndian.Uint64(buf[48:56])
	writtenHi := binary.LittleEndian.Uint64(buf[56:64])
	pohLo := binary.LittleEndian.Uint64(buf[128:136])

	// Guard against all-zero placeholder buffers returned by non-NVMe or
	// virtual controllers that ignore protocol-specific queries.
	if crit == 0 && tempK == 0 && availSpare == 0 && pctUsed == 0 && writtenLo == 0 && writtenHi == 0 && pohLo == 0 {
		return diskSMART{}, false
	}
	if availSpare > 100 {
		return diskSMART{}, false
	}

	health := 100 - int(pctUsed)
	if health < 0 {
		health = 0
	}
	if health > 100 {
		health = 100
	}

	// Each NVMe data unit represents 1000 sectors of 512 bytes (512,000 B).
	const bytesPerDataUnit = 512000.0
	writtenBytes := float64(writtenLo) * bytesPerDataUnit
	if writtenHi > 0 {
		writtenBytes += float64(writtenHi) * 18446744073709551616.0 * bytesPerDataUnit
	}

	return diskSMART{
		HasHealth:       true,
		HealthPct:       health,
		WrittenBytes:    writtenBytes,
		PowerOnHours:    pohLo,
		CriticalWarning: crit,
	}, true
}
