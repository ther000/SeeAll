package core

import (
	"fmt"
	"strings"
	"time"
)

// The dashboard needs two things a reading cannot say: the pills across its
// top, which describe the machine rather than measure it, and the list of
// programs behind the numbers. Both are part of the snapshot, so a plugin
// reports them the way it reports any other value and the panel does not know
// where they came from.

// Fact is one pill in the dashboard's header: a short label and the value it
// stands for.
type Fact struct {
	// Label names the fact ("已运行", "系统"). Empty when the value speaks
	// for itself, as a processor's name does.
	Label string
	// Value is the fact itself: "Ryzen 7 6800H", "2天2小时".
	Value string
}

// Text is how the dashboard writes a fact: the value alone, or the label and
// the value with one space between them.
func (f Fact) Text() string {
	if f.Label == "" {
		return f.Value
	}
	return f.Label + " " + f.Value
}

// Process is one program the machine runs.
type Process struct {
	// Name is what the program calls itself: "QQ", "Everything".
	Name string
	// Mem is its working set in bytes, which is what the dashboard sorts by.
	Mem float64
	// CPU is its share of the whole machine, in percent, as Task Manager
	// counts it: 100 means every core busy.
	CPU float64
	// GPU is its utilization share of the monitored graphics adapter, in percent.
	GPU float64
	// Count is how many OS processes were merged into this program row.
	Count int
	// PID is the process ID of the largest instance in the group.
	PID uint32
	// PIDs holds every OS process ID merged into this program row.
	PIDs []uint32
	// Path is the executable path of the primary instance, when readable.
	Path string
}

// Volume describes one fixed local drive's capacity, optional temperature, and
// optional NVMe SMART health metrics.
type Volume struct {
	Drive           string
	Label           string
	Free            float64
	Total           float64
	HasTemp         bool
	TempC           float64
	HasHealth       bool
	HealthPct       int
	WrittenBytes    float64
	PowerOnHours    uint64
	CriticalWarning uint8
}

// Peripheral describes one connected external device (such as a Bluetooth
// headset or mouse) for multi-device drill-down lists.
type Peripheral struct {
	Name          string
	Battery       int
	Link          string
	Detail        string
	Kind          string // optional device category such as "headphones"
	LeftBattery   int
	HasLeft       bool
	LeftCharging  bool
	RightBattery  int
	HasRight      bool
	RightCharging bool
	CaseBattery   int
	HasCase       bool
	CaseCharging  bool
}

// NetProbe is one latency probe result shown on the network detail page.
type NetProbe struct {
	Label  string
	Target string
	RTTMs  int
	OK     bool
}

// ListeningPort describes one local TCP socket in LISTEN state.
type ListeningPort struct {
	Port    uint16
	Address string
	PID     uint32
	Process string
}

// InboundSession describes one active inbound remote session to this host
// (SSH, RDP, or usbipd client connection).
type InboundSession struct {
	Proto   string // "SSH", "RDP", "usbipd"
	Remote  string
	User    string
	Port    uint16
	Process string
}

// SharedUSBDevice describes one USB device currently shared or attached via usbipd-win.
type SharedUSBDevice struct {
	BusID  string
	Device string
	State  string
}

// NetDiag bundles on-demand network diagnostics (proxy toggle state, gateway &
// public latency probes, inbound remote sessions, and active local TCP listeners)
// so the main 2-second sampler pays zero overhead when the network detail page is closed.
type NetDiag struct {
	ProxyEnabled   bool
	ProxyServer    string
	PublicIP       string
	PublicLocation string
	Probes         []NetProbe
	Inbound        []InboundSession
	SharedUSBs     []SharedUSBDevice
	Ports          []ListeningPort
	At             time.Time
}

// ServerDisk describes one mounted filesystem on a remote Linux host.
type ServerDisk struct {
	Mount string
	FS    string
	Used  float64
	Total float64
	Free  float64
}

// Server describes one remote Linux host monitored over SSH.
type Server struct {
	Name       string
	Target     string
	Addr       string
	Hostname   string
	Kernel     string
	Online     bool
	Err        string
	RTTMs      int
	Cores      int
	CPU        float64
	HasCPU     bool
	Load1      float64
	Load5      float64
	Load15     float64
	MemUsed    float64
	MemTotal   float64
	MemAvail   float64
	SwapUsed   float64
	SwapTotal  float64
	NetRxRate  float64
	NetTxRate  float64
	HasNetRate bool
	NetRxTotal float64
	NetTxTotal float64
	NetIface   string
	Uptime     time.Duration
	Disks      []ServerDisk
	CPUHistory []float64
	At         time.Time
}

// Container describes one local Docker container for the zero-presence Docker plugin.
type Container struct {
	ID       string
	Name     string
	Image    string
	State    string // running / exited / paused / restarting / created / dead
	Status   string
	ExitCode int
	HasExit  bool
	Ports    string
}

// AIModel describes one locally loaded LLM/inference model or runtime (Ollama / LM Studio / ComfyUI).
type AIModel struct {
	Engine       string
	Endpoint     string
	Name         string
	SizeBytes    float64
	VRAMBytes    float64
	ParamSize    string
	Quant        string
	CanUnload    bool
	QueueRunning int
	QueuePending int
	CanInterrupt bool
}

// AudioDevice describes one paired Bluetooth A2DP audio source (such as a phone)
// whose sound can be played through this computer's speakers.
type AudioDevice struct {
	ID         string
	Name       string
	Connected  bool
	Connecting bool
}

var protectedProcesses = map[string]bool{
	"system":             true,
	"registry":           true,
	"idle":               true,
	"smss":               true,
	"csrss":              true,
	"wininit":            true,
	"services":           true,
	"lsass":              true,
	"lsaiso":             true,
	"svchost":            true,
	"winlogon":           true,
	"dwm":                true,
	"fontdrvhost":        true,
	"explorer":           true,
	"memory compression": true,
	"seeall":             true,
	"windows 服务主进程":      true,
}

// IsProtectedProcess reports whether name refers to a critical OS/shell
// process or SeeAll itself, which must not be terminated from quick actions.
func IsProtectedProcess(name string) bool {
	s := strings.TrimSpace(name)
	if len(s) > 4 && strings.EqualFold(s[len(s)-4:], ".exe") {
		s = s[:len(s)-4]
	}
	return protectedProcesses[strings.ToLower(s)]
}

// FormatSpan writes how long something has lasted the way the dashboard's
// uptime pill does: "2天2小时", "5小时12分", "18分钟". It is not
// FormatDuration: "已运行 2天前" would say when the machine started, not how
// long it has been up.
func FormatSpan(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%d天%d小时", days, hours)
	case hours > 0:
		return fmt.Sprintf("%d小时%d分", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%d分钟", minutes)
	default:
		return fmt.Sprintf("%d秒", int(d.Seconds()))
	}
}
