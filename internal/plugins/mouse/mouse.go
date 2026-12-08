package mouse

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/hid"
	"seeall/internal/plugin"
)

// Manifest describes the plugin to the app.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "mouse",
		Name:            "鼠标",
		Summary:         "无线鼠标的电量、连接方式与 DPI",
		Kind:            plugin.KindDevice,
		Icon:            "mouse",
		DefaultInstance: "鼠标",
		// Battery, link and DPI are one mouse's readings: its page shows them
		// in one card.
		Combined: true,
		// No settings: a receiver is recognised by the collection it
		// broadcasts on, so there is no vendor number a person would have to
		// look up and type.
	}
}

// Plugin is the mouse monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance { return &instance{env: env} }

// instance listens to every receiver plugged in. A mouse broadcasts only on
// the channel it is connected to, and one machine can have several receivers
// (a standard one and a 4K one), so every battery channel is watched at once.
type instance struct {
	env *plugin.Env

	mu               sync.Mutex
	readers          []*hid.Reader
	featurePaths     map[string]bool
	device           string
	frame            Frame
	hasFrame         bool
	lastAt           time.Time
	staleAfter       time.Duration
	problem          string
	publishedOffline bool
	missCount        int
	started          bool
	quit             chan struct{}
	wake             chan struct{}
	wg               sync.WaitGroup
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
	in.wg.Add(1)
	go in.loop(quit, wake)
}

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	in.mu.Lock()
	quit := in.quit
	in.started = false
	in.quit = nil
	in.wake = nil
	in.mu.Unlock()
	if quit == nil {
		return
	}
	close(quit)
	// Cancel pending overlapped reads first so read() goroutines unblock
	// immediately, then wait for them to exit before closing OS handles.
	in.cancelReaders()
	in.wg.Wait()
	in.closeReaders()
}

