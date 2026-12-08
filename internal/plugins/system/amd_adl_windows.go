//go:build windows

package system

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// AMD Display Library (ADL2) user-mode GPU telemetry via atiadlxx.dll.
// Ships with standard AMD Radeon drivers, requires no administrator privilege
// and no kernel driver, and silently stays inactive on non-AMD machines.

const (
	adlOK             = 0
	adlMaxPath        = 256
	adlPMLogMaxSensor = 256

	adlPMLogTempEdge = 8  // PMLOG_TEMPERATURE_EDGE (°C)
	adlPMLogFanPct   = 15 // PMLOG_FAN_PERCENTAGE (%)
	adlPMLogAsicPow  = 23 // PMLOG_ASIC_POWER (W)

	adlODNTempCore = 1 // OverdriveN edge/core temperature (millidegrees °C)
)

type adlAdapterInfo struct {
	Size           int32
	AdapterIndex   int32
	UDID           [adlMaxPath]byte
	BusNumber      int32
	DeviceNumber   int32
	FunctionNumber int32
	VendorID       int32
	AdapterName    [adlMaxPath]byte
	DisplayName    [adlMaxPath]byte
	Present        int32
	Exist          int32
	DriverPath     [adlMaxPath]byte
	DriverPathExt  [adlMaxPath]byte
	PNPString      [adlMaxPath]byte
	OSDisplayIndex int32
}

type adlSingleSensorData struct {
	Supported int32
	Value     int32
}

type adlPMLogDataOutput struct {
	Size    int32
	Sensors [adlPMLogMaxSensor]adlSingleSensorData
}

type adlTemperature struct {
	Size        int32
	Temperature int32
}

type adlDevice struct {
	adapterIndex int32
	name         string
}

type adlClient struct {
	tried   bool
	ready   bool
	dll     *syscall.LazyDLL
	ctx     uintptr
	devices []adlDevice

	matchedKey   string
	matchedIndex int32
	matchedOK    bool

	procCreate   *syscall.LazyProc
	procDestroy  *syscall.LazyProc
	procNumAdap  *syscall.LazyProc
	procAdapInfo *syscall.LazyProc
	procPMLog    *syscall.LazyProc
	procODNTemp  *syscall.LazyProc
	procOD5Temp  *syscall.LazyProc
}

var (
	procLocalAlloc   = kernel32.NewProc("LocalAlloc")
	adlAllocCBOnce   sync.Once
	adlAllocCallback uintptr
)

func getADLAllocCallback() uintptr {
	adlAllocCBOnce.Do(func() {
		adlAllocCallback = syscall.NewCallback(func(size uintptr) uintptr {
			const lptr = 0x0040
			if size == 0 {
				size = 1
			}
			ptr, _, _ := procLocalAlloc.Call(lptr, size)
			return ptr
		})
	})
	return adlAllocCallback
}

func (a *adlClient) init() {
	if a.tried {
		return
	}
	a.tried = true

	dll := loadADLDLL()
	if dll == nil {
		return
	}
	a.dll = dll
	a.procCreate = dll.NewProc("ADL2_Main_Control_Create")
	a.procDestroy = dll.NewProc("ADL2_Main_Control_Destroy")
	a.procNumAdap = dll.NewProc("ADL2_Adapter_NumberOfAdapters_Get")
	a.procAdapInfo = dll.NewProc("ADL2_Adapter_AdapterInfo_Get")
	a.procPMLog = dll.NewProc("ADL2_New_QueryPMLogData_Get")
	a.procODNTemp = dll.NewProc("ADL2_OverdriveN_Temperature_Get")
	a.procOD5Temp = dll.NewProc("ADL2_Overdrive5_Temperature_Get")

	if a.procCreate.Find() != nil || a.procNumAdap.Find() != nil || a.procAdapInfo.Find() != nil {
		return
	}
	var ctx uintptr
	r, _, _ := a.procCreate.Call(getADLAllocCallback(), 1, uintptr(unsafe.Pointer(&ctx)))
	if int32(r) != adlOK || ctx == 0 {
		return
	}
	a.ctx = ctx
	a.ready = true

	var num int32
	if r, _, _ := a.procNumAdap.Call(a.ctx, uintptr(unsafe.Pointer(&num))); int32(r) != adlOK || num <= 0 {
		a.close()
		return
	}
	if num > 64 {
		num = 64
	}
	infos := make([]adlAdapterInfo, num)
	bufBytes := int32(len(infos)) * int32(unsafe.Sizeof(adlAdapterInfo{}))
	if r, _, _ := a.procAdapInfo.Call(a.ctx, uintptr(unsafe.Pointer(&infos[0])), uintptr(bufBytes)); int32(r) != adlOK {
		a.close()
		return
	}

	type pciKey struct{ bus, dev, fn int32 }
	seenPCI := map[pciKey]bool{}
	for _, info := range infos {
		if info.VendorID != amdVendorID {
			continue
		}
		pk := pciKey{info.BusNumber, info.DeviceNumber, info.FunctionNumber}
		if seenPCI[pk] {
			continue
		}
		seenPCI[pk] = true
		name := cString(info.AdapterName[:])
		a.devices = append(a.devices, adlDevice{
			adapterIndex: info.AdapterIndex,
			name:         name,
		})
	}
	if len(a.devices) == 0 {
		a.close()
	}
}

