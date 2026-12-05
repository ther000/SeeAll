package servers

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"seeall/internal/core"
)

// probeCommand is a single POSIX-sh read-only command that collects Linux CPU,
// memory, load average, core count, uptime, network counters, local disk usage,
// and OS metadata in one SSH exec round-trip. Works under sh/bash/zsh/csh/tcsh
// login shells on Debian/Ubuntu/RHEL/Alpine/BusyBox/OpenWrt/Synology without
// installing any remote agent.
const probeCommand = `sh -c 'LC_ALL=C; export LC_ALL; echo "---STAT---"; head -n 1 /proc/stat 2>/dev/null; echo "---MEM---"; grep -E "^(MemTotal|MemFree|MemAvailable|Buffers|Cached|SReclaimable|SwapTotal|SwapFree):" /proc/meminfo 2>/dev/null; echo "---LOAD---"; cat /proc/loadavg 2>/dev/null; echo "---NPROC---"; grep -c "^processor" /proc/cpuinfo 2>/dev/null; echo "---UP---"; cat /proc/uptime 2>/dev/null; echo "---NET---"; cat /proc/net/dev 2>/dev/null; echo "---DF---"; df -P -l -k 2>/dev/null || df -P -k 2>/dev/null || df -k 2>/dev/null; echo "---OS---"; uname -n 2>/dev/null; uname -r 2>/dev/null; true'`

// initialProbeCommand performs two /proc/stat + /proc/net/dev + /proc/uptime
// reads separated by ~300ms (or 1s on BusyBox without fractional sleep) on the
// very first connection so the first UI frame already shows accurate live CPU%
// and network throughput.
const initialProbeCommand = `sh -c 'LC_ALL=C; export LC_ALL; echo "---UP0---"; cat /proc/uptime 2>/dev/null; echo "---STAT0---"; head -n 1 /proc/stat 2>/dev/null; echo "---NET0---"; cat /proc/net/dev 2>/dev/null; sleep 0.3 2>/dev/null || sleep 1; echo "---STAT---"; head -n 1 /proc/stat 2>/dev/null; echo "---MEM---"; grep -E "^(MemTotal|MemFree|MemAvailable|Buffers|Cached|SReclaimable|SwapTotal|SwapFree):" /proc/meminfo 2>/dev/null; echo "---LOAD---"; cat /proc/loadavg 2>/dev/null; echo "---NPROC---"; grep -c "^processor" /proc/cpuinfo 2>/dev/null; echo "---UP---"; cat /proc/uptime 2>/dev/null; echo "---NET---"; cat /proc/net/dev 2>/dev/null; echo "---DF---"; df -P -l -k 2>/dev/null || df -P -k 2>/dev/null || df -k 2>/dev/null; echo "---OS---"; uname -n 2>/dev/null; uname -r 2>/dev/null; true'`

type cpuCounters struct {
	total uint64
	idle  uint64
	valid bool
}

type netCounters struct {
	rxBytes uint64
	txBytes uint64
	iface   string
	valid   bool
}

type rawSample struct {
	at        time.Time
	up0Secs   float64
	upSecs    float64
	stat0     cpuCounters
	stat      cpuCounters
	net0      netCounters
	net       netCounters
	memTotal  float64
	memAvail  float64
	memUsed   float64
	swapTotal float64
	swapUsed  float64
	load1     float64
	load5     float64
	load15    float64
	cores     int
	uptime    time.Duration
	disks     []core.ServerDisk
	hostname  string
	kernel    string
}

type prevCounters struct {
	at   time.Time
	cpu  cpuCounters
	net  netCounters
	init bool
}