// SetVisible wakes receiver discovery promptly when the panel opens without an
// active reader, instead of waiting out the idle backoff interval.
func (in *instance) SetVisible(visible bool) {
	if !visible {
		return
	}
	in.mu.Lock()
	needScan := len(in.readers) == 0 && len(in.featurePaths) == 0
	wake := in.wake
	in.mu.Unlock()
	if needScan && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// OnResume triggers receiver re-discovery and refreshes status after wake.
func (in *instance) OnResume() {
	in.mu.Lock()
	wake := in.wake
	in.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	in.publish()
}

// Poll implements plugin.Instance: the host's timer republishes the last
// frame, which keeps "2 秒前" honest even while the mouse is asleep.
func (in *instance) Poll() { in.publish() }

func (in *instance) loop(quit <-chan struct{}, wake <-chan struct{}) {
	defer in.wg.Done()
	in.ensureReaders()
	timer := time.NewTimer(in.scanInterval())
	defer timer.Stop()
	for {
		select {
		case <-quit:
			return
		case <-wake:
			in.ensureReaders()
			resetTimer(timer, in.scanInterval())
		case <-timer.C:
			in.ensureReaders()
			resetTimer(timer, in.scanInterval())
		}
	}
}

// scanInterval backs off HID enumeration so steady-state CPU/USB overhead stays
// near zero: 30s once a receiver is attached, and 3s -> 6s -> 15s -> 30s when
// no receiver is plugged in.
func (in *instance) scanInterval() time.Duration {
	in.mu.Lock()
	hasReaders := len(in.readers) > 0 || len(in.featurePaths) > 0
	misses := in.missCount
	in.mu.Unlock()
	if hasReaders {
		return 30 * time.Second
	}
	switch {
	case misses <= 1:
		return 3 * time.Second
	case misses == 2:
		return 6 * time.Second
	case misses == 3:
		return 15 * time.Second
	default:
		return 30 * time.Second
	}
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

// ensureReaders finds the battery channels on every receiver plugged in and
// starts one goroutine per channel that is not being read yet.
//
// The vendor a receiver comes from is not something the user knows or should
// have to type: a channel is recognised by the usage page it broadcasts on, so
// the mouse is picked up the moment its receiver is plugged in, whichever
// brand it is. The frame parser is the arbiter — a collection that does not
// send a state frame never becomes a reading.
func (in *instance) ensureReaders() {
	intfs, err := hid.Enumerate(func(i hid.Interface) bool {
		return IsBatteryChannel(i) || IsLogitechHIDPP(i) || IsCompXBattery(i) || IsRazerBattery(i) || IsSteelSeriesBattery(i)
	})
	if err != nil {
		in.fail(fmt.Sprintf("枚举 HID 设备失败：%v", err))
		return
	}

	// Deduplicate Logitech HID++ and Razer feature collections per receiver so
	// one receiver does not spawn competing pollers.
	intfs = selectMouseCollections(intfs)

	in.mu.Lock()
	known := make(map[string]bool, len(in.readers)+len(in.featurePaths))
	for _, r := range in.readers {
		known[r.Path()] = true
	}
	for p := range in.featurePaths {
		known[p] = true
	}
	in.mu.Unlock()

	// A channel that refuses to open is not worth a message of its own while
	// another one is reading: on a desk with several candidates, the one that
	// will not open is usually not the mouse.
	var openErr error
	for _, intf := range intfs {
		if known[intf.Path] {
			continue
		}
		name := strings.TrimSpace(intf.Product)
		if IsRazerBattery(intf) {
			in.mu.Lock()
			if in.featurePaths == nil {
				in.featurePaths = map[string]bool{}
			}
			in.featurePaths[intf.Path] = true
			problemCleared := in.problem
			in.problem = ""
			in.mu.Unlock()
			in.wg.Add(1)
			go in.readRazer(intf, name)
			if problemCleared != "" {
				in.publish()
			}
			continue
		}
		reader, err := hid.OpenReader(intf)
		if err != nil {
			openErr = err
			continue
		}
		// The receiver names the mouse it belongs to; the panel shows that
		// name rather than one guessed from the vendor ID. It is only shown
		// once this channel reports, so a candidate that never speaks cannot
		// rename the mouse.
		in.mu.Lock()
		in.readers = append(in.readers, reader)
		problemCleared := in.problem
		in.problem = ""
		in.mu.Unlock()
		in.wg.Add(1)
		switch {
		case IsLogitechHIDPP(intf):
			go in.readLogitech(reader, intf, name)
		case IsCompXBattery(intf):
			go in.readCompX(reader, intf, name)
		case IsSteelSeriesBattery(intf):
			go in.readSteelSeries(reader, intf, name)
		default:
			go in.read(reader, name)
		}
		if problemCleared != "" {
			in.publish()
		}
	}

	in.mu.Lock()
	count := len(in.readers) + len(in.featurePaths)
	if count > 0 {
		in.missCount = 0
		in.publishedOffline = false
	} else {
		in.missCount++
		in.hasFrame = false
	}
	in.mu.Unlock()
	if count > 0 {
		return
	}
	if openErr != nil {
		in.fail(fmt.Sprintf("打不开鼠标的电量通道：%v", openErr))
		return
	}
	in.fail("没找到鼠标的电量通道，确认接收器插好了")
}

func (in *instance) read(reader *hid.Reader, name string) {
	defer in.wg.Done()
	for {
		in.mu.Lock()
		quit := in.quit
		in.mu.Unlock()
		if quit == nil {
			return
		}
		select {
		case <-quit:
			return
		default:
		}

		// Stop() cancels pending overlapped I/O via closeReaders(), so a 5s
		// wait keeps idle wakeups minimal without delaying shutdown.
		report, err := reader.Read(5 * time.Second)
		if err != nil {
			in.mu.Lock()
			stopping := in.quit == nil
			in.mu.Unlock()
			if stopping {
				return
			}
			in.fail(fmt.Sprintf("读取中断：%v", err))
			in.dropReader(reader)
			return
		}
		if report == nil {
			continue
		}
		frame, ok := ParseFrame(report)
		if !ok {
			continue
		}
		in.mu.Lock()
		in.frame = frame
		in.hasFrame = true
		in.lastAt = time.Now()
		in.staleAfter = 15 * time.Second
		in.problem = ""
		// The mouse is named by the receiver that actually reported, not by
		// whichever candidate happened to open first.
		if name != "" {
			in.device = name
		}
		in.mu.Unlock()
		in.publish()
	}
}

func (in *instance) dropFeaturePath(path string) {
	in.mu.Lock()
	delete(in.featurePaths, path)
	in.mu.Unlock()
}

func (in *instance) dropReader(reader *hid.Reader) {
	reader.Close()
	in.mu.Lock()
	defer in.mu.Unlock()
	for i, r := range in.readers {
		if r == reader {
			in.readers = append(in.readers[:i], in.readers[i+1:]...)
			return
		}
	}
}

// fail records what went wrong, tells the panel and writes the log.
//
// Only a change is logged: ensureReaders runs every three seconds, so a
// receiver that is not plugged in would otherwise repeat the same line forever
// and the log would be one message with a thousand copies of itself. The panel
// keeps showing the problem while it lasts; the log records when it started.
func (in *instance) fail(text string) {
	in.mu.Lock()
	changed := in.problem != text
	needPublish := changed || !in.publishedOffline
	in.problem = text
	in.publishedOffline = true
	in.mu.Unlock()
	if changed {
		in.env.Logf("mouse: %s", text)
	}
	if needPublish {
		in.publish()
	}
}

func (in *instance) cancelReaders() {
	in.mu.Lock()
	readers := append([]*hid.Reader(nil), in.readers...)
	in.mu.Unlock()
	for _, r := range readers {
		r.Cancel()
	}
}

func (in *instance) closeReaders() {
	in.mu.Lock()
	readers := in.readers
	in.readers = nil
	in.mu.Unlock()
	for _, r := range readers {
		r.Close()
	}
}

// publish turns the last frame into a snapshot.
func (in *instance) publish() {
	in.mu.Lock()
	frame, hasFrame, lastAt, problem := in.frame, in.hasFrame, in.lastAt, in.problem
	staleAfter := in.staleAfter
	device := in.device
	in.mu.Unlock()
	if staleAfter <= 0 {
		staleAfter = 15 * time.Second
	}

	if device == "" {
		device = "无线鼠标"
	}
	now := time.Now()
	snap := core.Snapshot{At: now, Title: device, Primary: "battery"}
	if !hasFrame {
		snap.Status = core.StatusOffline
		snap.Subtitle = problem
		if snap.Subtitle == "" {
			snap.Subtitle = "等待接收器广播"
		}
		in.env.Publish(snap)
		return
	}

	age := now.Sub(lastAt)
	stale := age > staleAfter
	switch {
	case stale:
		snap.Status = core.StatusOffline
		snap.Subtitle = core.FormatDuration(age) + "没有更新"
	case frame.Battery <= 30:
		snap.Status = core.StatusWarn
	default:
		snap.Status = core.StatusOK
	}

	link := frame.LinkText()
	linkSeverity := core.SeverityOK
	if stale {
		link = "已断开"
		linkSeverity = core.SeverityOffline
		snap.Subtitle = "已断开"
	} else {
		snap.Subtitle = fmt.Sprintf("%s · %d%%", link, frame.Battery)
	}

	snap.Readings = []core.Reading{
		{
			ID: "battery", Label: "电量", Value: float64(frame.Battery), Unit: core.UnitPercent,
			Severity: batterySeverity(frame.Battery), Detail: core.FormatDuration(age),
		},
		{ID: "link", Label: "连接", Text: link, Severity: linkSeverity},
	}
	if frame.DPI > 0 {
		snap.Readings = append(snap.Readings, core.Reading{
			ID: "dpi", Label: "DPI", Value: float64(frame.DPI), Unit: core.UnitNone,
			Severity: core.SeverityNone, Detail: "来自状态帧",
		})
	}
	if frame.Charging {
		snap.Readings = append(snap.Readings, core.Reading{
			ID: "charging", Label: "供电", Text: "充电中", Severity: core.SeverityOK,
		})
	} else if frame.Wired() {
		snap.Readings = append(snap.Readings, core.Reading{
			ID: "charging", Label: "供电", Text: "有线", Severity: core.SeverityInfo,
		})
	}

	// The dashboard leads with the charge and what it means; a mouse that has
	// not reported for a while has no score at all, and the page then shows
	// the device's name instead of a number from a minute ago.
	if !stale {
		snap.Health, snap.HealthNote = mouseHealth(frame.Battery)
	}
	// The pills across the dashboard's header: what the mouse is, rather than
	// how much charge it has left.
	snap.Facts = []core.Fact{
		{Label: "连接", Value: link},
	}
	if frame.DPI > 0 {
		snap.Facts = append(snap.Facts, core.Fact{Label: "DPI", Value: core.FormatNumber(float64(frame.DPI))})
	}
	detail := core.FormatDuration(age)
	if frame.DPI > 0 {
		detail = fmt.Sprintf("DPI %s · %s", core.FormatNumber(float64(frame.DPI)), detail)
	}
	snap.Peripherals = []core.Peripheral{
		{
			Name:    device,
			Battery: int(frame.Battery),
			Link:    link,
			Detail:  detail,
		},
	}
	in.env.Publish(snap)
}
