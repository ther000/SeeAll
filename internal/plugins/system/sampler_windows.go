//go:build windows

package system

import (
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"seeall/internal/core"
)

// Windows sampling through kernel32 and pdh, with no cgo: GetSystemTimes for
// the processor, GlobalMemoryStatusEx for memory, GetSystemPowerStatus for the
// battery, GetTickCount64 for the uptime, and the performance counters for the
// network's rates, the graphics processor's load and memory, the clock the
// processor is running at and the thermal zones' temperatures.

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

var (
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procGetTickCount64       = kernel32.NewProc("GetTickCount64")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// missingCard is what the page says when the card the settings name is not in
// the machine any more.
const missingCard = "找不到这张显卡"

type sampler struct {
	prevIdle  uint64
	prevTotal uint64
	cpu       float64
	havePrev  bool

	// inv is what the machine is: read once, since a processor's name and the
	// Windows release do not change while the program runs.
	inv inventory

	// perf holds the counters kernel32 does not have: the network's rates, the
	// graphics processor's load and memory, the processor's clock and the
	// thermal zones. Its counters are collected once on init so that the first
	// sample has a rate to report.
	perf      *pdhQuery
	netRx     *pdhCounter
	netTx     *pdhCounter
	diskRead  *pdhCounter
	diskWrite *pdhCounter
	gpuUtil   *pdhCounter
	vram      *pdhCounter
	cpuClock  *pdhCounter
	thermal   *pdhCounter

	// procs lists the programs running and remembers what they had used at
	// the previous sample, which is what turns their processor time into a
	// share.
	procs processSampler

	// Cached slower-changing metadata (fixed volumes, active link/IP/proxy) so
	// hidden/mini background ticks avoid enumerating every drive and adapter
	// every two seconds.
	metaAt        time.Time
	volAt         time.Time
	cachedVolumes []core.Volume
	cachedNetKind string
	cachedNetIP   string
	cachedNetProx string

	// gpuKey is the card the settings ask for and gpu the card that turned out
	// to be it. The counters are read per adapter, so every sample has to know
	// which one the page is about; the answer is kept until the setting
	// changes, because enumerating the cards costs more than a sample.
	gpuKey   string
	gpu      gpuAdapter
	gpuFound bool
	resolved bool
	nvml     nvmlClient
	adl      adlClient

	// logf records what the page cannot say: a counter the machine does not
	// have is a reading missing from a page that otherwise looks fine, and
	// nothing else would ever mention it.
	logf func(format string, args ...any)
	// said keeps the problems already written, so that one that lasts is
	// written once.
	said map[string]bool
	// inited is whether init has run, so that a poll before Start reads what
	// the registry says rather than an empty machine.
	inited bool
}

func (s *sampler) init() {
	if s.inited {
		return
	}
	s.inited = true
	s.inv = readInventory()
	s.procs.cores = float64(runtime.NumCPU())
	s.sampleCPU()
	s.initPerf()
}

func (s *sampler) close() {
	s.nvml.close()
	s.nvml.tried = false
	s.adl.close()
	s.adl.tried = false
	if s.perf != nil {
		s.perf.close()
		s.perf = nil
	}
	s.procs.release()
	s.inited = false
}

// releaseIdle drops temporary buffers only needed while the full dashboard is
// visible (such as the NtQuerySystemInformation snapshot buffer).
func (s *sampler) releaseIdle() {
	s.procs.release()
}

// onResume clears pre-sleep baselines so the first post-wake sample does not
// report synthetic CPU/network spikes or stale network adapter metadata.
func (s *sampler) onResume() {
	s.havePrev = false
	s.cpu = 0
	s.metaAt = time.Time{}
	s.volAt = time.Time{}
	s.procs.release()
	if s.inited {
		s.sampleCPU()
		if s.perf != nil {
			s.perf.refresh()
		}
	}
}

// fillProcessPaths resolves executable paths only for the top merged rows.
func (s *sampler) fillProcessPaths(procs []core.Process) {
	s.procs.fillPaths(procs)
}

// initPerf opens the performance counters and takes the first reading of each
// rate counter, which PDH needs before it can report a rate.
func (s *sampler) initPerf() {
	q := openQuery()
	if q == nil {
		s.log("system: 打不开性能计数器，网络与显卡读数都不会有")
		return
	}
	// Every interface is summed, so the rates cover the machine rather than
	// one adapter the user may not be using.
	if q.addEnglish(`\Network Interface(*)\Bytes Received/sec`, true) {
		s.netRx = q.counters[len(q.counters)-1]
	} else {
		s.log("system: 没有网络计数器，下载速率不会有")
	}
	if q.addEnglish(`\Network Interface(*)\Bytes Sent/sec`, true) {
		s.netTx = q.counters[len(q.counters)-1]
	} else {
		s.log("system: 没有网络计数器，上传速率不会有")
	}
	if q.addEnglish(gpuEnginePath, true) {
		s.gpuUtil = q.counters[len(q.counters)-1]
	} else {
		s.log("system: 没有 GPU 引擎计数器，占用不会有")
	}
	if q.addEnglish(gpuMemoryPath, true) {
		s.vram = q.counters[len(q.counters)-1]
	} else {
		s.log("system: 没有显存计数器，显存不会有")
	}
	if q.addEnglish(cpuClockPath, false) {
		s.cpuClock = q.counters[len(q.counters)-1]
	} else {
		s.log("system: 没有 CPU 频率计数器，频率标签不会有")
	}
	if q.addEnglish(thermalPath, true) {
		s.thermal = q.counters[len(q.counters)-1]
	} else {
		s.log("system: 没有温度计数器，温度读数不会出现")
	}
	if q.addEnglish(`\PhysicalDisk(_Total)\Disk Read Bytes/sec`, false) {
		s.diskRead = q.counters[len(q.counters)-1]
	}
	if q.addEnglish(`\PhysicalDisk(_Total)\Disk Write Bytes/sec`, false) {
		s.diskWrite = q.counters[len(q.counters)-1]
	}
	if len(q.counters) == 0 {
		q.close()
		s.log("system: 一个性能计数器都没有，网络和显卡读数都会缺")
		return
	}
	s.perf = q
	q.refresh()
}

// sampleCPU reads the processor's total and idle time since boot, and turns
// the difference from the last call into a load percentage.
func (s *sampler) sampleCPU() {
	var idle, kernel, user syscall.Filetime
	if ok, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	); ok == 0 {
		return
	}
	idleT := filetimeTicks(idle)
	kernelT := filetimeTicks(kernel)
	userT := filetimeTicks(user)
	// Kernel time includes idle time.
	total := kernelT + userT
	if !s.havePrev {
		s.prevIdle, s.prevTotal, s.havePrev = idleT, total, true
		return
	}
	dIdle := idleT - s.prevIdle
	dTotal := total - s.prevTotal
	s.prevIdle, s.prevTotal = idleT, total
	if dTotal == 0 {
		return
	}
	s.cpu = float64(dTotal-dIdle) * 100 / float64(dTotal)
	if s.cpu < 0 {
		s.cpu = 0
	} else if s.cpu > 100 {
		s.cpu = 100
	}
}