// parseProbeOutput parses the sectioned stdout of probeCommand or
// initialProbeCommand into a structured rawSample.
func parseProbeOutput(out string, at time.Time) rawSample {
	sections := map[string][]string{}
	current := ""
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.HasPrefix(line, "---") && strings.HasSuffix(line, "---") && len(line) > 6 {
			current = strings.TrimSuffix(strings.TrimPrefix(line, "---"), "---")
			continue
		}
		if current != "" {
			sections[current] = append(sections[current], line)
		}
	}

	s := rawSample{at: at}
	if lines := sections["UP0"]; len(lines) > 0 {
		s.up0Secs = parseProcUptimeSecs(lines[0])
	}
	if lines := sections["STAT0"]; len(lines) > 0 {
		s.stat0 = parseProcStat(lines[0])
	}
	if lines := sections["STAT"]; len(lines) > 0 {
		s.stat = parseProcStat(lines[0])
	}
	if lines := sections["NET0"]; len(lines) > 0 {
		s.net0 = parseProcNetDev(lines)
	}
	if lines := sections["NET"]; len(lines) > 0 {
		s.net = parseProcNetDev(lines)
	}
	s.memTotal, s.memAvail, s.memUsed, s.swapTotal, s.swapUsed = parseProcMemInfo(sections["MEM"])
	if lines := sections["LOAD"]; len(lines) > 0 {
		s.load1, s.load5, s.load15 = parseProcLoadAvg(lines[0])
	}
	if lines := sections["NPROC"]; len(lines) > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(lines[0])); err == nil && n > 0 {
			s.cores = n
		}
	}
	if lines := sections["UP"]; len(lines) > 0 {
		s.upSecs = parseProcUptimeSecs(lines[0])
		if s.upSecs > 0 {
			s.uptime = time.Duration(s.upSecs * float64(time.Second))
		}
	}
	s.disks = parseDFPosix(sections["DF"])
	if lines := sections["OS"]; len(lines) > 0 {
		s.hostname = strings.TrimSpace(lines[0])
		if len(lines) > 1 {
			s.kernel = strings.TrimSpace(lines[1])
		}
	}
	return s
}

// buildServerSample combines rawSample with optional previous counters to compute
// delta CPU% and network byte rates, returning the updated Server state and
// counters for the next poll.
func buildServerSample(t Target, raw rawSample, prev prevCounters, rttMs int, history []float64) (core.Server, prevCounters) {
	srv := core.Server{
		Name:       t.Name,
		Target:     t.Raw,
		Addr:       t.Addr(),
		Hostname:   raw.hostname,
		Kernel:     raw.kernel,
		Online:     true,
		RTTMs:      rttMs,
		Cores:      raw.cores,
		Load1:      raw.load1,
		Load5:      raw.load5,
		Load15:     raw.load15,
		MemUsed:    raw.memUsed,
		MemTotal:   raw.memTotal,
		MemAvail:   raw.memAvail,
		SwapUsed:   raw.swapUsed,
		SwapTotal:  raw.swapTotal,
		NetRxTotal: float64(raw.net.rxBytes),
		NetTxTotal: float64(raw.net.txBytes),
		NetIface:   raw.net.iface,
		Uptime:     raw.uptime,
		Disks:      raw.disks,
		At:         raw.at,
	}

	// CPU delta: prefer previous poll; fall back to in-command STAT0 on first poll.
	if raw.stat.valid {
		if prev.init && prev.cpu.valid {
			if pct, ok := cpuDeltaPercent(prev.cpu, raw.stat); ok {
				srv.CPU = pct
				srv.HasCPU = true
			}
		} else if raw.stat0.valid {
			if pct, ok := cpuDeltaPercent(raw.stat0, raw.stat); ok {
				srv.CPU = pct
				srv.HasCPU = true
			}
		}
	}

	// Network rate delta: prefer previous poll; fall back to NET0 using measured
	// /proc/uptime elapsed seconds so BusyBox `sleep 1` fallback stays accurate.
	if raw.net.valid {
		if prev.init && prev.net.valid {
			dt := raw.at.Sub(prev.at).Seconds()
			if dt > 0.05 && raw.net.rxBytes >= prev.net.rxBytes && raw.net.txBytes >= prev.net.txBytes {
				srv.NetRxRate = float64(raw.net.rxBytes-prev.net.rxBytes) / dt
				srv.NetTxRate = float64(raw.net.txBytes-prev.net.txBytes) / dt
				srv.HasNetRate = true
			}
		} else if raw.net0.valid {
			dt := 0.3
			if raw.up0Secs > 0 && raw.upSecs > raw.up0Secs {
				if measured := raw.upSecs - raw.up0Secs; measured >= 0.05 && measured <= 5.0 {
					dt = measured
				}
			}
			if raw.net.rxBytes >= raw.net0.rxBytes && raw.net.txBytes >= raw.net0.txBytes {
				srv.NetRxRate = float64(raw.net.rxBytes-raw.net0.rxBytes) / dt
				srv.NetTxRate = float64(raw.net.txBytes-raw.net0.txBytes) / dt
				srv.HasNetRate = true
			}
		}
	}

	if srv.HasCPU {
		nextHist := make([]float64, 0, len(history)+1)
		nextHist = append(nextHist, history...)
		nextHist = append(nextHist, srv.CPU)
		if len(nextHist) > 60 {
			nextHist = nextHist[len(nextHist)-60:]
		}
		srv.CPUHistory = nextHist
	} else if len(history) > 0 {
		cp := make([]float64, len(history))
		copy(cp, history)
		srv.CPUHistory = cp
	}

	nextPrev := prevCounters{
		at:   raw.at,
		cpu:  raw.stat,
		net:  raw.net,
		init: raw.stat.valid || raw.net.valid,
	}
	return srv, nextPrev
}

