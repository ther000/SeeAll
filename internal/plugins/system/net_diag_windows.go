//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"seeall/internal/core"
	"seeall/internal/weather"
)

var (
	wininet = syscall.NewLazyDLL("wininet.dll")
	dnsapi  = syscall.NewLazyDLL("dnsapi.dll")

	procInternetSetOptionW    = wininet.NewProc("InternetSetOptionW")
	procDnsFlushResolverCache = dnsapi.NewProc("DnsFlushResolverCache")
	procRegSetValueExW        = advapi32.NewProc("RegSetValueExW")
	procGetIpForwardTable   = iphlpapi.NewProc("GetIpForwardTable")
	procGetExtendedTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
	procIcmpCreateFile      = iphlpapi.NewProc("IcmpCreateFile")
	procIcmpCloseHandle     = iphlpapi.NewProc("IcmpCloseHandle")
	procIcmpSendEcho        = iphlpapi.NewProc("IcmpSendEcho")
)

const (
	internetOptionRefresh         = 37
	internetOptionSettingsChanged = 39

	regKeySetValue = 0x0002
	regTypeDword   = 4

	afInet                  = 2
	afInet6                 = 23
	tcpTableOwnerPidListner = 3
	errorInsufficientBuffer = 122
	ipSuccess               = 0
)

// SetSystemProxy enables or disables the Windows per-user system proxy in
// HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings and
// broadcasts the change via WinINet so browsers and apps pick it up immediately.
func SetSystemProxy(enable bool) error {
	server := strings.TrimSpace(regCurrentUserString(internetSettingsKey, "ProxyServer"))
	if enable && server == "" {
		return errors.New("尚未配置代理地址")
	}
	sub, err := syscall.UTF16PtrFromString(internetSettingsKey)
	if err != nil {
		return err
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(
		syscall.HKEY_CURRENT_USER,
		sub,
		0,
		syscall.KEY_QUERY_VALUE|regKeySetValue,
		&key,
	); err != nil {
		return fmt.Errorf("打开代理设置失败：%w", err)
	}
	defer syscall.RegCloseKey(key)

	valName, err := syscall.UTF16PtrFromString("ProxyEnable")
	if err != nil {
		return err
	}
	var val uint32
	if enable {
		val = 1
	}
	if r, _, _ := procRegSetValueExW.Call(
		uintptr(key),
		uintptr(unsafe.Pointer(valName)),
		0,
		regTypeDword,
		uintptr(unsafe.Pointer(&val)),
		4,
	); r != 0 {
		return fmt.Errorf("写入代理开关失败 (错误 %d)", r)
	}
	procInternetSetOptionW.Call(0, internetOptionSettingsChanged, 0, 0)
	procInternetSetOptionW.Call(0, internetOptionRefresh, 0, 0)
	return nil
}

// FlushDNS clears the Windows DNS client resolver cache via dnsapi.dll.
func FlushDNS() error {
	if err := procDnsFlushResolverCache.Find(); err != nil {
		return fmt.Errorf("当前系统不支持刷新 DNS：%w", err)
	}
	r, _, callErr := procDnsFlushResolverCache.Call()
	if r == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("刷新 DNS 缓存失败：%w", callErr)
		}
		return errors.New("刷新 DNS 缓存失败")
	}
	return nil
}