// sample reads the machine including its process table.
func (s *sampler) sample(gpuKey string) metrics {
	return s.sampleWith(gpuKey, true)
}

// sampleWith reads the machine, optionally skipping process enumeration,
// live battery wattage, full volume/SMART temperature IOCTLs, and NVML polling
// when the full dashboard is hidden to keep background cost minimal.
func (s *sampler) sampleWith(gpuKey string, includeProcs bool) metrics {
	// A poll that arrives before Start still gets a whole page: what the
	// machine is, and the counters, are read on the first sample either way.
	s.init()
	s.sampleCPU()
	m := metrics{
		Hostname:       s.inv.Hostname,
		Platform:       s.inv.Platform,
		CPUPercent:     s.cpu,
		CPUName:        s.inv.CPUName,
		Threads:        runtime.NumCPU(),
		OSName:         s.inv.OSName,
		BatteryMinutes: -1,
	}

	var mem memoryStatusEx
	mem.Length = uint32(unsafe.Sizeof(mem))
	if ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&mem))); ok != 0 {
		m.MemTotal = float64(mem.TotalPhys)
		m.MemUsed = float64(mem.TotalPhys - mem.AvailPhys)
		m.MemUsedPercent = float64(mem.MemoryLoad)
	}

	var power systemPowerStatus
	if ok, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&power))); ok != 0 {
		// 255 means the machine has no battery, as a desktop.
		if power.BatteryLifePercent != 255 {
			m.HasBattery = true
			m.BatteryPercent = float64(power.BatteryLifePercent)
			m.Charging = power.ACLineStatus == 1
			if power.BatteryLifeTime != 0xFFFFFFFF {
				m.BatteryMinutes = int(power.BatteryLifeTime / 60)
			}
			// The wear and cycle count are properties of the battery, read once
			// when the program started; live power rate is only shown on the
			// full dashboard/detail view, so skip opening the battery device
			// handle while hidden or in mini mode.
			m.HasBatteryHealth, m.BatteryHealth = s.inv.HasBatteryHealth, s.inv.BatteryHealth
			m.BatteryCycles = s.inv.BatteryCycles
			if includeProcs && s.inv.BatteryPath != "" && !s.inv.BatteryRelative {
				m.BatteryPowerW, m.HasBatteryPower = batteryPowerW(s.inv.BatteryPath)
			}
		}
	}

	if ticks, _, _ := procGetTickCount64.Call(); ticks != 0 {
		m.Uptime = time.Duration(ticks) * time.Millisecond
	}

	// Free space moves, so it is read every sample via the pre-encoded UTF-16
	// drive path (volume label is cached once at init).
	if free, total, ok := volumeFreeTotal(s.inv.DriveUTF16); ok {
		m.HasDisk, m.DiskFree, m.DiskTotal = true, free, total
		m.DiskDrive, m.DiskLabel = s.inv.Drive, s.inv.DriveLabel
		s.sayClear("disk")
	} else {
		s.sayOnce("disk", "system: 读不到 %s 的剩余空间，可用空间读数不会出现", s.inv.Drive)
	}
	now := time.Now()
	if shouldRefreshMeta(s.metaAt, now, includeProcs) {
		s.cachedNetKind, s.cachedNetIP, s.cachedNetProx = netStatus()
		s.metaAt = now
	}
	if shouldRefreshVolumes(s.volAt, now, includeProcs) {
		s.cachedVolumes = fixedVolumes()
		s.volAt = now
	}
	m.Volumes = s.cachedVolumes
	if t, ok := primaryDiskTemp(m.Volumes, m.DiskDrive); ok {
		m.HasDiskTemp, m.DiskTempC = true, t
	}
	m.NetKind, m.NetIP, m.NetProxy = s.cachedNetKind, s.cachedNetIP, s.cachedNetProx

	// The card is resolved whether or not the counters opened: a choice the
	// machine cannot honour is worth saying even when nothing can be counted.
	card, found := s.adapter(gpuKey)
	var pidGPU map[uint32]float64
	if s.perf != nil && s.perf.refresh() {
		net := s.sampleNet()
		m.NetRxRate, m.NetTxRate = net[0], net[1]
		s.sampleDiskIO(&m)
		s.sampleClock(&m)
		s.sampleTemp(&m)
		// Sample GPU after thermal zones so we know whether NVML is needed as a
		// fallback temperature source when the full dashboard is closed.
		pidGPU = s.sampleGPU(&m, card, found, gpuKey, includeProcs || !m.HasTemp, includeProcs)
	} else if !found && gpuKey != "" && gpuKey != gpuAuto {
		m.GPUProblem = missingCard
	}

	// The program list is only needed while the panel is shown; skipping
	// NtQuerySystemInformation while hidden keeps idle overhead tiny.
	if includeProcs {
		procs := s.procs.sample(now)
		if len(pidGPU) > 0 {
			for i := range procs {
				if g := pidGPU[procs[i].PID]; g > 0 {
					procs[i].GPU = clampPercent(g)
				}
			}
		}
		m.Processes = procs
	}
	return m
}