func parseFiniteNonNeg(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	return v, true
}

// parseProcStat parses the aggregate "cpu ..." line from /proc/stat:
// cpu user nice system idle iowait irq softirq steal [guest guest_nice]
func parseProcStat(line string) cpuCounters {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuCounters{}
	}
	var vals []uint64
	for _, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			break
		}
		vals = append(vals, v)
	}
	if len(vals) < 4 {
		return cpuCounters{}
	}
	// Columns 8 and 9 (guest, guest_nice) are already included in user/nice on Linux.
	limit := len(vals)
	if limit > 8 {
		limit = 8
	}
	var total uint64
	for i := 0; i < limit; i++ {
		total += vals[i]
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}
	return cpuCounters{total: total, idle: idle, valid: total > 0}
}

func cpuDeltaPercent(a, b cpuCounters) (float64, bool) {
	if !a.valid || !b.valid || b.total <= a.total {
		return 0, false
	}
	dTotal := b.total - a.total
	var dIdle uint64
	if b.idle >= a.idle {
		dIdle = b.idle - a.idle
	}
	if dIdle > dTotal {
		dIdle = dTotal
	}
	pct := 100.0 * float64(dTotal-dIdle) / float64(dTotal)
	if math.IsNaN(pct) || math.IsInf(pct, 0) {
		return 0, false
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct, true
}

// parseProcMemInfo parses /proc/meminfo (values in KiB) and returns bytes.
func parseProcMemInfo(lines []string) (total, avail, used, swapTotal, swapUsed float64) {
	kv := map[string]float64{}
	for _, line := range lines {
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		fields := strings.Fields(line[colon+1:])
		if len(fields) == 0 {
			continue
		}
		v, ok := parseFiniteNonNeg(fields[0])
		if !ok {
			continue
		}
		kv[key] = v * 1024
	}
	total = kv["MemTotal"]
	if a, ok := kv["MemAvailable"]; ok {
		avail = a
	} else {
		avail = kv["MemFree"] + kv["Buffers"] + kv["Cached"] + kv["SReclaimable"]
	}
	if avail > total {
		avail = total
	}
	used = math.Max(0, total-avail)
	swapTotal = kv["SwapTotal"]
	swapFree := kv["SwapFree"]
	if swapFree > swapTotal {
		swapFree = swapTotal
	}
	swapUsed = math.Max(0, swapTotal-swapFree)
	return total, avail, used, swapTotal, swapUsed
}

func parseProcLoadAvg(line string) (l1, l5, l15 float64) {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return 0, 0, 0
	}
	l1, _ = parseFiniteNonNeg(fields[0])
	l5, _ = parseFiniteNonNeg(fields[1])
	l15, _ = parseFiniteNonNeg(fields[2])
	return l1, l5, l15
}

func parseProcUptimeSecs(line string) float64 {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return 0
	}
	secs, ok := parseFiniteNonNeg(fields[0])
	if !ok {
		return 0
	}
	return secs
}

type ifaceStat struct {
	name    string
	rx      uint64
	tx      uint64
	virtual bool
}

