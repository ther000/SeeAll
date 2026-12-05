//go:build windows

package system

import (
	"math"
	"syscall"
	"unsafe"
)

// A battery's health is the charge it holds against the capacity it was built
// with, and only the battery class driver knows both: the power status API
// reports the charge, never the wear.
//
// The query is one device's information, read once when SeeAll starts: a
// battery does not wear noticeably while the program runs.

var cfgmgr32 = syscall.NewLazyDLL("cfgmgr32.dll")

var (
	procCMGetDeviceInterfaceListSize = cfgmgr32.NewProc("CM_Get_Device_Interface_List_SizeW")
	procCMGetDeviceInterfaceList     = cfgmgr32.NewProc("CM_Get_Device_Interface_ListW")
	procDeviceIoControl              = kernel32.NewProc("DeviceIoControl")
	procCreateFileW                  = kernel32.NewProc("CreateFileW")
)

// guidBattery is GUID_DEVINTERFACE_BATTERY: the class every battery belongs to.
var guidBattery = guid{0x72631E54, 0x78A4, 0x11D0,
	[8]byte{0xBC, 0xF7, 0x00, 0xAA, 0x00, 0xB7, 0xB3, 0x2A}}

const (
	cmGetDeviceInterfaceListPresent = 0

	ioctlBatteryQueryTag         = 0x294040
	ioctlBatteryQueryInformation = 0x294044
	ioctlBatteryQueryStatus      = 0x29404C

	batteryInformationLevel = 0
	batteryCapacityRelative = 0x40000000
	batteryUnknownRate      = -2147483648 // 0x80000000 (BATTERY_UNKNOWN_RATE)

	genericRead        = 0x80000000
	fileShareReadWrite = 0x00000003
	openExisting       = 3
)

// batteryWaitStatus is BATTERY_WAIT_STATUS, input of IOCTL_BATTERY_QUERY_STATUS.
type batteryWaitStatus struct {
	BatteryTag   uint32
	Timeout      uint32
	PowerState   uint32
	LowCapacity  uint32
	HighCapacity uint32
}

// batteryStatus is BATTERY_STATUS, output of IOCTL_BATTERY_QUERY_STATUS.
type batteryStatus struct {
	PowerState uint32
	Capacity   uint32
	Voltage    uint32
	Rate       int32 // mW: positive = charging, negative = discharging
}

// batteryMeta holds static battery facts read once at startup plus the device
// path used to poll live power rate without re-enumerating PnP interfaces.
type batteryMeta struct {
	Path      string
	Health    float64
	HasHealth bool
	Cycles    int
	Relative  bool
}

// batteryQueryInformation is the input of IOCTL_BATTERY_QUERY_INFORMATION.
type batteryQueryInformation struct {
	BatteryTag       uint32
	InformationLevel uint32
	AtRate           int32
}

// batteryInformation is the driver's answer, with capacities in mWh.
type batteryInformation struct {
	Capabilities        uint32
	Technology          byte
	Reserved            [3]byte
	Chemistry           [4]byte
	DesignedCapacity    uint32
	FullChargedCapacity uint32
	DefaultAlert1       uint32
	DefaultAlert2       uint32
	CriticalBias        uint32
	CyclesCount         uint32
}

// batteryMetadata reads static battery properties (wear health, cycle count)
// and remembers the device interface path for live power queries. When a
// machine has multiple battery slots, it prefers the first reporting capacities.
func batteryMetadata() batteryMeta {
	var fallback batteryMeta
	haveFallback := false
	for _, path := range batteryInterfaces() {
		meta, ok := batteryMetadataAt(path)
		if !ok {
			continue
		}
		if meta.HasHealth {
			return meta
		}
		if !haveFallback {
			fallback, haveFallback = meta, true
		}
	}
	return fallback
}

// batteryHealth reads how much of its original capacity the battery still
// holds, and reports false when the machine has no battery that says.
func batteryHealth() (float64, bool) {
	m := batteryMetadata()
	return m.Health, m.HasHealth
}

