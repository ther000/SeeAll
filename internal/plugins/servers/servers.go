package servers

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	visiblePollInterval = 5 * time.Second
	hiddenPollInterval  = 30 * time.Second
	maxBackoff          = 60 * time.Second
)

// runner abstracts SSH execution so unit tests can drive the plugin against
// both an in-process mock SSH server and deterministic fake runners.
type runner interface {
	Run(ctx context.Context, target Target, cmd string) (string, int, error)
	Close()
}

// Manifest describes the remote Linux server monitor plugin.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "servers",
		Name:            "服务器",
		Summary:         "通过 SSH 免装 Agent 监控 Linux 服务器性能",
		Kind:            plugin.KindNetwork,
		Icon:            "server",
		DefaultInstance: "服务器",
		Combined:        true,
		HideWhenOffline: true,
		Settings: []plugin.Setting{
			{
				Key:         "targets",
				Label:       "服务器列表",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "别名 或 user@IP",
				Description: "复用 ~/.ssh/config，逗号隔开，支持 名称=目标",
				Wide:        true,
			},
			{
				Key:         "key",
				Label:       "默认私钥",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "自动探测",
				Description: "可选私钥路径，未在 ssh/config 指定时生效",
				Wide:        true,
			},
		},
	}
}

// Plugin is the remote Linux server monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	home, _ := os.UserHomeDir()
	return &instance{
		env:     env,
		homeDir: home,
		visible: true,
		newRunner: func(homeDir, keyPath string) runner {
			return newSSHTransport(homeDir, keyPath, env.Logf)
		},
		hosts: map[string]*hostState{},
	}
}

type hostState struct {
	key        string
	target     Target
	runner     runner
	prev       prevCounters
	last       core.Server
	hasSample  bool
	failures   int
	nextTry    time.Time
	lastErrLog string
}

type instance struct {
	env       *plugin.Env
	homeDir   string
	newRunner func(homeDir, keyPath string) runner

	mu           sync.Mutex
	runMu        sync.Mutex
	started      bool
	stopping     bool
	visible      bool
	forcePending bool
	pollPending  bool
	ctx          context.Context
	cancel       context.CancelFunc
	wake         chan struct{}
	wg           sync.WaitGroup
	hosts          map[string]*hostState
	lastCfg        string
	lastKey        string
	sshConfig      *SSHConfig
	publishedEmpty bool
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	in.mu.Lock()
	if in.started || in.stopping {
		in.mu.Unlock()
		return
	}
	in.started = true
	in.ctx, in.cancel = context.WithCancel(context.Background())
	in.wake = make(chan struct{}, 1)
	ctx := in.ctx
	wake := in.wake
	in.wg.Add(1)
	in.mu.Unlock()

	go func() {
		defer in.wg.Done()
		defer in.closeAllRunners()
		hasTargets := in.runOnce(ctx, true)
		timer := time.NewTimer(in.currentInterval())
		defer timer.Stop()
		if !hasTargets {
			stopTimer(timer)
		}
		for {
			var tick <-chan time.Time
			if hasTargets {
				tick = timer.C
			}
			select {
			case <-ctx.Done():
				return
			case <-wake:
				force, shouldPoll := in.consumeWake()
				if shouldPoll {
					hasTargets = in.runOnce(ctx, force)
				}
				if hasTargets {
					resetTimer(timer, in.currentInterval())
				} else {
					stopTimer(timer)
				}
			case <-tick:
				hasTargets = in.runOnce(ctx, false)
				if hasTargets {
					resetTimer(timer, in.currentInterval())
				} else {
					stopTimer(timer)
				}
			}
		}
	}()
}

// Stop implements plugin.Instance. It cancels in-flight polls, waits for the
// worker goroutine to close all SSH connections, and prevents concurrent Poll
// calls from opening new connections while shutting down.
func (in *instance) Stop() {
	in.mu.Lock()
	if !in.started || in.stopping {
		in.mu.Unlock()
		return
	}
	in.stopping = true
	cancel := in.cancel
	in.cancel = nil
	in.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	in.wg.Wait()

	in.mu.Lock()
	in.started = false
	in.stopping = false
	in.wake = nil
	in.forcePending = false
	in.pollPending = false
	in.mu.Unlock()
}