// CollectNetDiag gathers proxy settings, gateway & public ICMP latency probes,
// egress IP/location, and active local TCP listening ports. Intended to run on
// demand from a background goroutine when the network detail view opens or refreshes.
func CollectNetDiag() core.NetDiag {
	diag := core.NetDiag{
		ProxyEnabled: regCurrentUserDword(internetSettingsKey, "ProxyEnable") != 0,
		ProxyServer:  strings.TrimSpace(regCurrentUserString(internetSettingsKey, "ProxyServer")),
		At:           time.Now(),
	}

	gw := defaultGatewayIPv4()
	probes := make([]core.NetProbe, 0, 2)
	var gwProbe, pubProbe core.NetProbe
	var pubIP, pubLoc string
	var wg sync.WaitGroup
	if gw != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ms, ok := icmpPing(gw, 800)
			gwProbe = core.NetProbe{Label: "默认网关", Target: gw, RTTMs: ms, OK: ok}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ms, ok := icmpPing("223.5.5.5", 1200)
		target := "223.5.5.5"
		if !ok {
			if ms2, ok2 := icmpPing("1.1.1.1", 1000); ok2 {
				ms, ok, target = ms2, true, "1.1.1.1"
			}
		}
		if !ok {
			// Corporate firewalls and some TUN VPNs drop ICMP echo; fall back
			// to a quick TCP 443 handshake so reachability is still measured.
			if ms2, ok2 := tcpPing("223.5.5.5:443", 1200*time.Millisecond); ok2 {
				ms, ok, target = ms2, true, "223.5.5.5:443 (TCP)"
			} else if ms3, ok3 := tcpPing("1.1.1.1:443", 1000*time.Millisecond); ok3 {
				ms, ok, target = ms3, true, "1.1.1.1:443 (TCP)"
			}
		}
		pubProbe = core.NetProbe{Label: "公网延迟", Target: target, RTTMs: ms, OK: ok}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := &weather.Client{HTTP: &http.Client{Timeout: 3 * time.Second}}
		if ip, loc, err := c.PublicIP(ctx); err == nil {
			pubIP, pubLoc = ip, loc
		}
	}()

	ports := listeningTCPPorts(48)
	wg.Wait()

	if gw != "" {
		probes = append(probes, gwProbe)
	}
	probes = append(probes, pubProbe)
	diag.PublicIP = pubIP
	diag.PublicLocation = pubLoc
	diag.Probes = probes
	diag.Ports = ports
	return diag
}

// mibIpForwardRow matches Windows MIB_IPFORWARDROW (56 bytes).
type mibIpForwardRow struct {
	ForwardDest      uint32
	ForwardMask      uint32
	ForwardPolicy    uint32
	ForwardNextHop   uint32
	ForwardIfIndex   uint32
	ForwardType      uint32
	ForwardProto     uint32
	ForwardAge       uint32
	ForwardNextHopAS uint32
	ForwardMetric1   uint32
	ForwardMetric2   uint32
	ForwardMetric3   uint32
	ForwardMetric4   uint32
	ForwardMetric5   uint32
}

func defaultGatewayIPv4() string {
	var size uint32
	var buf []byte
	for attempt := 0; attempt < 3; attempt++ {
		if size == 0 {
			procGetIpForwardTable.Call(0, uintptr(unsafe.Pointer(&size)), 1)
		}
		if size < 4 || size > 4<<20 {
			return ""
		}
		buf = make([]byte, size)
		r, _, _ := procGetIpForwardTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1)
		if r == 0 {
			break
		}
		if r != errorInsufficientBuffer {
			return ""
		}
		buf = nil
	}
	if len(buf) < 4 {
		return ""
	}
	count := int(binary.LittleEndian.Uint32(buf[0:4]))
	rowSize := int(unsafe.Sizeof(mibIpForwardRow{}))
	bestMetric := ^uint32(0)
	var bestHop uint32
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := (*mibIpForwardRow)(unsafe.Pointer(&buf[off]))
		if row.ForwardDest == 0 && row.ForwardMask == 0 && row.ForwardNextHop != 0 {
			if bestHop == 0 || row.ForwardMetric1 < bestMetric {
				bestMetric = row.ForwardMetric1
				bestHop = row.ForwardNextHop
			}
		}
	}
	if bestHop == 0 {
		return ""
	}
	return ipv4FromUint32(bestHop)
}

func tcpPing(addr string, timeout time.Duration) (int, bool) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return -1, false
	}
	_ = conn.Close()
	return int(time.Since(start).Milliseconds()), true
}

