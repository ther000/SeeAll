//go:build windows

package system

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	ioctlStorageQueryProperty             = 0x002D1400
	ioctlVolumeGetVolumeDiskExtents       = 0x00560000
	storageDeviceProtocolSpecificProperty = 49 // winioctl.h: STORAGE_PROPERTY_ID
	storageAdapterTemperatureProperty     = 51 // winioctl.h: STORAGE_PROPERTY_ID
	storageDeviceTemperatureProperty      = 52 // winioctl.h: STORAGE_PROPERTY_ID
	propertyStandardQuery                 = 0

	protocolTypeNVMe      = 3
	nvmeDataTypeLogPage   = 2
	nvmeLogPageHealthInfo = 0x02
	nvmeHealthLogBytes    = 512
)

type storagePropertyQuery struct {
	PropertyID           uint32
	QueryType            uint32
	AdditionalParameters [4]byte
}

// storageProtocolSpecificData matches Windows STORAGE_PROTOCOL_SPECIFIC_DATA (40 bytes).
type storageProtocolSpecificData struct {
	ProtocolType                 uint32
	DataType                     uint32
	ProtocolDataRequestValue     uint32
	ProtocolDataRequestSubValue  uint32
	ProtocolDataOffset           uint32
	ProtocolDataLength           uint32
	FixedProtocolReturnData      uint32
	ProtocolDataRequestSubValue2 uint32
	ProtocolDataRequestSubValue3 uint32
	ProtocolDataRequestSubValue4 uint32
}

// storageProtocolNVMeQuery packs STORAGE_PROPERTY_QUERY (8-byte header) +
// STORAGE_PROTOCOL_SPECIFIC_DATA (40 bytes) + 512-byte log buffer.
type storageProtocolNVMeQuery struct {
	PropertyID uint32
	QueryType  uint32
	Protocol   storageProtocolSpecificData
	Buffer     [nvmeHealthLogBytes]byte
}

// storageProtocolDataDescriptorHeader matches the leading 48 bytes of
// Windows STORAGE_PROTOCOL_DATA_DESCRIPTOR (Version, Size, ProtocolSpecificData).
type storageProtocolDataDescriptorHeader struct {
	Version  uint32
	Size     uint32
	Protocol storageProtocolSpecificData
}