// Poll implements plugin.Instance. When running, it marks a forced poll
// (bypassing backoff) and wakes the background worker without blocking the UI.
func (in *instance) Poll() {
	in.mu.Lock()
	if in.stopping {
		in.mu.Unlock()
		return
	}
	if in.started && in.wake != nil {
		in.forcePending = true
		in.pollPending = true
		wake := in.wake
		in.mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
		return
	}
	in.mu.Unlock()
	in.runOnce(context.Background(), true)
}

// SetVisible throttles remote SSH polling to 30s when the dashboard is hidden
// or collapsed into the mini HUD, and resumes 5s polling when visible.
func (in *instance) SetVisible(visible bool) {
	in.mu.Lock()
	changed := in.visible != visible
	in.visible = visible
	if changed && in.started && !in.stopping && in.wake != nil {
		// Opening the panel requests an immediate poll (respecting backoff);
		// hiding merely wakes the loop so the timer switches to 30s.
		if visible {
			in.pollPending = true
		}
		wake := in.wake
		in.mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
		return
	}
	in.mu.Unlock()
}

// OnResume tears down pooled SSH connections that likely went half-open across
// system sleep and immediately reconnects when targets are configured.
func (in *instance) OnResume() {
	in.closeAllRunners()
	if strings.TrimSpace(in.env.Settings().Get("targets")) != "" {
		in.Poll()
	}
}

func (in *instance) consumeWake() (force, shouldPoll bool) {
	in.mu.Lock()
	force = in.forcePending
	shouldPoll = in.pollPending || force
	in.forcePending = false
	in.pollPending = false
	in.mu.Unlock()
	return force, shouldPoll
}

func (in *instance) currentInterval() time.Duration {
	in.mu.Lock()
	vis := in.visible
	in.mu.Unlock()
	if vis {
		return visiblePollInterval
	}
	return hiddenPollInterval
}

func stopTimer(t *time.Timer) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
}

func resetTimer(t *time.Timer, d time.Duration) {
	stopTimer(t)
	t.Reset(d)
}

func (in *instance) closeAllRunners() {
	in.runMu.Lock()
	defer in.runMu.Unlock()
	in.mu.Lock()
	hosts := in.hosts
	in.hosts = map[string]*hostState{}
	in.mu.Unlock()
	for _, hs := range hosts {
		if hs.runner != nil {
			hs.runner.Close()
		}
	}
}

func (in *instance) syncTargets(rawTargets, keyPath string) []*hostState {
	parsed := ParseTargets(rawTargets)
	cfgChanged := rawTargets != in.lastCfg || keyPath != in.lastKey
	if cfgChanged || in.sshConfig == nil {
		in.sshConfig = LoadSSHConfig(in.homeDir)
		in.lastCfg = rawTargets
		in.lastKey = keyPath
	}

	defUser := currentLocalUsername()
	active := make([]*hostState, 0, len(parsed))
	keep := map[string]bool{}

	for _, t := range parsed {
		resolved := in.sshConfig.Resolve(t, defUser)
		k := hostKey(resolved, keyPath)
		if keep[k] {
			// Deduplicate aliases that resolve to the same user@host:port.
			continue
		}
		keep[k] = true
		hs, ok := in.hosts[k]
		if !ok {
			hs = &hostState{
				key:    k,
				target: resolved,
				runner: in.newRunner(in.homeDir, keyPath),
				last: core.Server{
					Name:   resolved.Name,
					Target: resolved.Raw,
					Addr:   resolved.Addr(),
					RTTMs:  -1,
				},
			}
			in.hosts[k] = hs
		} else {
			hs.target = resolved
			hs.last.Name = resolved.Name
		}
		active = append(active, hs)
	}

	// Close removed hosts' SSH connections promptly.
	for k, hs := range in.hosts {
		if !keep[k] {
			if hs.runner != nil {
				hs.runner.Close()
			}
			delete(in.hosts, k)
		}
	}
	return active
}

