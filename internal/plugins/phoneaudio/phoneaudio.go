// Package phoneaudio turns the PC into a Bluetooth A2DP audio receiver via
// Windows' built-in AudioPlaybackConnection WinRT API, letting a paired phone
// play its system audio through this computer's speakers with zero phone apps.
package phoneaudio

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	visiblePollInterval   = 6 * time.Second
	connectedPollInterval = 3 * time.Second
	hiddenIdleInterval    = 30 * time.Second
)

// Device is one paired Bluetooth device that exposes an A2DP audio source.
type Device struct {
	ID   string
	Name string
}

type backend interface {
	List() ([]Device, error)
	Connect(deviceID string) error
	Disconnect() error
	Active() (deviceID string, opened bool)
	Close()
}

// Manifest describes the Phone Audio plugin to the host.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "phoneaudio",
		Name:            "手机音频",
		Summary:         "通过蓝牙把手机声音接到电脑播放（免装手机 App）",
		Kind:            plugin.KindDevice,
		Icon:            "phoneaudio",
		DefaultInstance: "手机音频",
		Combined:        true,
		HideWhenOffline: true,
		Settings: []plugin.Setting{
			{
				Key:         "enabled",
				Label:       "启用蓝牙音频接收",
				Description: "开启后在面板顶部显示快捷按钮，点击可选择已配对手机并把声音接到电脑播放（需 Windows 10 2004+）",
				Type:        plugin.SettingBool,
				Default:     "false",
			},
			{
				Key:         "auto_connect",
				Label:       "自动连接设备",
				Description: "启用后发现名称匹配的已配对手机时自动发起蓝牙音频连接",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "留空手动连接；填手机名关键字可自动连",
			},
		},
	}
}

// Plugin is the Phone Audio receiver plugin.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return newInstance(env, newBackend())
}

var (
	activeInstMu sync.RWMutex
	activeInst   *instance
)

// Connect establishes a Bluetooth A2DP Sink playback connection to deviceID on
// the active plugin instance.
func Connect(deviceID string) error {
	activeInstMu.RLock()
	in := activeInst
	activeInstMu.RUnlock()
	if in == nil {
		return errors.New("手机音频插件未启动")
	}
	return in.Connect(deviceID)
}

// Disconnect closes any active Bluetooth A2DP Sink playback connection.
func Disconnect() error {
	activeInstMu.RLock()
	in := activeInst
	activeInstMu.RUnlock()
	if in == nil {
		return nil
	}
	return in.Disconnect()
}

type instance struct {
	env *plugin.Env
	be  backend

	mu         sync.Mutex
	started    bool
	visible    bool
	connecting string // deviceID currently connecting
	lastDevs   []Device
	lastErr    string
	autoTried  bool
	quit       chan struct{}
	wake       chan struct{}
}

func newInstance(env *plugin.Env, be backend) *instance {
	return &instance{
		env:     env,
		be:      be,
		visible: true,
	}
}

// SetVisible adapts polling cadence to panel visibility.
func (in *instance) SetVisible(visible bool) {
	in.mu.Lock()
	changed := in.visible != visible
	in.visible = visible
	wake := in.wake
	in.mu.Unlock()
	if changed && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// OnResume refreshes paired Bluetooth devices and checks active connection health
// after the machine wakes from sleep.
func (in *instance) OnResume() {
	in.mu.Lock()
	in.autoTried = false
	in.mu.Unlock()
	in.Poll()
}

func (in *instance) currentInterval() time.Duration {
	in.mu.Lock()
	vis := in.visible
	in.mu.Unlock()
	if _, opened := in.be.Active(); opened {
		return connectedPollInterval
	}
	if vis {
		return visiblePollInterval
	}
	return hiddenIdleInterval
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	in.mu.Lock()
	if in.started {
		in.mu.Unlock()
		return
	}
	in.started = true
	in.quit = make(chan struct{})
	in.wake = make(chan struct{}, 1)
	quit, wake := in.quit, in.wake
	in.mu.Unlock()

	activeInstMu.Lock()
	activeInst = in
	activeInstMu.Unlock()

	in.Poll()
	go func() {
		timer := time.NewTimer(in.currentInterval())
		defer timer.Stop()
		for {
			select {
			case <-quit:
				return
			case <-wake:
				in.mu.Lock()
				vis := in.visible
				in.mu.Unlock()
				if vis {
					in.Poll()
				}
				resetTimer(timer, in.currentInterval())
			case <-timer.C:
				in.Poll()
				resetTimer(timer, in.currentInterval())
			}
		}
	}()
}

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	in.mu.Lock()
	if !in.started {
		in.mu.Unlock()
		return
	}
	in.started = false
	quit := in.quit
	in.quit = nil
	in.wake = nil
	in.mu.Unlock()

	activeInstMu.Lock()
	if activeInst == in {
		activeInst = nil
	}
	activeInstMu.Unlock()

	close(quit)
	in.be.Close()
}

