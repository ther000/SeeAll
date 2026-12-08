// Package system watches the computer SeeAll runs on: processor load,
// memory, the battery, the network, the graphics processor and how long it
// has been up.
package system

import (
	"sync"
	"sync/atomic"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	// activeSampleInterval is the sampling cadence while the dashboard or mini
	// HUD is on screen.
	activeSampleInterval = 2 * time.Second
	// hiddenSampleInterval slows background polling while the window is tucked
	// away in the tray; opening the window wakes the sampler immediately.
	hiddenSampleInterval = 5 * time.Second
)

const (
	panelHidden int32 = iota
	panelMini
	panelFull
)

// Manifest describes the plugin to the app.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "system",
		Name:            "本机",
		Summary:         "CPU、内存、电池、网络、GPU、天气与开机时长",
		Kind:            plugin.KindSystem,
		Icon:            "cpu",
		DefaultInstance: "本机",
		Settings: []plugin.Setting{
			// The city is the one weather answer a proxy cannot move: a
			// machine whose traffic leaves through another country is given
			// that country's weather, and only the user knows better. Empty
			// means "ask the address service", which is right for most
			// machines and needs no setting made.
			// The note is short because it sits in the column left of the
			// field: at 150% scaling that column is some 230 pixels across,
			// and a longer sentence breaks a city name in half.
			{Key: "city", Label: "城市", Type: plugin.SettingText, Default: "",
				Placeholder: "自动",
				Description: "留空按 IP 定位，填城市名就固定用它"},
			// The list is filled in when the page is drawn: which cards a
			// machine has is not known until it is running.
			{Key: "gpu", Label: "GPU", Type: plugin.SettingChoice, Default: gpuAuto,
				OptionsFor:  gpuChoices,
				Description: "只统计这一张"},
		},
	}
}

// Plugin is the system monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	in := &instance{env: env}
	in.mode.Store(panelFull)
	return in
}

type instance struct {
	env       *plugin.Env
	collectMu sync.Mutex
	sampler   sampler
	started   bool
	quit      chan struct{}
	wake      chan struct{}
	mode           atomic.Int32
	releasePending atomic.Bool
	lastProcs      []core.Process
	// problem is the last thing written to the log, so that a condition that
	// lasts does not repeat itself on every sample.
	problem string
	// sky is the weather over the machine, kept on its own clock: see
	// weather.go.
	sky skyState
	// traffic tracks today's accumulated local download/upload bytes.
	traffic dailyTraffic
}

// SetVisible lets the host toggle full-dashboard detail (processes, NVML,
// volume/SMART polling) while keeping backward compatibility with callers that
// only pass a boolean.
func (in *instance) SetVisible(visible bool) {
	in.SetPanelState(visible, false)
}

// SetPanelState adapts both sampling cadence and per-sample work to whether
// the full dashboard, the compact mini HUD, or neither is currently visible.
func (in *instance) SetPanelState(visible, mini bool) {
	next := panelHidden
	if visible {
		if mini {
			next = panelMini
		} else {
			next = panelFull
		}
	}
	prev := in.mode.Swap(next)
	if prev == next {
		return
	}
	if next == panelHidden {
		// Release idle process buffers off the UI thread inside the sampler loop
		// so SetPanelState never contends with collectMu on the main thread.
		in.releasePending.Store(true)
	} else {
		in.releasePending.Store(false)
	}
	if in.wake != nil {
		select {
		case in.wake <- struct{}{}:
		default:
		}
	}
	in.wakeSky()
}