// sampleNet reads the network's byte rates without allocating per-instance strings.
func (s *sampler) sampleNet() [2]float64 {
	var net [2]float64
	// Every interface is summed, adapters the user is not using included: the
	// panel answers "how fast is this machine talking", not "how fast is one
	// adapter". A disconnected adapter reports nothing.
	s.perf.forEachInstance(s.netRx, func(_ []uint16, value float64) {
		net[0] += value
	})
	s.perf.forEachInstance(s.netTx, func(_ []uint16, value float64) {
		net[1] += value
	})
	return net
}

// sampleDiskIO reads total physical disk read and write throughput.
func (s *sampler) sampleDiskIO(m *metrics) {
	rd, okR := s.perf.value(s.diskRead)
	wr, okW := s.perf.value(s.diskWrite)
	if !okR && !okW {
		return
	}
	if rd < 0 {
		rd = 0
	}
	if wr < 0 {
		wr = 0
	}
	m.HasDiskIO = true
	m.DiskReadRate, m.DiskWriteRate = rd, wr
}

// sampleGPU fills the graphics numbers for the card the settings name. When
// collectPerPID is true, it also aggregates per-PID utilization for that card.
func (s *sampler) sampleGPU(m *metrics, card gpuAdapter, found bool, gpuKey string, sampleNVML, collectPerPID bool) map[uint32]float64 {
	if !found && gpuKey != "" && gpuKey != gpuAuto {
		// The user picked a card this machine no longer has. Saying so is
		// better than quietly counting another one.
		m.GPUProblem = missingCard
		return nil
	}
	// The name the settings row uses, so that the page and the row it comes
	// from call the card the same thing: the driver's full string has the
	// vendor word and the trademark marks in it.
	m.GPUName = shortGPUName(card.Name)
	if m.GPUName == "" {
		// No card could be enumerated: the counters are still there, and the
		// machine's graphics are worth showing without naming them.
		m.GPUName = gpuPlaceholderName
	}

	// The engines of a graphics processor each report their own utilization,
	// and Task Manager's number is their sum. Another adapter's engines are
	// another card's work.
	var busy float64
	var pidGPU map[uint32]float64
	s.perf.forEachInstance(s.gpuUtil, func(name []uint16, value float64) {
		if !card.isOursUTF16(name) {
			return
		}
		busy += value
		if collectPerPID && value > 0 {
			if pid, ok := parsePIDUTF16(name); ok {
				if pidGPU == nil {
					pidGPU = make(map[uint32]float64, 16)
				}
				pidGPU[pid] += value
			}
		}
	})
	m.GPUPercent = clampPercent(busy)

	// A virtual display adapter sits beside the real one and reports nothing,
	// so the card's own memory is read rather than the largest of them all.
	s.perf.forEachInstance(s.vram, func(name []uint16, value float64) {
		if card.isOursUTF16(name) && value > m.VRAMUsed {
			m.VRAMUsed = value
		}
	})
	m.VRAMTotal = card.Memory
	m.HasGPU = true

	if sampleNVML {
		if nv, ok := s.nvml.sample(card); ok {
			m.HasGPUTemp, m.GPUTempC = nv.HasTemp, nv.TempC
			m.HasGPUPower, m.GPUPowerW = nv.HasPower, nv.PowerW
			m.HasGPUFan, m.GPUFanPct = nv.HasFan, nv.FanPct
		} else if amd, ok := s.adl.sample(card); ok {
			m.HasGPUTemp, m.GPUTempC = amd.HasTemp, amd.TempC
			m.HasGPUPower, m.GPUPowerW = amd.HasPower, amd.PowerW
			m.HasGPUFan, m.GPUFanPct = amd.HasFan, amd.FanPct
		}
	}
	return pidGPU
}