// Connect initiates a Bluetooth A2DP audio connection to deviceID and updates
// the snapshot immediately.
func (in *instance) Connect(deviceID string) error {
	if !in.enabled() {
		return errors.New("请先在设置中启用「手机音频」")
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return errors.New("未指定蓝牙设备")
	}

	in.mu.Lock()
	in.connecting = deviceID
	in.lastErr = ""
	devs := append([]Device(nil), in.lastDevs...)
	in.mu.Unlock()
	in.publishState(devs, "", false, deviceID, "")

	err := in.be.Connect(deviceID)

	in.mu.Lock()
	if in.connecting == deviceID {
		in.connecting = ""
	}
	if err != nil {
		in.lastErr = err.Error()
		in.env.Logf("手机音频连接失败: %v", err)
	} else {
		in.lastErr = ""
	}
	in.mu.Unlock()

	in.Poll()
	return err
}

// Disconnect closes the active Bluetooth audio connection.
func (in *instance) Disconnect() error {
	err := in.be.Disconnect()
	in.mu.Lock()
	in.connecting = ""
	if err != nil {
		in.lastErr = err.Error()
	} else {
		in.lastErr = ""
	}
	in.mu.Unlock()
	in.Poll()
	return err
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	if !in.enabled() {
		if _, opened := in.be.Active(); opened {
			_ = in.be.Disconnect()
		}
		in.mu.Lock()
		in.connecting = ""
		in.lastDevs = nil
		in.lastErr = ""
		in.autoTried = false
		in.mu.Unlock()
		in.env.Publish(core.Snapshot{
			At:     time.Now(),
			Status: core.StatusOffline,
		})
		return
	}

	devs, err := in.be.List()
	if err != nil {
		in.mu.Lock()
		prev := in.lastErr
		in.lastErr = err.Error()
		in.mu.Unlock()
		if prev != err.Error() {
			in.env.Logf("手机音频扫描失败: %v", err)
		}
		in.publishState(nil, "", false, "", err.Error())
		return
	}

	sort.Slice(devs, func(i, j int) bool {
		return strings.ToLower(devs[i].Name) < strings.ToLower(devs[j].Name)
	})

	activeID, opened := in.be.Active()

	in.mu.Lock()
	in.lastDevs = append([]Device(nil), devs...)
	connecting := in.connecting
	lastErr := in.lastErr
	autoPattern := strings.TrimSpace(in.env.Settings().Get("auto_connect"))
	shouldAuto := !opened && connecting == "" && !in.autoTried && autoPattern != ""
	var autoTarget string
	if shouldAuto {
		if target, ok := matchAutoDevice(devs, autoPattern); ok {
			in.autoTried = true
			autoTarget = target.ID
		}
	}
	in.mu.Unlock()

	if autoTarget != "" {
		go func() {
			_ = in.Connect(autoTarget)
		}()
	}

	in.publishState(devs, activeID, opened, connecting, lastErr)
}

func (in *instance) enabled() bool {
	if in.env == nil || in.env.Settings() == nil {
		return false
	}
	return in.env.Settings().Bool("enabled", false)
}

func matchAutoDevice(devs []Device, pattern string) (Device, bool) {
	needle := strings.ToLower(strings.TrimSpace(pattern))
	if needle == "" {
		return Device{}, false
	}
	for _, d := range devs {
		if strings.Contains(strings.ToLower(d.Name), needle) {
			return d, true
		}
	}
	return Device{}, false
}

