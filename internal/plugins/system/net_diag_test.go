package system

import (
	"testing"

	"seeall/internal/core"
)

func TestFilterListeningPorts(t *testing.T) {
	raw := []core.ListeningPort{
		// Ephemeral Windows RPC listener on a protected OS process -> filtered out.
		{Port: 49668, Address: "0.0.0.0", PID: 812, Process: "svchost"},
		// User process on high port -> kept!
		{Port: 51730, Address: "127.0.0.1", PID: 4200, Process: "node"},
		// Duplicate (port, pid) -> deduplicated.
		{Port: 3000, Address: "127.0.0.1", PID: 3100, Process: "vite"},
		{Port: 3000, Address: "0.0.0.0", PID: 3100, Process: "vite"},
		// Low port owned by System -> placed after user listeners.
		{Port: 445, Address: "0.0.0.0", PID: 4, Process: "System"},
		// Local proxy port.
		{Port: 7890, Address: "127.0.0.1", PID: 2100, Process: "mihomo"},
	}

	got := filterListeningPorts(raw, 10)
	if len(got) != 4 {
		t.Fatalf("got %d ports (%+v), want 4", len(got), got)
	}
	wantPorts := []uint16{3000, 7890, 51730, 445}
	for i, want := range wantPorts {
		if got[i].Port != want {
			t.Errorf("port[%d] = %d (%s), want %d", i, got[i].Port, got[i].Process, want)
		}
	}
}

func TestNetworkPortByteOrder(t *testing.T) {
	// Port 7890 = 0x1ED2 -> network byte order in uint32 is 0x0000D21E.
	if got := networkPort(0x0000D21E); got != 7890 {
		t.Fatalf("networkPort(0xD21E) = %d, want 7890", got)
	}
	// Port 80 = 0x0050 -> network byte order is 0x00005000.
	if got := networkPort(0x00005000); got != 80 {
		t.Fatalf("networkPort(0x5000) = %d, want 80", got)
	}
}

func TestCollectNetDiagLive(t *testing.T) {
	diag := CollectNetDiag()
	t.Logf("proxy=%v (%q) probes=%+v ports=%d", diag.ProxyEnabled, diag.ProxyServer, diag.Probes, len(diag.Ports))
	for i, p := range diag.Ports {
		if i < 5 {
			t.Logf("  :%d %s %s (PID %d)", p.Port, p.Address, p.Process, p.PID)
		}
	}
	if len(diag.Probes) == 0 {
		t.Skip("no network probes returned")
	}
}

func TestParseUsbipdListAndMergeInbound(t *testing.T) {
	sample := `Connected:
BUSID  VID:PID    DEVICE                                                        STATE
1-4    322e:202c  USB2.0 HD UVC WebCam                                          Not shared
2-1    24ae:185a  USB 输入设备                                                      Shared
7-4    045e:028e  支持 Windows 的 XBOX 360 手柄                                      Attached
8-1    10c4:ea60  CP210x UART Bridge                                            Shared (forced)

Persisted:
GUID                                  DEVICE
1111-2222                             Old Device
`
	devs := parseUsbipdList(sample)
	if len(devs) != 3 {
		t.Fatalf("parseUsbipdList got %d (%+v), want 3", len(devs), devs)
	}
	if devs[0].BusID != "2-1" || devs[0].State != "Shared" || devs[0].Device != "USB 输入设备" {
		t.Errorf("devs[0] = %+v", devs[0])
	}
	if devs[1].BusID != "7-4" || devs[1].State != "Attached" {
		t.Errorf("devs[1] = %+v", devs[1])
	}
	if devs[2].BusID != "8-1" || devs[2].State != "Shared (forced)" {
		t.Errorf("devs[2] = %+v", devs[2])
	}

	merged := mergeInboundSessions(
		[]core.InboundSession{
			{Proto: "SSH", Remote: "100.64.0.9", Port: 22, Process: "sshd"},
			{Proto: "RDP", Remote: "10.0.0.5", Port: 3389, Process: "svchost"},
			{Proto: "usbipd", Remote: "172.24.0.2", Port: 3240, Process: "usbipd"},
		},
		[]core.InboundSession{
			{Proto: "RDP", Remote: "", User: "Administrator", Port: 3389},
		},
	)
	if len(merged) != 3 {
		t.Fatalf("merged = %+v, want 3 deduplicated rows", merged)
	}
	if merged[0].Proto != "RDP" || merged[0].User != "Administrator" || merged[0].Remote != "10.0.0.5" {
		t.Errorf("merged[0] = %+v, want enriched RDP session", merged[0])
	}
	if merged[1].Proto != "SSH" || merged[2].Proto != "usbipd" {
		t.Errorf("order = (%s, %s, %s), want RDP > SSH > usbipd", merged[0].Proto, merged[1].Proto, merged[2].Proto)
	}
}