func ipv4FromUint32(v uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// icmpPing sends a single Windows user-mode ICMP echo request via iphlpapi.dll
// (no administrator privilege or raw socket required).
func icmpPing(host string, timeoutMs uint32) (int, bool) {
	ip := net.ParseIP(host).To4()
	if ip == nil {
		return -1, false
	}
	addr := uint32(ip[0]) | uint32(ip[1])<<8 | uint32(ip[2])<<16 | uint32(ip[3])<<24
	h, _, _ := procIcmpCreateFile.Call()
	if h == 0 || h == ^uintptr(0) {
		return -1, false
	}
	defer procIcmpCloseHandle.Call(h)

	payload := [8]byte{'S', 'e', 'e', 'A', 'l', 'l', '0', '1'}
	// ICMP_ECHO_REPLY is 28 bytes on 32-bit and 40 bytes on 64-bit; 128 bytes
	// comfortably covers header + payload + ICMP error metadata.
	var reply [128]byte
	n, _, _ := procIcmpSendEcho.Call(
		h,
		uintptr(addr),
		uintptr(unsafe.Pointer(&payload[0])),
		uintptr(len(payload)),
		0,
		uintptr(unsafe.Pointer(&reply[0])),
		uintptr(len(reply)),
		uintptr(timeoutMs),
	)
	if n == 0 {
		return -1, false
	}
	// ICMP_ECHO_REPLY: Address (0..3), Status (4..7), RoundTripTime (8..11).
	status := binary.LittleEndian.Uint32(reply[4:8])
	rtt := binary.LittleEndian.Uint32(reply[8:12])
	if status != ipSuccess {
		return -1, false
	}
	return int(rtt), true
}

// mibTcpRowOwnerPid matches Windows MIB_TCPROW_OWNER_PID (24 bytes).
type mibTcpRowOwnerPid struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

// mibTcp6RowOwnerPid matches Windows MIB_TCP6ROW_OWNER_PID (56 bytes).
type mibTcp6RowOwnerPid struct {
	LocalAddr     [16]byte
	LocalScopeID  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeID uint32
	RemotePort    uint32
	State         uint32
	OwningPid     uint32
}

func fetchTCPTable(family uintptr) []byte {
	var size uint32
	for attempt := 0; attempt < 3; attempt++ {
		if size == 0 {
			procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 1, family, tcpTableOwnerPidListner, 0)
		}
		if size < 4 || size > 8<<20 {
			return nil
		}
		buf := make([]byte, size)
		r, _, _ := procGetExtendedTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			1,
			family,
			tcpTableOwnerPidListner,
			0,
		)
		if r == 0 {
			return buf
		}
		if r != errorInsufficientBuffer {
			return nil
		}
	}
	return nil
}

func listeningTCPPorts(limit int) []core.ListeningPort {
	pidNames := processNameMap()
	nameFor := func(pid uint32) string {
		if n := pidNames[pid]; n != "" {
			return n
		}
		if pid == 4 || pid == 0 {
			return "System"
		}
		return fmt.Sprintf("PID %d", pid)
	}

	var raw []core.ListeningPort
	if buf := fetchTCPTable(afInet); len(buf) >= 4 {
		count := int(binary.LittleEndian.Uint32(buf[0:4]))
		rowSize := int(unsafe.Sizeof(mibTcpRowOwnerPid{}))
		for i := 0; i < count; i++ {
			off := 4 + i*rowSize
			if off+rowSize > len(buf) {
				break
			}
			row := (*mibTcpRowOwnerPid)(unsafe.Pointer(&buf[off]))
			raw = append(raw, core.ListeningPort{
				Port:    networkPort(row.LocalPort),
				Address: ipv4FromUint32(row.LocalAddr),
				PID:     row.OwningPid,
				Process: nameFor(row.OwningPid),
			})
		}
	}
	if buf := fetchTCPTable(afInet6); len(buf) >= 4 {
		count := int(binary.LittleEndian.Uint32(buf[0:4]))
		rowSize := int(unsafe.Sizeof(mibTcp6RowOwnerPid{}))
		for i := 0; i < count; i++ {
			off := 4 + i*rowSize
			if off+rowSize > len(buf) {
				break
			}
			row := (*mibTcp6RowOwnerPid)(unsafe.Pointer(&buf[off]))
			addr := net.IP(row.LocalAddr[:]).String()
			raw = append(raw, core.ListeningPort{
				Port:    networkPort(row.LocalPort),
				Address: addr,
				PID:     row.OwningPid,
				Process: nameFor(row.OwningPid),
			})
		}
	}
	return filterListeningPorts(raw, limit)
}

func processNameMap() map[uint32]string {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil || snap == syscall.InvalidHandle {
		return nil
	}
	defer syscall.CloseHandle(snap)

	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := syscall.Process32First(snap, &entry); err != nil {
		return nil
	}
	out := make(map[uint32]string, 128)
	for {
		exe := syscall.UTF16ToString(entry.ExeFile[:])
		if name := programName(exe); name != "" {
			out[entry.ProcessID] = name
		}
		if err := syscall.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out
}
