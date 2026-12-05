package system

import "encoding/binary"

// parseStorageTemperature extracts the drive's primary temperature (in °C) from
// a Windows STORAGE_TEMPERATURE_DATA_DESCRIPTOR buffer returned by
// IOCTL_STORAGE_QUERY_PROPERTY (StorageDeviceTemperatureProperty = 52).
//
// It prefers sensor Index 0 (the NVMe composite temperature, matching Windows'
// own Get-StorageReliabilityCounter and CrystalDiskInfo) and falls back to the
// first valid non-zero sensor when Index 0 is absent or unreported. Secondary
// controller hotspot sensors (Index 2+) can legitimately sit 25-30°C hotter than
// the drive's composite temperature and would be misleading as the drive figure.
func parseStorageTemperature(buf []byte) (float64, bool) {
	const (
		headerSize = 24
		entrySize  = 16
	)
	if len(buf) < headerSize+entrySize {
		return 0, false
	}
	count := int(binary.LittleEndian.Uint16(buf[12:14]))
	if count <= 0 {
		return 0, false
	}
	maxEntries := (len(buf) - headerSize) / entrySize
	if count > maxEntries {
		count = maxEntries
	}
	var fallback float64
	hasFallback := false
	for i := 0; i < count; i++ {
		off := headerSize + i*entrySize
		index := binary.LittleEndian.Uint16(buf[off : off+2])
		temp := int16(binary.LittleEndian.Uint16(buf[off+2 : off+4]))
		// 0x8000 (-32768) is STORAGE_TEMPERATURE_VALUE_NOT_REPORTED; 0 is a
		// common firmware placeholder when no sensor is wired.
		if temp < 5 || temp > 115 {
			continue
		}
		if index == 0 {
			return float64(temp), true
		}
		if !hasFallback {
			fallback, hasFallback = float64(temp), true
		}
	}
	return fallback, hasFallback
}
