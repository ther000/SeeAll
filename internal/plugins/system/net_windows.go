//go:build windows

package system

import (
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Which link the machine is talking over, through iphlpapi. The dashboard's
// network card says "Wi-Fi" or "以太网" beside the rate, and the rate itself
// sums every adapter, so what is named here is the adapter Windows would send
// a packet out of — not the one that happens to be listed first.

var iphlpapi = syscall.NewLazyDLL("iphlpapi.dll")

var (
	procGetAdaptersAddresses = iphlpapi.NewProc("GetAdaptersAddresses")
	procGetBestInterface     = iphlpapi.NewProc("GetBestInterface")
)

const (
	// afUnspec asks for both address families: IPv6-only adapters are
	// adapters too.
	afUnspec = 0
	// Skip address lists we never inspect; unicast is kept so IPv4 is extracted
	// in the same pass without a second net.Interfaces/GetAdaptersAddresses call.
	gaaSkipAnycast   = 0x0002
	gaaSkipMulticast = 0x0004
	gaaSkipDNSServer = 0x0008

	errorBufferOverflow = 111

	ifTypeEthernet    = 6
	ifTypeLoopback    = 24
	ifTypePropVirtual = 53
	ifTypeIEEE80211   = 71
	ifTypeTunnel      = 131
	ifOperStatusUp    = 1
)

func isTunnelType(ifType uint32) bool {
	return ifType == ifTypeTunnel || ifType == ifTypePropVirtual
}

type adapterInfo struct {
	IfIndex    uint32
	IfType     uint32
	OperStatus uint32
	IPv4       string
}

const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// netStatus reports the active link kind ("Wi-Fi" / "以太网"), the primary LAN
// IPv4 address, and whether a Windows system proxy or TUN tunnel is active.
func netStatus() (kind, ip, proxy string) {
	adapters := networkAdapters()
	var bestIsTunnel bool
	if len(adapters) > 0 {
		if best, ok := bestInterfaceIndex(); ok {
			for _, a := range adapters {
				if a.IfIndex == best {
					kind = linkName(a)
					ip = a.IPv4
					bestIsTunnel = a.OperStatus == ifOperStatusUp && isTunnelType(a.IfType)
					break
				}
			}
		}
		if kind == "" {
			for _, a := range adapters {
				if a.OperStatus == ifOperStatusUp && a.IfType != ifTypeLoopback && !isTunnelType(a.IfType) {
					if name := linkName(a); name != "" {
						kind = name
						if ip == "" || bestIsTunnel {
							ip = a.IPv4
						}
						break
					}
				}
			}
		}
		if ip == "" {
			for _, a := range adapters {
				if a.OperStatus == ifOperStatusUp && a.IfType != ifTypeLoopback && a.IPv4 != "" {
					ip = a.IPv4
					break
				}
			}
		}
	}
	proxy = systemProxyStatus(bestIsTunnel)
	return kind, ip, proxy
}

// netKind names the link carrying the machine's traffic, or "" when no adapter
// is up. A machine with only a tunnel up has no wired or wireless link to
// name, and the card then says "全部网卡".
func netKind() string {
	kind, _, _ := netStatus()
	return kind
}

func systemProxyStatus(tunnelRoute bool) string {
	if regCurrentUserDword(internetSettingsKey, "ProxyEnable") != 0 {
		server := strings.TrimSpace(regCurrentUserString(internetSettingsKey, "ProxyServer"))
		if server != "" {
			return server
		}
		return "已开启"
	}
	if tunnelRoute {
		return "TUN 通道"
	}
	return ""
}

// linkName is what the badge calls an adapter's technology.
func linkName(a adapterInfo) string {
	if a.OperStatus != ifOperStatusUp {
		return ""
	}
	switch a.IfType {
	case ifTypeIEEE80211:
		return "Wi-Fi"
	case ifTypeEthernet:
		return "以太网"
	}
	return ""
}

// bestInterfaceIndex is the adapter Windows would route an internet-bound
// packet out of. 8.8.8.8 is only a destination here: nothing is sent.
func bestInterfaceIndex() (uint32, bool) {
	var index uint32
	// An IPAddr is an address in network order; 8.8.8.8 is the same bytes
	// whichever way it is written.
	const destination = 0x08080808
	if status, _, _ := procGetBestInterface.Call(uintptr(destination), uintptr(unsafe.Pointer(&index))); status != 0 {
		return 0, false
	}
	return index, true
}

// networkAdapters lists the adapters Windows has, extracting each adapter's
// first non-loopback, non-link-local IPv4 unicast address in the same call.
func networkAdapters() []adapterInfo {
	flags := uintptr(gaaSkipAnycast | gaaSkipMulticast | gaaSkipDNSServer)
	size := uint32(16 << 10)
	for attempt := 0; attempt < 3; attempt++ {
		buf := make([]byte, size)
		status, _, _ := procGetAdaptersAddresses.Call(uintptr(afUnspec), flags, 0,
			uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if status == 0 {
			var out []adapterInfo
			for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
				out = append(out, adapterInfo{
					IfIndex:    a.IfIndex,
					IfType:     a.IfType,
					OperStatus: a.OperStatus,
					IPv4:       adapterIPv4(a.FirstUnicastAddress),
				})
			}
			return out
		}
		if status != errorBufferOverflow {
			// No adapter at all is a fact about the machine, not a failure.
			return nil
		}
	}
	return nil
}

func adapterIPv4(first *windows.IpAdapterUnicastAddress) string {
	for u := first; u != nil; u = u.Next {
		ip := u.Address.IP()
		if ip == nil {
			continue
		}
		v4 := ip.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
			continue
		}
		return v4.String()
	}
	return ""
}
