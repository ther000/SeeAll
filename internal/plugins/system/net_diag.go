package system

import (
	"sort"

	"seeall/internal/core"
)

// filterListeningPorts deduplicates (port, pid) entries, drops noisy Windows
// ephemeral RPC listeners (49152+ owned by protected OS services), and sorts
// by ascending port number while capping the list for the detail view.
func filterListeningPorts(raw []core.ListeningPort, limit int) []core.ListeningPort {
	type key struct {
		port uint16
		pid  uint32
	}
	seen := make(map[key]bool, len(raw))
	out := make([]core.ListeningPort, 0, len(raw))
	for _, p := range raw {
		if p.Port == 0 {
			continue
		}
		if p.Port >= 49152 && (p.PID <= 4 || core.IsProtectedProcess(p.Process)) {
			continue
		}
		k := key{port: p.Port, pid: p.PID}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		// Surface user/developer listeners ahead of protected OS daemons when
		// the list is capped, then sort by ascending port number.
		pi := core.IsProtectedProcess(out[i].Process) || out[i].PID <= 4
		pj := core.IsProtectedProcess(out[j].Process) || out[j].PID <= 4
		if pi != pj {
			return !pi
		}
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].PID < out[j].PID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// networkPort converts a network-byte-order uint32 port from MIB_TCPROW to host uint16.
func networkPort(raw uint32) uint16 {
	return uint16((raw&0xFF)<<8 | (raw>>8)&0xFF)
}
