//go:build windows

package system

import (
	"fmt"
	"syscall"
	"unsafe"

	"seeall/internal/core"
)

// A volume's free space and its name, through kernel32. Only the volume
// Windows is installed on is watched: the page's card says "how much room is
// left where the system lives", not "how much across every disk".

var (
	procGetDiskFreeSpaceExW     = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInformationW   = kernel32.NewProc("GetVolumeInformationW")
	procGetLogicalDriveStringsW = kernel32.NewProc("GetLogicalDriveStringsW")
	procGetDriveTypeW           = kernel32.NewProc("GetDriveTypeW")
)

const (
	maxVolumeLabel = 261
	driveFixed     = 3
)

// volumeFreeTotal reads free and total bytes using a pre-encoded UTF-16 path.
func volumeFreeTotal(p *uint16) (free, total float64, ok bool) {
	if p == nil {
		return 0, 0, false
	}
	var available, totalBytes, totalFree uint64
	r, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&available)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)))
	if r == 0 || totalBytes == 0 {
		return 0, 0, false
	}
	return float64(available), float64(totalBytes), true
}

func volumeLabelUTF16(p *uint16) string {
	if p == nil {
		return ""
	}
	var name [maxVolumeLabel]uint16
	var serial, componentLength, flags uint32
	if got, _, _ := procGetVolumeInformationW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)),
		uintptr(unsafe.Pointer(&serial)),
		uintptr(unsafe.Pointer(&componentLength)),
		uintptr(unsafe.Pointer(&flags)),
		0, 0); got != 0 {
		return syscall.UTF16ToString(name[:])
	}
	return ""
}

// volumeSpace reads how full a volume is and what it is called. The free
// number is what the calling user can still write, which is what Windows'
// own drive view shows.
func volumeSpace(path string) (free, total float64, label string, ok bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, "", false
	}
	free, total, ok = volumeFreeTotal(p)
	if !ok {
		return 0, 0, "", false
	}
	// The label is decoration: a volume without one still has free space.
	label = volumeLabelUTF16(p)
	return free, total, label, true
}

// fixedVolumes enumerates every fixed local drive (C:, D:, ...) so the disk
// card can list all volumes on hover while keeping the system drive as its
// main figure.
func fixedVolumes() []core.Volume {
	var buf [512]uint16
	n, _, _ := procGetLogicalDriveStringsW.Call(uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 || n >= uintptr(len(buf)) {
		return nil
	}
	type diskMeta struct {
		tempC   float64
		hasTemp bool
		smart   diskSMART
	}
	diskCache := make(map[uint32]diskMeta)

	var out []core.Volume
	for i := 0; i < int(n); {
		end := i
		for end < int(n) && buf[end] != 0 {
			end++
		}
		if end == i {
			break
		}
		root := syscall.UTF16ToString(buf[i:end])
		i = end + 1

		p, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		if typ, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(p))); typ != driveFixed {
			continue
		}
		free, total, label, ok := volumeSpace(root)
		if !ok {
			continue
		}
		drive := root
		if len(drive) >= 2 && drive[1] == ':' {
			drive = drive[:2]
		}
		var tempC float64
		var hasTemp bool
		var smart diskSMART
		volPath := `\\.\` + drive
		if diskNum, ok := volumePhysicalDisk(volPath); ok {
			meta, cached := diskCache[diskNum]
			if !cached {
				devPath := fmt.Sprintf(`\\.\PhysicalDrive%d`, diskNum)
				meta.tempC, meta.hasTemp = queryStorageTemp(devPath)
				meta.smart, _ = queryNVMeSMART(devPath)
				diskCache[diskNum] = meta
			}
			tempC, hasTemp, smart = meta.tempC, meta.hasTemp, meta.smart
		}
		if !hasTemp {
			tempC, hasTemp = queryStorageTemp(volPath)
		}
		out = append(out, core.Volume{
			Drive:           drive,
			Label:           label,
			Free:            free,
			Total:           total,
			HasTemp:         hasTemp,
			TempC:           tempC,
			HasHealth:       smart.HasHealth,
			HealthPct:       smart.HealthPct,
			WrittenBytes:    smart.WrittenBytes,
			PowerOnHours:    smart.PowerOnHours,
			CriticalWarning: smart.CriticalWarning,
		})
	}
	return out
}