// parseProcNetDev sums network Rx/Tx bytes from /proc/net/dev.
// On Docker hosts it ignores veth/docker/bridge virtual interfaces when real
// physical/cloud interfaces exist so container traffic is not double-counted.
func parseProcNetDev(lines []string) netCounters {
	var all []ifaceStat
	var primary []ifaceStat
	for _, line := range lines {
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:colon])
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 10 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		st := ifaceStat{name: name, rx: rx, tx: tx, virtual: isVirtualIface(name)}
		all = append(all, st)
		if !st.virtual {
			primary = append(primary, st)
		}
	}
	chosen := primary
	if len(chosen) == 0 {
		chosen = all
	}
	if len(chosen) == 0 {
		return netCounters{}
	}
	var out netCounters
	var topBytes uint64
	for _, st := range chosen {
		out.rxBytes += st.rx
		out.txBytes += st.tx
		if sum := st.rx + st.tx; out.iface == "" || sum > topBytes {
			topBytes = sum
			out.iface = st.name
		}
	}
	out.valid = true
	return out
}

func isVirtualIface(name string) bool {
	lower := strings.ToLower(name)
	for _, pfx := range []string{
		"lo", "docker", "veth", "br-", "virbr", "cni", "flannel", "cali", "kube", "tun", "tap", "wg", "tailscale",
	} {
		if lower == pfx || strings.HasPrefix(lower, pfx) {
			return true
		}
	}
	return false
}

// parseDFPosix parses POSIX `df -P -k` (or wrapped `df -k`) output (1024-byte
// blocks) and keeps real filesystems, deduplicating bind mounts and putting "/"
// first.
func parseDFPosix(lines []string) []core.ServerDisk {
	byFS := map[string]core.ServerDisk{}
	pendingFS := ""

	for i, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || (i == 0 && strings.HasPrefix(strings.ToLower(line), "filesystem")) {
			pendingFS = ""
			continue
		}
		fields := strings.Fields(line)
		// Handle non-POSIX `df -k` line wrap where long device name sits alone.
		if len(fields) == 1 {
			pendingFS = fields[0]
			continue
		}
		if pendingFS != "" && len(fields) >= 5 {
			if _, ok := parseFiniteNonNeg(fields[0]); ok {
				fields = append([]string{pendingFS}, fields...)
			}
			pendingFS = ""
		} else {
			pendingFS = ""
		}
		if len(fields) < 6 {
			continue
		}
		fs := fields[0]
		totalK, ok1 := parseFiniteNonNeg(fields[1])
		usedK, ok2 := parseFiniteNonNeg(fields[2])
		availK, ok3 := parseFiniteNonNeg(fields[3])
		if !ok1 || !ok2 || !ok3 || totalK <= 0 {
			continue
		}
		mount := strings.Join(fields[5:], " ")
		if skipMount(fs, mount) {
			continue
		}
		d := core.ServerDisk{
			Mount: mount,
			FS:    fs,
			Total: totalK * 1024,
			Used:  usedK * 1024,
			Free:  availK * 1024,
		}
		if prev, exists := byFS[fs]; exists {
			if prev.Mount == "/" || (d.Mount != "/" && len(prev.Mount) <= len(d.Mount)) {
				continue
			}
		}
		byFS[fs] = d
	}

	out := make([]core.ServerDisk, 0, len(byFS))
	for _, d := range byFS {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mount == "/" {
			return true
		}
		if out[j].Mount == "/" {
			return false
		}
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Mount < out[j].Mount
	})
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func skipMount(fs, mount string) bool {
	lfs := strings.ToLower(fs)
	// Allow overlay when mounted as root "/" (Docker containers and OpenWrt).
	if lfs == "overlay" || strings.HasPrefix(lfs, "overlay") {
		return mount != "/"
	}
	for _, pfx := range []string{
		"tmpfs", "devtmpfs", "udev", "squashfs", "efivarfs",
		"shm", "proc", "sysfs", "cgroup", "nsfs", "none", "/dev/loop",
	} {
		if lfs == pfx || strings.HasPrefix(lfs, pfx) {
			return true
		}
	}
	for _, pfx := range []string{
		"/dev", "/proc", "/sys", "/run", "/snap", "/boot/efi",
		"/var/lib/docker", "/var/lib/containerd", "/var/lib/kubelet",
	} {
		if mount == pfx || strings.HasPrefix(mount, pfx+"/") {
			return true
		}
	}
	return false
}