func (a *adlClient) close() {
	if !a.ready {
		return
	}
	a.ready = false
	a.devices = nil
	a.matchedKey = ""
	a.matchedIndex = 0
	a.matchedOK = false
	ctx := a.ctx
	a.ctx = 0
	if ctx != 0 && a.procDestroy != nil && a.procDestroy.Find() == nil {
		a.procDestroy.Call(ctx)
	}
}

func (a *adlClient) sample(card gpuAdapter) (nvmlTelemetry, bool) {
	if !isAMDAdapter(card.VendorID, card.Name) {
		return nvmlTelemetry{}, false
	}
	a.init()
	if !a.ready || len(a.devices) == 0 {
		return nvmlTelemetry{}, false
	}
	if a.matchedKey != card.Name || !a.matchedOK {
		names := make([]string, len(a.devices))
		for i, d := range a.devices {
			names[i] = d.name
		}
		idx, ok := matchADLIndex(card.Name, names)
		a.matchedKey = card.Name
		a.matchedOK = ok
		if !ok {
			a.matchedIndex = 0
			return nvmlTelemetry{}, false
		}
		a.matchedIndex = a.devices[idx].adapterIndex
	}

	idx := uintptr(a.matchedIndex)
	var out nvmlTelemetry

	if a.procPMLog != nil && a.procPMLog.Find() == nil {
		var pm adlPMLogDataOutput
		pm.Size = int32(unsafe.Sizeof(pm))
		r, _, _ := a.procPMLog.Call(a.ctx, idx, uintptr(unsafe.Pointer(&pm)))
		if int32(r) == adlOK {
			if s := pm.Sensors[adlPMLogTempEdge]; s.Supported != 0 && s.Value > 0 && s.Value < 140 {
				out.HasTemp = true
				out.TempC = float64(s.Value)
			}
			if s := pm.Sensors[adlPMLogAsicPow]; s.Supported != 0 && s.Value > 0 && s.Value < 2000 {
				out.HasPower = true
				out.PowerW = float64(s.Value)
			}
			if s := pm.Sensors[adlPMLogFanPct]; s.Supported != 0 && s.Value >= 0 && s.Value <= 100 {
				out.HasFan = true
				out.FanPct = float64(s.Value)
			}
		}
	}

	if !out.HasTemp && a.procODNTemp != nil && a.procODNTemp.Find() == nil {
		var milliC int32
		r, _, _ := a.procODNTemp.Call(a.ctx, idx, adlODNTempCore, uintptr(unsafe.Pointer(&milliC)))
		if int32(r) == adlOK {
			c := float64(milliC) / 1000.0
			if c > 0 && c < 140 {
				out.HasTemp = true
				out.TempC = c
			}
		}
	}

	if !out.HasTemp && a.procOD5Temp != nil && a.procOD5Temp.Find() == nil {
		t := adlTemperature{Size: int32(unsafe.Sizeof(adlTemperature{}))}
		r, _, _ := a.procOD5Temp.Call(a.ctx, idx, 0, uintptr(unsafe.Pointer(&t)))
		if int32(r) == adlOK {
			c := float64(t.Temperature) / 1000.0
			if c > 0 && c < 140 {
				out.HasTemp = true
				out.TempC = c
			}
		}
	}

	return out, out.HasTemp || out.HasPower || out.HasFan
}

func loadADLDLL() *syscall.LazyDLL {
	// Resolve only from System32 to prevent DLL planting from the working directory.
	sr := os.Getenv("SystemRoot")
	if sr == "" {
		return nil
	}
	for _, name := range []string{"atiadlxx.dll", "atiadlxy.dll"} {
		dll := syscall.NewLazyDLL(filepath.Join(sr, "System32", name))
		if dll.Load() == nil {
			return dll
		}
	}
	return nil
}