func (in *instance) publishState(devs []Device, activeID string, opened bool, connectingID, errMsg string) {
	now := time.Now()
	audioDevs := make([]core.AudioDevice, 0, len(devs))
	activeName := ""
	connectingName := ""
	for _, d := range devs {
		isConn := opened && d.ID == activeID
		isBusy := connectingID != "" && d.ID == connectingID
		if isConn {
			activeName = d.Name
		}
		if isBusy {
			connectingName = d.Name
		}
		audioDevs = append(audioDevs, core.AudioDevice{
			ID:         d.ID,
			Name:       d.Name,
			Connected:  isConn,
			Connecting: isBusy,
		})
	}
	// Put connected device first so the detail list leads with what is playing.
	sort.SliceStable(audioDevs, func(i, j int) bool {
		if audioDevs[i].Connected != audioDevs[j].Connected {
			return audioDevs[i].Connected
		}
		if audioDevs[i].Connecting != audioDevs[j].Connecting {
			return audioDevs[i].Connecting
		}
		return false
	})

	var (
		text     string
		linkText string
		title    string
		detail   string
		subtitle string
		sev      core.Severity
		status   = core.StatusOK
		val      float64
	)

	switch {
	case opened:
		if activeName == "" {
			activeName = "已连接设备"
		}
		text = "播放中"
		linkText = "蓝牙音频"
		title = activeName
		detail = activeName
		subtitle = activeName + " · 正在通过电脑播放声音"
		sev = core.SeverityOK
		val = 100
	case connectingID != "":
		if connectingName == "" {
			connectingName = "手机"
		}
		text = "连接中"
		linkText = "蓝牙音频"
		title = connectingName
		detail = connectingName
		subtitle = "正在连接 " + connectingName
		sev = core.SeverityInfo
		val = 50
	case errMsg != "" && len(audioDevs) == 0:
		text = "不可用"
		linkText = "蓝牙"
		title = errMsg
		detail = errMsg
		subtitle = errMsg
		sev = core.SeverityWarn
		status = core.StatusError
		val = 25
	case len(audioDevs) == 0:
		text = "未配对"
		linkText = "蓝牙"
		title = "点此配对手机"
		detail = "点此配对手机"
		subtitle = "未发现支持蓝牙音频的已配对手机"
		sev = core.SeverityNone
	default:
		text = "就绪"
		if len(audioDevs) > 1 {
			linkText = fmt.Sprintf("蓝牙 · %d 台", len(audioDevs))
		} else {
			linkText = "蓝牙音频"
		}
		title = audioDevs[0].Name
		detail = audioDevs[0].Name
		subtitle = "点击设备即可把手机声音接到电脑播放"
		sev = core.SeverityNone
	}

	tipLines := make([]string, 0, len(audioDevs)+1)
	if opened {
		tipLines = append(tipLines, "正在播放："+activeName)
	} else if len(audioDevs) > 0 {
		tipLines = append(tipLines, fmt.Sprintf("已发现 %d 台蓝牙音频设备", len(audioDevs)))
	}
	for _, d := range audioDevs {
		tag := "未连接"
		if d.Connected {
			tag = "播放中"
		} else if d.Connecting {
			tag = "连接中"
		}
		tipLines = append(tipLines, fmt.Sprintf("%s · %s", d.Name, tag))
	}

	reading := core.Reading{
		ID:       "state",
		Label:    "手机音频",
		Value:    val,
		Unit:     core.UnitNone,
		Text:     text,
		Severity: sev,
		Badge:    linkText,
		Detail:   detail,
		Tooltip:  strings.Join(tipLines, "\n"),
		At:       now,
	}
	link := core.Reading{
		ID:    "link",
		Label: "连接",
		Text:  linkText,
		At:    now,
	}

	in.env.Publish(core.Snapshot{
		At:           now,
		Status:       status,
		Title:        title,
		Subtitle:     subtitle,
		Primary:      "state",
		Readings:     []core.Reading{reading, link},
		AudioDevices: audioDevs,
		Err:          errMsg,
	})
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