// volumeTemperature reads the underlying physical disk's temperature (in °C)
// for a logical drive such as "C:" via IOCTL_STORAGE_QUERY_PROPERTY.
// It resolves the logical volume to its PhysicalDriveN first because Windows'
// volume manager does not always forward StorageDeviceTemperatureProperty.
func volumeTemperature(drive string) (float64, bool) {
	if len(drive) < 2 || drive[1] != ':' {
		return 0, false
	}
	volPath := `\\.\` + drive[:2]
	if diskNum, ok := volumePhysicalDisk(volPath); ok {
		if t, ok := queryStorageTemp(fmt.Sprintf(`\\.\PhysicalDrive%d`, diskNum)); ok {
			return t, true
		}
	}
	return queryStorageTemp(volPath)
}

func openStorageHandle(path string) (syscall.Handle, bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return syscall.InvalidHandle, false
	}
	// Prefer GENERIC_READ when the user has permission (required by some
	// storage miniports for temperature queries), falling back to metadata-only
	// access (0) so standard users still succeed where allowed.
	for _, access := range []uint32{syscall.GENERIC_READ, 0} {
		h, err := syscall.CreateFile(
			p,
			access,
			syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
			nil,
			syscall.OPEN_EXISTING,
			0,
			0,
		)
		if err == nil && h != syscall.InvalidHandle {
			return h, true
		}
	}
	return syscall.InvalidHandle, false
}

func volumePhysicalDisk(volPath string) (uint32, bool) {
	h, ok := openStorageHandle(volPath)
	if !ok {
		return 0, false
	}
	defer syscall.CloseHandle(h)

	// VOLUME_DISK_EXTENTS (64-bit aligned):
	//   0: NumberOfDiskExtents (uint32)
	//   4: 4-byte alignment padding for DISK_EXTENT (align 8)
	//   8: Extents[0].DiskNumber (uint32)
	var buf [64]byte
	var returned uint32
	err := syscall.DeviceIoControl(
		h,
		ioctlVolumeGetVolumeDiskExtents,
		nil, 0,
		&buf[0], uint32(len(buf)),
		&returned,
		nil,
	)
	if err != nil || returned < 12 {
		return 0, false
	}
	if binary.LittleEndian.Uint32(buf[0:4]) == 0 {
		return 0, false
	}
	return binary.LittleEndian.Uint32(buf[8:12]), true
}

func queryStorageTemp(devicePath string) (float64, bool) {
	h, ok := openStorageHandle(devicePath)
	if !ok {
		return 0, false
	}
	defer syscall.CloseHandle(h)

	for _, propID := range []uint32{storageDeviceTemperatureProperty, storageAdapterTemperatureProperty} {
		q := storagePropertyQuery{
			PropertyID: propID,
			QueryType:  propertyStandardQuery,
		}
		var out [512]byte
		var returned uint32
		err := syscall.DeviceIoControl(
			h,
			ioctlStorageQueryProperty,
			(*byte)(unsafe.Pointer(&q)), uint32(unsafe.Sizeof(q)),
			&out[0], uint32(len(out)),
			&returned,
			nil,
		)
		if err != nil || returned == 0 || int(returned) > len(out) {
			continue
		}
		if t, ok := parseStorageTemperature(out[:returned]); ok {
			return t, true
		}
	}
	return 0, false
}

// queryNVMeSMART reads NVMe SMART / Health Information (Log Page 0x02) from
// \\.\PhysicalDriveN via IOCTL_STORAGE_QUERY_PROPERTY. Returns false silently
// on non-NVMe disks or when the storage miniport rejects unprivileged queries.
func queryNVMeSMART(devicePath string) (diskSMART, bool) {
	h, ok := openStorageHandle(devicePath)
	if !ok {
		return diskSMART{}, false
	}
	defer syscall.CloseHandle(h)

	var buf storageProtocolNVMeQuery
	buf.PropertyID = storageDeviceProtocolSpecificProperty
	buf.QueryType = propertyStandardQuery
	buf.Protocol = storageProtocolSpecificData{
		ProtocolType:             protocolTypeNVMe,
		DataType:                 nvmeDataTypeLogPage,
		ProtocolDataRequestValue: nvmeLogPageHealthInfo,
		ProtocolDataOffset:       uint32(unsafe.Sizeof(storageProtocolSpecificData{})),
		ProtocolDataLength:       nvmeHealthLogBytes,
	}

	var returned uint32
	size := uint32(unsafe.Sizeof(buf))
	err := syscall.DeviceIoControl(
		h,
		ioctlStorageQueryProperty,
		(*byte)(unsafe.Pointer(&buf)), size,
		(*byte)(unsafe.Pointer(&buf)), size,
		&returned,
		nil,
	)
	if err != nil || returned < uint32(unsafe.Sizeof(storageProtocolDataDescriptorHeader{})) {
		return diskSMART{}, false
	}

	raw := unsafe.Slice((*byte)(unsafe.Pointer(&buf)), int(returned))
	hdr := (*storageProtocolDataDescriptorHeader)(unsafe.Pointer(&buf))
	// ProtocolDataOffset is measured from the start of ProtocolSpecificData
	// (offset 8 inside STORAGE_PROTOCOL_DATA_DESCRIPTOR).
	dataStart := 8 + int(hdr.Protocol.ProtocolDataOffset)
	dataLen := int(hdr.Protocol.ProtocolDataLength)
	if dataStart < 8 || dataLen <= 0 || dataStart+dataLen > len(raw) {
		return diskSMART{}, false
	}
	return parseNVMeHealthLog(raw[dataStart : dataStart+dataLen])
}
