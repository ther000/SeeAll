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