// batteryInterfaces lists the battery device interfaces the machine has.
func batteryInterfaces() []string {
	var size uint32
	if status, _, _ := procCMGetDeviceInterfaceListSize.Call(
		uintptr(unsafe.Pointer(&size)),
		uintptr(unsafe.Pointer(&guidBattery)), 0,
		cmGetDeviceInterfaceListPresent); status != 0 || size == 0 {
		return nil
	}
	buf := make([]uint16, size)
	if status, _, _ := procCMGetDeviceInterfaceList.Call(
		uintptr(unsafe.Pointer(&guidBattery)), 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(size),
		cmGetDeviceInterfaceListPresent); status != 0 {
		return nil
	}
	// The list is paths, each ended by a null, and ended twice.
	var out []string
	for i := 0; i < len(buf); {
		end := i
		for end < len(buf) && buf[end] != 0 {
			end++
		}
		if end == i {
			break
		}
		out = append(out, syscall.UTF16ToString(buf[i:end]))
		i = end + 1
	}
	return out
}

// batteryMetadataAt opens one battery and asks it for capacities and cycles.
func batteryMetadataAt(path string) (batteryMeta, bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return batteryMeta{}, false
	}
	handle, _, _ := procCreateFileW.Call(uintptr(unsafe.Pointer(p)), genericRead,
		fileShareReadWrite, 0, openExisting, 0, 0)
	if handle == 0 || handle == invalidHandleValue {
		return batteryMeta{}, false
	}
	defer procCloseHandle.Call(handle)

	var returned uint32
	var tag, noWait uint32
	if ok, _, _ := procDeviceIoControl.Call(handle, ioctlBatteryQueryTag,
		uintptr(unsafe.Pointer(&noWait)), unsafe.Sizeof(noWait),
		uintptr(unsafe.Pointer(&tag)), unsafe.Sizeof(tag),
		uintptr(unsafe.Pointer(&returned)), 0); ok == 0 {
		return batteryMeta{}, false
	}

	query := batteryQueryInformation{BatteryTag: tag, InformationLevel: batteryInformationLevel}
	var info batteryInformation
	if ok, _, _ := procDeviceIoControl.Call(handle, ioctlBatteryQueryInformation,
		uintptr(unsafe.Pointer(&query)), unsafe.Sizeof(query),
		uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info),
		uintptr(unsafe.Pointer(&returned)), 0); ok == 0 {
		return batteryMeta{}, false
	}

	meta := batteryMeta{
		Path:     path,
		Cycles:   int(info.CyclesCount),
		Relative: info.Capabilities&batteryCapacityRelative != 0,
	}
	if info.DesignedCapacity > 0 && info.FullChargedCapacity > 0 {
		health := 100 * float64(info.FullChargedCapacity) / float64(info.DesignedCapacity)
		// A driver that reports the two capacities the wrong way round would make
		// the battery look newer than it is; past 150% the numbers are not a
		// health reading.
		if health > 0 && health <= 150 {
			meta.Health = health
			meta.HasHealth = true
		}
	}
	return meta, true
}

// batteryPowerW queries live charge/discharge wattage (+ charging, - discharging)
// from the battery class driver. Returns false if the firmware reports unknown
// or out-of-range rates.
func batteryPowerW(path string) (float64, bool) {
	if path == "" {
		return 0, false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	handle, _, _ := procCreateFileW.Call(uintptr(unsafe.Pointer(p)), genericRead,
		fileShareReadWrite, 0, openExisting, 0, 0)
	if handle == 0 || handle == invalidHandleValue {
		return 0, false
	}
	defer procCloseHandle.Call(handle)

	var returned uint32
	var tag, noWait uint32
	if ok, _, _ := procDeviceIoControl.Call(handle, ioctlBatteryQueryTag,
		uintptr(unsafe.Pointer(&noWait)), unsafe.Sizeof(noWait),
		uintptr(unsafe.Pointer(&tag)), unsafe.Sizeof(tag),
		uintptr(unsafe.Pointer(&returned)), 0); ok == 0 {
		return 0, false
	}

	wait := batteryWaitStatus{BatteryTag: tag}
	var st batteryStatus
	if ok, _, _ := procDeviceIoControl.Call(handle, ioctlBatteryQueryStatus,
		uintptr(unsafe.Pointer(&wait)), unsafe.Sizeof(wait),
		uintptr(unsafe.Pointer(&st)), unsafe.Sizeof(st),
		uintptr(unsafe.Pointer(&returned)), 0); ok == 0 {
		return 0, false
	}
	if st.Rate == batteryUnknownRate {
		return 0, false
	}
	watts := float64(st.Rate) / 1000.0
	if math.Abs(watts) > 300 {
		return 0, false
	}
	return watts, true
}
