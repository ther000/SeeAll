package system

import (
	"sort"
	"strings"

	"seeall/internal/core"
)

// topProcesses is the dashboard's list: the programs holding the most memory,
// in that order, with the extension the list has no room for trimmed off.
//
// A program is one row however many processes it runs in: a browser is a dozen
// processes, and five rows of one of them would say less than one row of what
// the program costs together.
func topProcesses(list []core.Process, n int) []core.Process {
	if n <= 0 || len(list) == 0 {
		return nil
	}
	merged := make(map[string]core.Process, len(list))
	order := make([]string, 0, len(list))
	for _, p := range list {
		name := programName(p.Name)
		if name == "" {
			continue
		}
		sum, seen := merged[name]
		if !seen {
			order = append(order, name)
		}
		sum.Name = name
		sum.Mem += p.Mem
		sum.CPU += p.CPU
		merged[name] = sum
	}
	out := make([]core.Process, 0, len(order))
	for _, name := range order {
		p := merged[name]
		if p.CPU > 100 {
			p.CPU = 100
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Mem != out[j].Mem {
			return out[i].Mem > out[j].Mem
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// dashboardProcesses merges processes by program name and keeps the union of
// the top n by memory and the top n by CPU (with CPU > 0), ordered by memory
// descending. That way the panel can show the true top 5 under either sort
// column without shipping the whole process table in every snapshot.
func dashboardProcesses(list []core.Process, n int) []core.Process {
	if n <= 0 || len(list) == 0 {
		return nil
	}
	all := topProcesses(list, len(list))
	if len(all) <= n {
		return all
	}
	keep := make(map[string]bool, n*2)
	for i := 0; i < n && i < len(all); i++ {
		keep[all[i].Name] = true
	}
	byCPU := append([]core.Process(nil), all...)
	sort.SliceStable(byCPU, func(i, j int) bool {
		if byCPU[i].CPU != byCPU[j].CPU {
			return byCPU[i].CPU > byCPU[j].CPU
		}
		if byCPU[i].Mem != byCPU[j].Mem {
			return byCPU[i].Mem > byCPU[j].Mem
		}
		return byCPU[i].Name < byCPU[j].Name
	})
	for i := 0; i < n && i < len(byCPU); i++ {
		if byCPU[i].CPU > 0 {
			keep[byCPU[i].Name] = true
		}
	}
	out := make([]core.Process, 0, len(keep))
	for _, p := range all {
		if keep[p.Name] {
			out = append(out, p)
		}
	}
	return out
}

// programName is what the list calls a program: "Everything" rather than
// "Everything.exe".
func programName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		name = name[:len(name)-4]
	}
	return name
}
