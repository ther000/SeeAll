//go:build windows

package system

import (
	"errors"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"seeall/internal/core"
)

// The programs the machine is running, through NtQuerySystemInformation
// (SystemProcessInformation). One syscall returns every process's PID, image
// name, working set, and cumulative kernel+user CPU time with zero per-process
// OpenProcess handles; full executable paths are queried lazily and cached per
// PID only for the handful of programs kept for the dashboard.

var (
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

const (
	invalidHandleValue             = ^uintptr(0)
	processQueryLimitedInformation = 0x1000
	processQueryInformation        = 0x0400
	// initialSysProcBuf holds a typical desktop's process table on the first call.
	initialSysProcBuf = 256 * 1024
)

// processSampler remembers how much processor time each program had used at
// the last sample and reuses the NtQuerySystemInformation buffer across ticks.
type processSampler struct {
	prev    map[uint32]uint64
	paths   map[uint32]string
	at      time.Time
	cores   float64
	buf     []byte
	pathBuf [1024]uint16
}

// release drops large scratch buffers and cached PID paths when the panel
// hides so idle memory returns to the OS.
func (p *processSampler) release() {
	p.buf = nil
	p.paths = nil
	p.prev = nil
	p.at = time.Time{}
}

// sample lists the programs running now with what each is costing.
func (p *processSampler) sample(now time.Time) []core.Process {
	data, ok := p.querySystemProcesses()
	if !ok || len(data) == 0 {
		return nil
	}

	elapsed := now.Sub(p.at).Seconds()
	// A sample taken milliseconds after the last one turns the smallest jitter
	// in a process's clock into a huge percentage, so the share is only
	// measured over an interval worth dividing by: the Refresh button can be
	// pressed twice in a row.
	measurable := elapsed >= 0.1 && p.cores > 0

	capHint := len(p.prev)
	if capHint < 64 {
		capHint = 128
	}
	out := make([]core.Process, 0, capHint)
	next := make(map[uint32]uint64, capHint)

	offset := uintptr(0)
	for {
		if offset+unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}) > uintptr(len(data)) {
			break
		}
		spi := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&data[offset]))
		pid := uint32(spi.UniqueProcessID)
		if pid != 0 && spi.WorkingSetSize > 0 && spi.ImageName.Length > 0 && spi.ImageName.Buffer != nil {
			cpuTime := uint64(spi.KernelTime) + uint64(spi.UserTime)
			next[pid] = cpuTime
			proc := core.Process{
				Name:  spi.ImageName.String(),
				Mem:   float64(spi.WorkingSetSize),
				Count: 1,
				PID:   pid,
			}
			if previous, seen := p.prev[pid]; seen && measurable && cpuTime >= previous {
				// NT kernel/user times count in 100 nanosecond units, and the share
				// is of the whole machine: a program on one core of sixteen
				// busy ones is at 6%, not 100%.
				used := float64(cpuTime-previous) / 1e7
				proc.CPU = clampPercent(100 * used / elapsed / p.cores)
			}
			out = append(out, proc)
		}
		if spi.NextEntryOffset == 0 {
			break
		}
		offset += uintptr(spi.NextEntryOffset)
	}

	// Evict exited PIDs from the cached path map so it never grows unbounded.
	for pid := range p.paths {
		if _, alive := next[pid]; !alive {
			delete(p.paths, pid)
		}
	}

	p.prev, p.at = next, now
	return out
}

// fillPaths resolves executable paths only for the merged top rows shown in the
// dashboard/detail view, caching results by PID across samples.
func (p *processSampler) fillPaths(procs []core.Process) {
	if len(procs) == 0 {
		return
	}
	if p.paths == nil {
		p.paths = make(map[uint32]string, len(procs))
	}
	for i := range procs {
		if procs[i].Path != "" || procs[i].PID == 0 {
			continue
		}
		if cached, ok := p.paths[procs[i].PID]; ok {
			procs[i].Path = cached
			continue
		}
		path := p.lookupImagePath(procs[i].PID)
		p.paths[procs[i].PID] = path
		procs[i].Path = path
	}
}

func (p *processSampler) querySystemProcesses() ([]byte, bool) {
	if len(p.buf) < initialSysProcBuf {
		p.buf = make([]byte, initialSysProcBuf)
	}
	for attempt := 0; attempt < 6; attempt++ {
		var retLen uint32
		err := windows.NtQuerySystemInformation(
			windows.SystemProcessInformation,
			unsafe.Pointer(&p.buf[0]),
			uint32(len(p.buf)),
			&retLen,
		)
		if err == nil {
			if retLen == 0 || int(retLen) > len(p.buf) {
				return p.buf, true
			}
			return p.buf[:retLen], true
		}
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			return nil, false
		}
		need := int(retLen) + 32*1024
		if need <= len(p.buf) {
			need = len(p.buf) * 2
		}
		p.buf = make([]byte, need)
	}
	return nil, false
}

func (p *processSampler) lookupImagePath(pid uint32) string {
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if handle == 0 {
		handle, _, _ = procOpenProcess.Call(processQueryInformation, 0, uintptr(pid))
		if handle == 0 {
			return ""
		}
	}
	defer procCloseHandle.Call(handle)

	size := uint32(len(p.pathBuf))
	if ok, _, _ := procQueryFullProcessImageNameW.Call(handle, 0,
		uintptr(unsafe.Pointer(&p.pathBuf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 || size == 0 {
		return ""
	}
	return syscall.UTF16ToString(p.pathBuf[:size])
}

func closeHandle(handle uintptr) {
	procCloseHandle.Call(handle)
}

// processImagePath returns the full executable path for an opened process
// handle, or "" when Windows refuses to disclose it.
func processImagePath(handle uintptr) string {
	var buf [1024]uint16
	size := uint32(len(buf))
	if ok, _, _ := procQueryFullProcessImageNameW.Call(handle, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 || size == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

func filetimeTicks(ft syscall.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}