func (in *instance) sampleInterval() time.Duration {
	if in.mode.Load() == panelHidden {
		return hiddenSampleInterval
	}
	return activeSampleInterval
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	if in.started {
		return
	}
	in.started = true
	in.quit = make(chan struct{})
	in.wake = make(chan struct{}, 1)
	in.sampler.logf = in.env.Logf
	in.sampler.init()
	in.traffic.init(in.env.DataDir(), time.Now())
	in.collect()
	// The sky is asked for on a channel of its own, so that a refresh can
	// wake it without waiting for the quarter of an hour to be over.
	in.sky.wake = make(chan struct{}, 1)
	go in.watchSky(in.quit)
	go func(quit <-chan struct{}, wake <-chan struct{}) {
		timer := time.NewTimer(in.sampleInterval())
		defer timer.Stop()
		for {
			select {
			case <-quit:
				return
			case <-wake:
				if in.mode.Load() != panelHidden {
					in.collect()
				} else if in.releasePending.Swap(false) {
					in.collectMu.Lock()
					in.sampler.releaseIdle()
					in.collectMu.Unlock()
				}
				resetTimer(timer, in.sampleInterval())
			case <-timer.C:
				in.collect()
				resetTimer(timer, in.sampleInterval())
			}
		}
	}(in.quit, in.wake)
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	if !in.started {
		return
	}
	in.started = false
	close(in.quit)
	in.quit = nil
	in.collectMu.Lock()
	in.traffic.flush(time.Now())
	in.sampler.close()
	in.collectMu.Unlock()
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	in.collect()
	// The refresh button refreshes the page's numbers; the sky is one of
	// them, so it is asked again too rather than waiting its turn.
	in.refreshSky()
}

// OnResume resets pre-sleep CPU/PDH/network baselines, wakes weather refresh,
// and triggers a clean post-wake sample.
func (in *instance) OnResume() {
	in.collectMu.Lock()
	in.sampler.onResume()
	in.traffic.resetBaseline()
	in.collectMu.Unlock()
	in.refreshSky()
	in.collect()
}

// ResetDailyTraffic zeroes today's accumulated network counters and publishes
// an updated snapshot immediately.
func (in *instance) ResetDailyTraffic() {
	in.collectMu.Lock()
	in.traffic.init(in.env.DataDir(), time.Now())
	in.traffic.resetToday(time.Now())
	in.collectMu.Unlock()
	in.collect()
}

// collect samples the machine and publishes what it found.
func (in *instance) collect() {
	in.collectMu.Lock()

	now := time.Now()
	includeProcs := in.mode.Load() == panelFull
	m := in.sampler.sampleWith(in.env.Settings().Get("gpu"), includeProcs)
	in.traffic.init(in.env.DataDir(), now)
	m.DailyRxBytes, m.DailyTxBytes = in.traffic.add(now, m.NetRxRate, m.NetTxRate)
	m.HasDailyTraffic = true
	var procs []core.Process
	if includeProcs {
		procs = dashboardProcesses(m.Processes, 24)
		in.sampler.fillProcessPaths(procs)
		in.lastProcs = procs
	} else {
		procs = in.lastProcs
	}

	// Whatever was said about the graphics being gone is over once the sample
	// stops reporting a problem — whether the card came back or the settings
	// stopped pointing at one. Otherwise the next time it goes missing there
	// would be nothing to say, because it would still equal the last line.
	var problemLog string
	if m.GPUProblem == "" {
		in.problem = ""
	} else if in.problem != m.GPUProblem {
		in.problem = m.GPUProblem
		// Said in the log too: the page explains it, but a user asking "why is
		// my GPU missing" looks at the log, and a line that recurs every few
		// seconds is noisier than the problem.
		problemLog = m.GPUProblem
	}

	in.collectMu.Unlock()

	if problemLog != "" {
		in.env.Logf("system: %s", problemLog)
	}

	status := core.StatusOK
	diskPercent := 0.0
	if m.HasDisk && m.DiskTotal > 0 {
		diskPercent = 100 * (m.DiskTotal - m.DiskFree) / m.DiskTotal
	}
	switch {
	case m.CPUPercent >= 90, m.MemUsedPercent >= 92,
		m.HasGPU && m.GPUPercent >= 95,
		m.HasTemp && m.TempC >= 90,
		m.HasDisk && diskPercent >= 95,
		m.GPUProblem != "":
		status = core.StatusWarn
	}

	// The dashboard leads with one number and a word for it; the page's cards
	// say the same thing in more detail underneath.
	health, note, healthDesc := healthOf(m)
	in.env.Publish(core.Snapshot{
		At:              now,
		Status:          status,
		Title:           m.Hostname,
		Subtitle:        m.Platform,
		Primary:         "cpu",
		Readings:        readings(m),
		Health:          health,
		HealthNote:      note,
		HealthDetail:    healthDesc,
		Weather:         in.weather(),
		Facts:           facts(m),
		Processes:       procs,
		Volumes:         m.Volumes,
		DailyRxBytes:    m.DailyRxBytes,
		DailyTxBytes:    m.DailyTxBytes,
		HasDailyTraffic: m.HasDailyTraffic,
	})
}