func hostKey(t Target, keyPath string) string {
	var b strings.Builder
	b.WriteString(t.User)
	b.WriteByte('@')
	b.WriteString(t.Addr())
	if len(t.ProxyJumps) > 0 {
		b.WriteString("|via:")
		for i, hop := range t.ProxyJumps {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(hop.User)
			b.WriteByte('@')
			b.WriteString(hop.Addr())
		}
	}
	b.WriteByte('|')
	b.WriteString(keyPath)
	return strings.ToLower(b.String())
}

func (in *instance) runOnce(parent context.Context, force bool) bool {
	if parent.Err() != nil {
		return false
	}
	in.runMu.Lock()
	if parent.Err() != nil {
		in.runMu.Unlock()
		return false
	}
	rawTargets := strings.TrimSpace(in.env.Settings().Get("targets"))
	keyPath := strings.TrimSpace(in.env.Settings().Get("key"))

	in.mu.Lock()
	active := in.syncTargets(rawTargets, keyPath)
	alreadyEmpty := in.publishedEmpty
	if len(active) == 0 {
		in.publishedEmpty = true
	} else {
		in.publishedEmpty = false
	}
	in.mu.Unlock()

	if len(active) == 0 {
		in.runMu.Unlock()
		if !alreadyEmpty {
			in.env.Publish(core.Snapshot{
				At:      time.Now(),
				Status:  core.StatusOffline,
				Primary: "load",
			})
		}
		return false
	}

	now := time.Now()
	results := make([]core.Server, len(active))
	var wg sync.WaitGroup
	for i, hs := range active {
		wg.Add(1)
		go func(idx int, h *hostState) {
			defer wg.Done()
			results[idx] = in.pollHost(parent, h, now, force)
		}(i, hs)
	}
	wg.Wait()
	in.runMu.Unlock()
	if parent.Err() != nil {
		return true
	}

	in.env.Publish(snapshotFor(results, time.Now()))
	return true
}

func (in *instance) pollHost(ctx context.Context, h *hostState, now time.Time, force bool) core.Server {
	if !force && h.failures > 0 && now.Before(h.nextTry) {
		return h.last
	}

	cmd := probeCommand
	if !h.prev.init {
		cmd = initialProbeCommand
	}

	out, rtt, err := h.runner.Run(ctx, h.target, cmd)
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled {
			return h.last
		}
		h.failures++
		backoff := backoffDuration(h.failures)
		h.nextTry = time.Now().Add(backoff)
		shortErr := formatSSHError(err)
		logMsg := fmt.Sprintf("servers[%s]: %s (%v)", h.target.Name, shortErr, err)
		if h.lastErrLog != logMsg {
			h.lastErrLog = logMsg
			in.env.Logf("%s", logMsg)
		}
		offline := h.last
		offline.Name = h.target.Name
		offline.Target = h.target.Raw
		offline.Addr = h.target.Addr()
		offline.Online = false
		offline.Err = shortErr
		offline.RTTMs = -1
		offline.At = time.Now()
		h.last = offline
		h.prev = prevCounters{} // force clean delta after reconnect
		return offline
	}

	h.failures = 0
	h.nextTry = time.Time{}
	h.lastErrLog = ""
	raw := parseProbeOutput(out, time.Now())
	srv, nextPrev := buildServerSample(h.target, raw, h.prev, rtt, h.last.CPUHistory)
	h.prev = nextPrev
	h.last = srv
	h.hasSample = true
	return srv
}

func backoffDuration(failures int) time.Duration {
	if failures <= 0 {
		return 0
	}
	d := 10 * time.Second << uint(min(failures-1, 3))
	if d > maxBackoff {
		d = maxBackoff
	}
	return d
}

