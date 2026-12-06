//go:build windows

package system

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// NVIDIA Management Library (NVML) user-mode telemetry via nvml.dll.
// Ships with standard NVIDIA drivers, requires no administrator privilege and
// no kernel driver, and silently stays inactive on non-NVIDIA machines.

const (
	nvmlSuccess        = 0
	nvmlTemperatureGPU = 0
)

type nvmlTelemetry struct {
	HasTemp  bool
	TempC    float64
	HasPower bool
	PowerW   float64
	HasFan   bool
	FanPct   float64
}

type nvmlDevice struct {
	handle uintptr
	name   string
}

type nvmlClient struct {
	tried   bool
	ready   bool
	dll     *syscall.LazyDLL
	devices []nvmlDevice

	matchedKey    string
	matchedHandle uintptr
	matchedOK     bool

	procInit     *syscall.LazyProc
	procShutdown *syscall.LazyProc
	procCount    *syscall.LazyProc
	procByIndex  *syscall.LazyProc
	procName     *syscall.LazyProc
	procTemp     *syscall.LazyProc
	procPower    *syscall.LazyProc
	procFanSpeed *syscall.LazyProc
}

func (n *nvmlClient) init() {
	if n.tried {
		return
	}
	n.tried = true

	dll := loadNVMLDLL()
	if dll == nil {
		return
	}
	n.dll = dll
	n.procInit = dll.NewProc("nvmlInit_v2")
	n.procShutdown = dll.NewProc("nvmlShutdown")
	n.procCount = dll.NewProc("nvmlDeviceGetCount_v2")
	n.procByIndex = dll.NewProc("nvmlDeviceGetHandleByIndex_v2")
	n.procName = dll.NewProc("nvmlDeviceGetName")
	n.procTemp = dll.NewProc("nvmlDeviceGetTemperature")
	n.procPower = dll.NewProc("nvmlDeviceGetPowerUsage")
	n.procFanSpeed = dll.NewProc("nvmlDeviceGetFanSpeed")

	if n.procInit.Find() != nil || n.procCount.Find() != nil || n.procByIndex.Find() != nil {
		return
	}
	r, _, _ := n.procInit.Call()
	if r != nvmlSuccess {
		return
	}
	n.ready = true

	var count uint32
	if r, _, _ := n.procCount.Call(uintptr(unsafe.Pointer(&count))); r != nvmlSuccess || count == 0 {
		n.close()
		return
	}
	if count > 16 {
		count = 16
	}
	for i := uint32(0); i < count; i++ {
		var h uintptr
		if r, _, _ := n.procByIndex.Call(uintptr(i), uintptr(unsafe.Pointer(&h))); r != nvmlSuccess || h == 0 {
			continue
		}
		name := ""
		if n.procName.Find() == nil {
			var buf [96]byte
			if r, _, _ := n.procName.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); r == nvmlSuccess {
				name = cString(buf[:])
			}
		}
		n.devices = append(n.devices, nvmlDevice{handle: h, name: name})
	}
	if len(n.devices) == 0 {
		n.close()
	}
}

func (n *nvmlClient) close() {
	if !n.ready {
		return
	}
	n.ready = false
	n.devices = nil
	n.matchedKey = ""
	n.matchedHandle = 0
	n.matchedOK = false
	if n.procShutdown != nil && n.procShutdown.Find() == nil {
		n.procShutdown.Call()
	}
}

func (n *nvmlClient) sample(card gpuAdapter) (nvmlTelemetry, bool) {
	if !isNVIDIAAdapter(card.VendorID, card.Name) {
		return nvmlTelemetry{}, false
	}
	n.init()
	if !n.ready || len(n.devices) == 0 {
		return nvmlTelemetry{}, false
	}
	if n.matchedKey != card.Name || !n.matchedOK {
		names := make([]string, len(n.devices))
		for i, d := range n.devices {
			names[i] = d.name
		}
		idx, ok := matchNVMLIndex(card.Name, names)
		n.matchedKey = card.Name
		n.matchedOK = ok
		if !ok {
			n.matchedHandle = 0
			return nvmlTelemetry{}, false
		}
		n.matchedHandle = n.devices[idx].handle
	}
	h := n.matchedHandle
	var out nvmlTelemetry

	if n.procTemp.Find() == nil {
		var temp uint32
		if r, _, _ := n.procTemp.Call(h, nvmlTemperatureGPU, uintptr(unsafe.Pointer(&temp))); r == nvmlSuccess && temp > 0 && temp < 140 {
			out.HasTemp = true
			out.TempC = float64(temp)
		}
	}
	if n.procPower.Find() == nil {
		var mw uint32
		if r, _, _ := n.procPower.Call(h, uintptr(unsafe.Pointer(&mw))); r == nvmlSuccess && mw < 2_000_000 {
			out.HasPower = true
			out.PowerW = float64(mw) / 1000.0
		}
	}
	if n.procFanSpeed.Find() == nil {
		var pct uint32
		if r, _, _ := n.procFanSpeed.Call(h, uintptr(unsafe.Pointer(&pct))); r == nvmlSuccess && pct <= 100 {
			out.HasFan = true
			out.FanPct = float64(pct)
		}
	}
	return out, out.HasTemp || out.HasPower || out.HasFan
}

func loadNVMLDLL() *syscall.LazyDLL {
	// Resolve full system paths first to prevent DLL planting from CWD.
	var candidates []string
	if sr := os.Getenv("SystemRoot"); sr != "" {
		candidates = append(candidates, filepath.Join(sr, "System32", "nvml.dll"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "NVIDIA Corporation", "NVSMI", "nvml.dll"))
	}
	for _, path := range candidates {
		dll := syscall.NewLazyDLL(path)
		if dll.Load() == nil {
			return dll
		}
	}
	return nil
}

func cString(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}