// primaryDiskTemp prefers the system drive's temperature and falls back to the
// hottest fixed volume that reported a valid sensor reading.
func primaryDiskTemp(vols []core.Volume, sysDrive string) (float64, bool) {
	var hottest float64
	found := false
	for _, v := range vols {
		if !v.HasTemp {
			continue
		}
		if sysDrive != "" && v.Drive == sysDrive {
			return v.TempC, true
		}
		if !found || v.TempC > hottest {
			hottest, found = v.TempC, true
		}
	}
	return hottest, found
}

// adapter resolves the card the page reports on: the one the settings name, or
// the largest when they ask for automatic. A machine whose cards cannot be
// enumerated resolves to none, and the counters are then read for the machine
// as a whole.
func (s *sampler) adapter(key string) (gpuAdapter, bool) {
	if key == "" {
		key = gpuAuto
	}
	if s.resolved && s.gpuKey == key {
		return s.gpu, s.gpuFound
	}
	cards := graphicsAdapters()
	var chosen gpuAdapter
	found := false
	if key != gpuAuto {
		chosen, found = findAdapter(cards, key)
		if !found {
			// The list was read once; a card that was plugged in or switched
			// back on since is worth finding, and finding out it is really
			// gone is worth a second look too.
			chosen, found = findAdapter(refreshAdapters(), key)
		}
	}
	if !found && key == gpuAuto {
		for _, c := range cards {
			if !found || c.Memory > chosen.Memory {
				chosen, found = c, true
			}
		}
	}
	s.gpuKey, s.gpu, s.gpuFound, s.resolved = key, chosen, found, true
	return chosen, found
}

// shouldRefreshMeta decides when to re-query active network adapter/proxy
// metadata: every 8s while visible, and every 60s when hidden or in mini mode.
func shouldRefreshMeta(last, now time.Time, visible bool) bool {
	if last.IsZero() {
		return true
	}
	interval := 60 * time.Second
	if visible {
		interval = 8 * time.Second
	}
	return now.Sub(last) >= interval
}

// shouldRefreshVolumes decides when to enumerate all fixed volumes and issue
// storage temperature IOCTLs: only while the full dashboard is visible (every
// 15s) so hidden ticks never wake sleeping disks.
func shouldRefreshVolumes(last, now time.Time, visible bool) bool {
	if !visible {
		return false
	}
	if last.IsZero() {
		return true
	}
	return now.Sub(last) >= 15*time.Second
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "本机"
	}
	return name
}

// findAdapter looks a card up by the key the settings hold.
func findAdapter(cards []gpuAdapter, key string) (gpuAdapter, bool) {
	for _, c := range cards {
		if c.Key == key {
			return c, true
		}
	}
	return gpuAdapter{}, false
}