// snapshotFor turns polled Server states into a SeeAll Snapshot suitable for
// the dashboard card, tray alert takeover, and server drill-down page.
func snapshotFor(servers []core.Server, at time.Time) core.Snapshot {
	total := len(servers)
	if total == 0 {
		return core.Snapshot{At: at, Status: core.StatusOffline, Primary: "load"}
	}

	online := 0
	var downNames []string
	var tipLines []string
	busiest := servers[0]
	busiestScore := -1.0
	worstSev := core.SeverityOK

	for _, s := range servers {
		sev := serverSeverity(s)
		if severityRank(sev) < severityRank(worstSev) {
			worstSev = sev
		}
		if s.Online {
			online++
			sc := serverPressure(s)
			if sc > busiestScore {
				busiestScore = sc
				busiest = s
			}
			tipLines = append(tipLines, serverTooltipLine(s))
		} else {
			downNames = append(downNames, s.Name)
			reason := s.Err
			if reason == "" {
				reason = "离线"
			}
			tipLines = append(tipLines, fmt.Sprintf("%s · %s", s.Name, reason))
		}
	}

	status := core.StatusOK
	switch worstSev {
	case core.SeverityCritical:
		status = core.StatusError
	case core.SeverityWarn:
		status = core.StatusWarn
	}

	var lead core.Reading
	var linkText, asideLabel, asideText, title, subtitle string
	var showSummaryReading bool

	switch {
	case online == 0:
		status = core.StatusError
		worstSev = core.SeverityCritical
		linkText = "失联"
		if total == 1 {
			if servers[0].Err != "" {
				linkText = servers[0].Err
			}
			title = servers[0].Name
			if servers[0].Addr != "" {
				title += " · " + servers[0].Addr
			}
		} else {
			title = strings.Join(downNames, "、") + " 失联"
		}
		lead = core.Reading{
			ID:       "load",
			Label:    "服务器",
			Text:     fmt.Sprintf("0/%d", total),
			Severity: core.SeverityCritical,
			Tooltip:  strings.Join(tipLines, "\n"),
			At:       at,
		}

	case len(downNames) > 0:
		status = core.StatusError
		worstSev = core.SeverityCritical
		linkText = fmt.Sprintf("%d 台失联", len(downNames))
		title = strings.Join(downNames, "、") + " 失联"
		subtitle = fmt.Sprintf("%d/%d 在线", online, total)
		lead = core.Reading{
			ID:       "load",
			Label:    "服务器",
			Value:    busiest.CPU,
			Unit:     core.UnitPercent,
			Text:     fmt.Sprintf("%d/%d", online, total),
			Severity: core.SeverityCritical,
			Tooltip:  strings.Join(tipLines, "\n"),
			At:       at,
		}

	case total == 1:
		s := servers[0]
		linkText = serverLinkBadge(s)
		asideLabel, asideText = serverAside(s)
		title = s.Name
		subtitle = serverSummaryDetail(s)
		showSummaryReading = subtitle != ""
		lead = core.Reading{
			ID:       "load",
			Label:    "CPU",
			Value:    s.CPU,
			Unit:     core.UnitPercent,
			Severity: worstSev,
			Tooltip:  strings.Join(tipLines, "\n"),
			At:       at,
		}
		if !s.HasCPU {
			lead.Text = fmt.Sprintf("%.2f", s.Load1)
			lead.Unit = core.UnitNone
		}

	default:
		linkText = fmt.Sprintf("%d/%d 在线", online, total)
		asideLabel, asideText = serverAside(busiest)
		title = busiest.Name
		subtitle = serverSummaryDetail(busiest)
		showSummaryReading = subtitle != ""
		lead = core.Reading{
			ID:       "load",
			Label:    "最高 CPU",
			Value:    busiest.CPU,
			Unit:     core.UnitPercent,
			Severity: worstSev,
			Tooltip:  strings.Join(tipLines, "\n"),
			At:       at,
		}
		if !busiest.HasCPU {
			lead.Text = fmt.Sprintf("%d/%d", online, total)
			lead.Unit = core.UnitNone
		}
	}

	readings := []core.Reading{
		lead,
		{
			ID:       "link",
			Label:    "状态",
			Text:     linkText,
			Severity: worstSev,
			At:       at,
		},
	}
	if asideText != "" {
		readings = append(readings, core.Reading{
			ID:       "mem",
			Label:    asideLabel,
			Text:     asideText,
			Severity: worstSev,
			At:       at,
		})
	}
	// Only emit summary reading when aside is already populated so dashDeviceLines
	// places summary in the bottom detail row rather than the right-hand aside slot.
	if showSummaryReading && asideText != "" {
		readings = append(readings, core.Reading{
			ID:       "summary",
			Label:    "",
			Text:     subtitle,
			Severity: core.SeverityNone,
			At:       at,
		})
	} else if showSummaryReading && asideText == "" {
		title += " · " + subtitle
	}

	return core.Snapshot{
		At:       at,
		Status:   status,
		Title:    title,
		Subtitle: subtitle,
		Primary:  "load",
		Readings: readings,
		Servers:  servers,
	}
}

