//go:build windows

package bluetooth

import (
	"fmt"
	"syscall"
	"unsafe"
)

// Pure Win32 setupapi query for standard Windows Bluetooth battery properties
// (DEVPKEY_Bluetooth_Battery). Works for both Bluetooth Classic (HFP headsets)
// and BLE Battery Service peripherals without cgo or vendor SDKs.

var (
	setupapi = syscall.NewLazyDLL("setupapi.dll")

	procSetupDiGetClassDevsW        = setupapi.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInfo       = setupapi.NewProc("SetupDiEnumDeviceInfo")
	procSetupDiGetDeviceInstanceIdW = setupapi.NewProc("SetupDiGetDeviceInstanceIdW")
	procSetupDiGetDevicePropertyW   = setupapi.NewProc("SetupDiGetDevicePropertyW")
	procSetupDiDestroyDeviceInfoLst = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
)

const (
	digcfPresent    = 0x00000002
	digcfAllClasses = 0x00000004

	devPropTypeByte    = 0x00000003
	devPropTypeUint32  = 0x00000007
	devPropTypeGUID    = 0x0000000D
	devPropTypeBoolean = 0x00000011
	devPropTypeString  = 0x00000012
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type devPropKey struct {
	FmtID guid
	PID   uint32
}

type spDevinfoData struct {
	CbSize    uint32
	ClassGUID guid
	DevInst   uint32
	Reserved  uintptr
}

var (
	// DEVPKEY_Bluetooth_Battery: {104EA319-6EE2-4701-BD47-8DDBF425BBE5}, 2
	keyBluetoothBattery = devPropKey{
		FmtID: guid{0x104EA319, 0x6EE2, 0x4701, [8]byte{0xBD, 0x47, 0x8D, 0xDB, 0xF4, 0x25, 0xBB, 0xE5}},
		PID:   2,
	}
	// DEVPKEY_Device_FriendlyName: {A45C254E-DF1C-4EFD-8020-67D146A850E0}, 14
	keyFriendlyName = devPropKey{
		FmtID: guid{0xA45C254E, 0xDF1C, 0x4EFD, [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}},
		PID:   14,
	}
	// DEVPKEY_Device_DeviceDesc: {A45C254E-DF1C-4EFD-8020-67D146A850E0}, 2
	keyDeviceDesc = devPropKey{
		FmtID: guid{0xA45C254E, 0xDF1C, 0x4EFD, [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}},
		PID:   2,
	}
	// DEVPKEY_Device_ContainerId: {8C7ED206-3F8A-4827-B3AB-AE9E1FAEFC6C}, 2
	keyContainerID = devPropKey{
		FmtID: guid{0x8C7ED206, 0x3F8A, 0x4827, [8]byte{0xB3, 0xAB, 0xAE, 0x9E, 0x1F, 0xAE, 0xFC, 0x6C}},
		PID:   2,
	}
	// DEVPKEY_Device_IsConnected: {83DA6326-97A6-4088-9453-A1923F573B29}, 15
	keyIsConnected = devPropKey{
		FmtID: guid{0x83DA6326, 0x97A6, 0x4088, [8]byte{0x94, 0x53, 0xA1, 0x92, 0x3F, 0x57, 0x3B, 0x29}},
		PID:   15,
	}
)

// bluetoothEnumerators restricts SetupDi enumeration to Windows Bluetooth PnP
// stacks (Classic HFP/A2DP + Hands-Free Audio + BLE GATT) instead of walking
// all 200+ unrelated PCI, ACPI, storage, and USB devices on every poll.
var bluetoothEnumerators = []string{"BTHENUM", "BTHHFENUM", "BTHLE", "BTHLEDEVICE"}

func scanDevices() ([]Device, error) {
	var nodes []pnpNode
	var lastErr error
	succeeded := false
	for _, enumName := range bluetoothEnumerators {
		enumPtr, err := syscall.UTF16PtrFromString(enumName)
		if err != nil {
			continue
		}
		h, _, callErr := procSetupDiGetClassDevsW.Call(
			0,
			uintptr(unsafe.Pointer(enumPtr)),
			0,
			uintptr(digcfAllClasses|digcfPresent),
		)
		if h == 0 || h == ^uintptr(0) {
			lastErr = callErr
			continue
		}
		succeeded = true
		for idx := uint32(0); ; idx++ {
			var info spDevinfoData
			info.CbSize = uint32(unsafe.Sizeof(info))
			ok, _, _ := procSetupDiEnumDeviceInfo.Call(h, uintptr(idx), uintptr(unsafe.Pointer(&info)))
			if ok == 0 {
				break
			}
			cid := readGUIDProp(h, &info, &keyContainerID)
			bat, hasBat := readBatteryProp(h, &info)
			connected, connKnown := readBoolProp(h, &info, &keyIsConnected)
			if !hasBat && cid == "" {
				continue
			}
			instID := readInstanceID(h, &info)
			name := ""
			if hasBat || isPrimaryBluetoothNode(instID) || !isHeadsetNode(instID, "") {
				name = readStringProp(h, &info, &keyFriendlyName)
				if name == "" {
					name = readStringProp(h, &info, &keyDeviceDesc)
				}
			}
			nodes = append(nodes, pnpNode{
				InstanceID:     instID,
				ContainerID:    cid,
				Name:           name,
				Battery:        bat,
				HasBattery:     hasBat,
				Connected:      connected,
				ConnectedKnown: connKnown,
			})
		}
		procSetupDiDestroyDeviceInfoLst.Call(h)
	}
	if !succeeded && lastErr != nil {
		return nil, lastErr
	}
	return resolveNodes(nodes), nil
}

func readInstanceID(h uintptr, info *spDevinfoData) string {
	var buf [256]uint16
	var req uint32
	ok, _, _ := procSetupDiGetDeviceInstanceIdW.Call(
		h,
		uintptr(unsafe.Pointer(info)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&req)),
	)
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func readBatteryProp(h uintptr, info *spDevinfoData) (int, bool) {
	var propType uint32
	var buf [4]byte
	var req uint32
	ok, _, _ := procSetupDiGetDevicePropertyW.Call(
		h,
		uintptr(unsafe.Pointer(info)),
		uintptr(unsafe.Pointer(&keyBluetoothBattery)),
		uintptr(unsafe.Pointer(&propType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&req)),
		0,
	)
	if ok == 0 || req == 0 {
		return 0, false
	}
	switch propType {
	case devPropTypeByte:
		v := int(buf[0])
		if v > 100 {
			return 0, false
		}
		return v, true
	case devPropTypeUint32:
		v := int(*(*uint32)(unsafe.Pointer(&buf[0])))
		if v > 100 {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

func readBoolProp(h uintptr, info *spDevinfoData, key *devPropKey) (bool, bool) {
	var propType uint32
	var val byte
	var req uint32
	ok, _, _ := procSetupDiGetDevicePropertyW.Call(
		h,
		uintptr(unsafe.Pointer(info)),
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&propType)),
		uintptr(unsafe.Pointer(&val)),
		1,
		uintptr(unsafe.Pointer(&req)),
		0,
	)
	if ok == 0 || propType != devPropTypeBoolean || req == 0 {
		return false, false
	}
	return val != 0, true
}

func readStringProp(h uintptr, info *spDevinfoData, key *devPropKey) string {
	var propType uint32
	var buf [256]uint16
	var req uint32
	ok, _, _ := procSetupDiGetDevicePropertyW.Call(
		h,
		uintptr(unsafe.Pointer(info)),
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&propType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&req)),
		0,
	)
	if ok == 0 || propType != devPropTypeString || req == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func readGUIDProp(h uintptr, info *spDevinfoData, key *devPropKey) string {
	var propType uint32
	var g guid
	var req uint32
	ok, _, _ := procSetupDiGetDevicePropertyW.Call(
		h,
		uintptr(unsafe.Pointer(info)),
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&propType)),
		uintptr(unsafe.Pointer(&g)),
		uintptr(unsafe.Sizeof(g)),
		uintptr(unsafe.Pointer(&req)),
		0,
	)
	if ok == 0 || propType != devPropTypeGUID || req == 0 {
		return ""
	}
	return fmt.Sprintf("%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		g.Data1, g.Data2, g.Data3,
		g.Data4[0], g.Data4[1], g.Data4[2], g.Data4[3],
		g.Data4[4], g.Data4[5], g.Data4[6], g.Data4[7])
}
