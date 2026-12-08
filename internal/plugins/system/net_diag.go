package system

import (
	"sort"
	"strings"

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

func inboundProtoForPort(port uint16) (string, bool) {
	switch port {
	case 22:
		return "SSH", true
	case 3389:
		return "RDP", true
	case 3240:
		return "usbipd", true
	default:
		return "", false
	}
}

func inboundProtoRank(proto string) int {
	switch proto {
	case "RDP":
		return 0
	case "SSH":
		return 1
	case "usbipd":
		return 2
	default:
		return 3
	}
}

// mergeInboundSessions deduplicates active TCP inbound connections and WTS RDP
// sessions so an RDP session with both a TCP socket and a WTS user entry shows
// once with the richer metadata.
func mergeInboundSessions(tcpSessions, rdpSessions []core.InboundSession) []core.InboundSession {
	out := make([]core.InboundSession, 0, len(tcpSessions)+len(rdpSessions))
	seen := make(map[string]int, len(tcpSessions)+len(rdpSessions))

	for _, s := range rdpSessions {
		key := s.Proto + "|" + strings.ToLower(s.Remote) + "|" + strings.ToLower(s.User)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = len(out)
		out = append(out, s)
	}

	for _, s := range tcpSessions {
		if s.Proto == "RDP" {
			// If a WTS RDP session already exists without an IP or with the same
			// remote, enrich it instead of adding a duplicate row.
			merged := false
			for i := range out {
				if out[i].Proto != "RDP" {
					continue
				}
				if out[i].Remote == "" || strings.EqualFold(out[i].Remote, s.Remote) {
					if out[i].Remote == "" {
						out[i].Remote = s.Remote
					}
					if out[i].Port == 0 {
						out[i].Port = s.Port
					}
					if out[i].Process == "" {
						out[i].Process = s.Process
					}
					merged = true
					break
				}
			}
			if merged {
				continue
			}
		}
		key := s.Proto + "|" + strings.ToLower(s.Remote) + "|" + strings.ToLower(s.User)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = len(out)
		out = append(out, s)
	}

	sort.Slice(out, func(i, j int) bool {
		ri, rj := inboundProtoRank(out[i].Proto), inboundProtoRank(out[j].Proto)
		if ri != rj {
			return ri < rj
		}
		if out[i].Remote != out[j].Remote {
			return out[i].Remote < out[j].Remote
		}
		return out[i].User < out[j].User
	})
	return out
}

// parseUsbipdList extracts devices in Shared or Attached state from the
// Connected section of `usbipd list` output. Devices marked "Not shared" are
// omitted to keep zero presence when nothing is shared.
func parseUsbipdList(output string) []core.SharedUSBDevice {
	var out []core.SharedUSBDevice
	inConnected := false
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "Connected:") {
			inConnected = true
			continue
		}
		if strings.HasPrefix(trimmed, "Persisted:") {
			break
		}
		if !inConnected || strings.HasPrefix(trimmed, "BUSID") {
			continue
		}
		// Each row starts with "<BUSID>  <VID:PID>  <DEVICE...>  <STATE>".
		fields := strings.Fields(trimmed)
		if len(fields) < 4 {
			continue
		}
		busID := fields[0]
		state := ""
		lower := strings.ToLower(trimmed)
		switch {
		case strings.HasSuffix(lower, "not shared"):
			continue
		case strings.HasSuffix(lower, "attached"):
			state = "Attached"
		case strings.HasSuffix(lower, "shared (forced)"):
			state = "Shared (forced)"
		case strings.HasSuffix(lower, "shared"):
			state = "Shared"
		default:
			continue
		}
		// Trim BUSID + VID:PID prefix and state suffix to recover the device name.
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, busID))
		if len(fields) >= 2 {
			rest = strings.TrimSpace(strings.TrimPrefix(rest, fields[1]))
		}
		if idx := strings.LastIndex(strings.ToLower(rest), strings.ToLower(state)); idx > 0 {
			rest = strings.TrimSpace(rest[:idx])
		}
		if rest == "" {
			rest = fields[1]
		}
		out = append(out, core.SharedUSBDevice{
			BusID:  busID,
			Device: rest,
			State:  state,
		})
	}
	return out
}