func serverSeverity(s core.Server) core.Severity {
	if !s.Online {
		return core.SeverityCritical
	}
	memPct := memPercent(s)
	diskPct := maxDiskPercent(s)
	loadRatio := 0.0
	if s.Cores > 0 {
		loadRatio = s.Load1 / float64(s.Cores)
	}
	switch {
	case (s.HasCPU && s.CPU >= 95) || memPct >= 95 || diskPct >= 95 || loadRatio >= 2.0:
		return core.SeverityCritical
	case (s.HasCPU && s.CPU >= 80) || memPct >= 85 || diskPct >= 85 || loadRatio >= 1.2:
		return core.SeverityWarn
	default:
		return core.SeverityOK
	}
}

func serverPressure(s core.Server) float64 {
	p := memPercent(s)
	if s.HasCPU && s.CPU > p {
		p = s.CPU
	}
	if d := maxDiskPercent(s); d > p {
		p = d
	}
	return p
}

func memPercent(s core.Server) float64 {
	if s.MemTotal <= 0 {
		return 0
	}
	return clampPct(100 * s.MemUsed / s.MemTotal)
}

func maxDiskPercent(s core.Server) float64 {
	var hi float64
	for _, d := range s.Disks {
		if d.Total <= 0 {
			continue
		}
		if pct := clampPct(100 * d.Used / d.Total); pct > hi {
			hi = pct
		}
	}
	return hi
}

func clampPct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func serverLinkBadge(s core.Server) string {
	if !s.Online {
		if s.Err != "" {
			return s.Err
		}
		return "失联"
	}
	if s.RTTMs >= 0 {
		if s.RTTMs == 0 {
			return "<1 ms"
		}
		return fmt.Sprintf("%d ms", s.RTTMs)
	}
	return "在线"
}

func serverAside(s core.Server) (string, string) {
	if s.MemTotal > 0 {
		return "内存", fmt.Sprintf("%.0f%%", memPercent(s))
	}
	if s.Load1 > 0 {
		return "Load", fmt.Sprintf("%.2f", s.Load1)
	}
	return "", ""
}

func severityRank(s core.Severity) int {
	switch s {
	case core.SeverityCritical:
		return 0
	case core.SeverityWarn:
		return 1
	case core.SeverityOffline:
		return 2
	case core.SeverityOK:
		return 3
	case core.SeverityInfo:
		return 4
	}
	return 5
}

func serverSummaryDetail(s core.Server) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("Load %.2f", s.Load1))
	if len(s.Disks) > 0 && s.Disks[0].Total > 0 {
		d := s.Disks[0]
		parts = append(parts, fmt.Sprintf("%s %.0f%%", d.Mount, clampPct(100*d.Used/d.Total)))
	}
	if s.HasNetRate && (s.NetRxRate >= 1024 || s.NetTxRate >= 1024) {
		parts = append(parts, fmt.Sprintf("↓%s/s", core.FormatBytes(s.NetRxRate)))
	}
	return strings.Join(parts, " · ")
}

func serverTooltipLine(s core.Server) string {
	var parts []string
	parts = append(parts, s.Name)
	if s.HasCPU {
		parts = append(parts, fmt.Sprintf("CPU %.0f%%", math.Round(s.CPU)))
	}
	if s.MemTotal > 0 {
		parts = append(parts, fmt.Sprintf("内存 %.0f%%", math.Round(memPercent(s))))
	}
	parts = append(parts, fmt.Sprintf("Load %.2f", s.Load1))
	if len(s.Disks) > 0 && s.Disks[0].Total > 0 {
		parts = append(parts, fmt.Sprintf("磁盘 %.0f%%", math.Round(clampPct(100*s.Disks[0].Used/s.Disks[0].Total))))
	}
	return strings.Join(parts, " · ")
}
