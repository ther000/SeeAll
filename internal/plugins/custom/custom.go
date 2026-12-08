// Package custom watches user-defined HTTP(S) JSON endpoints or local commands
// (prefixed with "cmd:") so any external metric — API balance, UPS charge, CI
// status, or sensor script — integrates into SeeAll's cards, waveforms, and
// tray alerts. When unconfigured, it stays offline and hidden (HideWhenOffline).
package custom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	defaultInterval = 60 * time.Second
	hiddenMinWait   = 2 * time.Minute
	fetchTimeout    = 5 * time.Second
	maxSources      = 8
	maxBodyBytes    = 64 << 10
)

// Source is one parsed user-configured custom metric source.
type Source struct {
	Name    string
	Raw     string
	IsCmd   bool
	Command string
	URL     string
}

// Payload is the JSON schema a custom HTTP endpoint or command may emit.
type Payload struct {
	Value    *float64 `json:"value"`
	Unit     string   `json:"unit"`
	Text     string   `json:"text"`
	Badge    string   `json:"badge"`
	Detail   string   `json:"detail"`
	Severity string   `json:"severity"`
}

// Result is one completed fetch for a Source.
type Result struct {
	Source   Source
	OK       bool
	Value    float64
	HasValue bool
	Unit     core.Unit
	Text     string
	Badge    string
	Detail   string
	Severity core.Severity
	Err      string
	RTTMs    int
}

type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.max - l.buf.Len()
	if rem <= 0 {
		return len(p), nil
	}
	if len(p) > rem {
		p = p[:rem]
	}
	_, err := l.buf.Write(p)
	return len(p), err
}

// Manifest describes the custom data source plugin.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "custom",
		Name:            "自定义",
		Summary:         "接入任意 HTTP JSON 或本机命令指标",
		Kind:            plugin.KindNetwork,
		Icon:            "service",
		DefaultInstance: "自定义",
		Combined:        true,
		HideWhenOffline: true,
		Settings: []plugin.Setting{
			{
				Key:         "sources",
				Label:       "数据源",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "名称=https://... 或 名称=cmd:命令",
				Description: "逗号或换行隔开，返回 JSON({value,unit,badge,severity}) 或纯数值，留空停用",
				Wide:        true,
			},
			{
				Key:         "interval",
				Label:       "刷新间隔",
				Type:        plugin.SettingChoice,
				Default:     "60",
				Description: "窗口隐藏时自动降频以节省功耗",
				Options: []plugin.Option{
					{Value: "30", Label: "30 秒"},
					{Value: "60", Label: "1 分钟"},
					{Value: "300", Label: "5 分钟"},
				},
			},
		},
	}
}

// Plugin is the generic custom data source monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return &instance{
		env:     env,
		visible: true,
		client:  &http.Client{Timeout: fetchTimeout},
	}
}

type instance struct {
	env            *plugin.Env
	client         *http.Client
	fetch          func(context.Context, Source) Result
	mu             sync.Mutex
	started        bool
	visible        bool
	publishedEmpty bool
	ctx            context.Context
	cancel         context.CancelFunc
	wake           chan struct{}
	wg             sync.WaitGroup
	lastLog        string
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	in.mu.Lock()
	if in.started {
		in.mu.Unlock()
		return
	}
	in.started = true
	in.ctx, in.cancel = context.WithCancel(context.Background())
	in.wake = make(chan struct{}, 1)
	ctx, wake := in.ctx, in.wake
	in.wg.Add(1)
	in.mu.Unlock()

	go func() {
		defer in.wg.Done()
		active := in.runOnce(ctx)
		timer := time.NewTimer(in.nextWait())
		if !active {
			stopTimer(timer)
		}
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				active = in.runOnce(ctx)
				if active {
					resetTimer(timer, in.nextWait())
				} else {
					stopTimer(timer)
				}
			case <-timer.C:
				active = in.runOnce(ctx)
				if active {
					resetTimer(timer, in.nextWait())
				} else {
					stopTimer(timer)
				}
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
	cancel := in.cancel
	in.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	in.wg.Wait()
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	in.mu.Lock()
	wake := in.wake
	in.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// SetVisible lowers polling cadence while the window is hidden.
func (in *instance) SetVisible(visible bool) {
	in.mu.Lock()
	changed := in.visible != visible
	in.visible = visible
	wake := in.wake
	in.mu.Unlock()
	if changed && visible && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// OnResume refreshes configured custom sources after sleep/wake.
func (in *instance) OnResume() { in.Poll() }

func (in *instance) nextWait() time.Duration {
	sec, err := strconv.Atoi(strings.TrimSpace(in.env.Settings().Get("interval")))
	d := defaultInterval
	if err == nil && sec >= 10 && sec <= 3600 {
		d = time.Duration(sec) * time.Second
	}
	in.mu.Lock()
	vis := in.visible
	in.mu.Unlock()
	if !vis && d < hiddenMinWait {
		return hiddenMinWait
	}
	return d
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

// ParseSources splits user-configured sources ("名称=https://...", "名称=cmd:...").
func ParseSources(raw string) []Source {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	raw = strings.NewReplacer("，", ",", "；", ",", ";", ",", "\r\n", "\n", "\r", "\n").Replace(raw)
	var entries []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Keep commas inside cmd: commands intact when one source per line.
		if strings.Contains(strings.ToLower(line), "cmd:") {
			entries = append(entries, line)
			continue
		}
		for _, part := range strings.Split(line, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				entries = append(entries, part)
			}
		}
	}

	var out []Source
	for _, entry := range entries {
		if len(out) >= maxSources {
			break
		}
		src, ok := parseOneSource(entry)
		if ok {
			out = append(out, src)
		}
	}
	return out
}

func parseOneSource(entry string) (Source, bool) {
	name := ""
	target := strings.TrimSpace(entry)
	if target == "" {
		return Source{}, false
	}
	if idx := strings.IndexByte(target, '='); idx > 0 {
		left := strings.TrimSpace(target[:idx])
		right := strings.TrimSpace(target[idx+1:])
		if left != "" && right != "" && !strings.Contains(left, "://") {
			name = left
			target = right
		}
	}
	lower := strings.ToLower(target)
	if strings.HasPrefix(lower, "cmd:") {
		cmdStr := strings.TrimSpace(target[4:])
		if cmdStr == "" {
			return Source{}, false
		}
		if name == "" {
			fields := strings.Fields(cmdStr)
			if len(fields) > 0 {
				name = fields[0]
			} else {
				name = "命令"
			}
		}
		return Source{Name: name, Raw: entry, IsCmd: true, Command: cmdStr}, true
	}
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		target = "https://" + target
	}
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return Source{}, false
	}
	if name == "" {
		name = u.Hostname()
	}
	return Source{Name: name, Raw: entry, URL: u.String()}, true
}

func (in *instance) runOnce(parent context.Context) bool {
	sources := ParseSources(in.env.Settings().Get("sources"))
	if len(sources) == 0 {
		in.mu.Lock()
		already := in.publishedEmpty
		in.publishedEmpty = true
		in.mu.Unlock()
		if !already {
			in.env.Publish(core.Snapshot{
				At:      time.Now(),
				Status:  core.StatusOffline,
				Primary: "custom",
			})
		}
		return false
	}

	in.mu.Lock()
	in.publishedEmpty = false
	in.mu.Unlock()

	results := make([]Result, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func(idx int, s Source) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(parent, fetchTimeout)
			defer cancel()
			if in.fetch != nil {
				results[idx] = in.fetch(ctx, s)
			} else {
				results[idx] = in.fetchSource(ctx, s)
			}
		}(i, src)
	}
	wg.Wait()
	if parent.Err() != nil {
		return true
	}

	snap := snapshotFor(results, time.Now())
	in.logFailures(results)
	in.env.Publish(snap)
	return true
}

func (in *instance) logFailures(results []Result) {
	var failed []string
	for _, r := range results {
		if !r.OK {
			failed = append(failed, fmt.Sprintf("%s(%s)", r.Source.Name, r.Err))
		}
	}
	msg := strings.Join(failed, ", ")
	in.mu.Lock()
	prev := in.lastLog
	in.lastLog = msg
	in.mu.Unlock()
	if msg != "" && msg != prev {
		in.env.Logf("custom: 数据源获取失败：%s", msg)
	}
}

func (in *instance) fetchSource(ctx context.Context, src Source) Result {
	start := time.Now()
	var body []byte
	var err error
	if src.IsCmd {
		body, err = runLocalCommand(ctx, src.Command)
	} else {
		body, err = in.fetchHTTP(ctx, src.URL)
	}
	rtt := int(time.Since(start).Milliseconds())
	if err != nil {
		return Result{
			Source:   src,
			OK:       false,
			Err:      shortErr(err),
			Severity: core.SeverityCritical,
			RTTMs:    rtt,
		}
	}
	res := parseResponse(src, body)
	res.RTTMs = rtt
	return res
}

func (in *instance) fetchHTTP(ctx context.Context, addr string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain")
	resp, err := in.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
}

// parseResponse decodes either a JSON Payload or a plain numeric/short text line.
func parseResponse(src Source, body []byte) Result {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return Result{
			Source:   src,
			OK:       false,
			Err:      "空响应",
			Severity: core.SeverityWarn,
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		var p Payload
		if err := json.Unmarshal([]byte(trimmed), &p); err == nil {
			res := Result{
				Source:   src,
				OK:       true,
				Unit:     core.Unit(strings.TrimSpace(p.Unit)),
				Text:     strings.TrimSpace(p.Text),
				Badge:    strings.TrimSpace(p.Badge),
				Detail:   strings.TrimSpace(p.Detail),
				Severity: parseSeverity(p.Severity),
			}
			if p.Value != nil {
				res.Value = *p.Value
				res.HasValue = true
			}
			if !res.HasValue && res.Text == "" {
				res.Text = "正常"
			}
			return res
		}
	}
	first := trimmed
	if nl := strings.IndexAny(first, "\r\n"); nl >= 0 {
		first = strings.TrimSpace(first[:nl])
	}
	if v, err := strconv.ParseFloat(first, 64); err == nil {
		return Result{
			Source:   src,
			OK:       true,
			Value:    v,
			HasValue: true,
			Severity: core.SeverityOK,
		}
	}
	if len([]rune(first)) > 24 {
		first = string([]rune(first)[:24]) + "…"
	}
	return Result{
		Source:   src,
		OK:       true,
		Text:     first,
		Severity: core.SeverityOK,
	}
}

func parseSeverity(raw string) core.Severity {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "warn", "warning":
		return core.SeverityWarn
	case "crit", "critical", "error", "danger":
		return core.SeverityCritical
	case "info":
		return core.SeverityInfo
	case "offline":
		return core.SeverityOffline
	default:
		return core.SeverityOK
	}
}

func shortErr(err error) string {
	s := err.Error()
	if strings.Contains(s, "deadline exceeded") || strings.Contains(s, "timeout") {
		return "超时"
	}
	if len([]rune(s)) > 28 {
		return string([]rune(s)[:28]) + "…"
	}
	return s
}

func snapshotFor(results []Result, at time.Time) core.Snapshot {
	leadIdx := 0
	worst := core.SeverityOK
	okCount := 0
	var tipLines []string
	var readings []core.Reading

	for i, r := range results {
		if r.OK {
			okCount++
		}
		if severityRank(r.Severity) > severityRank(worst) {
			worst = r.Severity
			leadIdx = i
		}
		disp := formatResultDisplay(r)
		line := fmt.Sprintf("%s: %s", r.Source.Name, disp)
		if r.Badge != "" {
			line += " · " + r.Badge
		}
		if r.Detail != "" {
			line += " · " + r.Detail
		}
		tipLines = append(tipLines, line)
	}

	lead := results[leadIdx]
	leadReading := core.Reading{
		ID:       "custom",
		Label:    lead.Source.Name,
		Value:    lead.Value,
		Unit:     lead.Unit,
		Text:     lead.Text,
		Severity: worst,
		Badge:    lead.Badge,
		Detail:   lead.Detail,
		Tooltip:  strings.Join(tipLines, "\n"),
		At:       at,
	}
	if !lead.OK {
		leadReading.Text = "异常"
		leadReading.Detail = lead.Err
	}

	linkText := lead.Badge
	if linkText == "" {
		if len(results) > 1 {
			linkText = fmt.Sprintf("%d/%d 在线", okCount, len(results))
		} else if lead.OK {
			linkText = "正常"
		} else {
			linkText = lead.Err
		}
	}

	readings = append(readings,
		leadReading,
		core.Reading{
			ID:       "link",
			Label:    "状态",
			Text:     linkText,
			Severity: worst,
			At:       at,
		},
	)
	for i, r := range results {
		det := r.Detail
		if !r.OK {
			det = r.Err
		} else if det == "" && r.RTTMs > 0 {
			det = fmt.Sprintf("%d ms", r.RTTMs)
		}
		txt := r.Text
		if !r.OK {
			txt = "失败"
		}
		readings = append(readings, core.Reading{
			ID:       fmt.Sprintf("item.%d", i),
			Label:    r.Source.Name,
			Value:    r.Value,
			Unit:     r.Unit,
			Text:     txt,
			Badge:    r.Badge,
			Detail:   det,
			Severity: r.Severity,
			At:       at,
		})
	}

	status := core.StatusOK
	switch worst {
	case core.SeverityCritical:
		status = core.StatusError
	case core.SeverityWarn:
		status = core.StatusWarn
	}

	title := lead.Source.Name
	if len(results) > 1 {
		title = fmt.Sprintf("%s 等 %d 项", lead.Source.Name, len(results))
	}
	if lead.Detail != "" && len(results) == 1 {
		title = lead.Source.Name + " · " + lead.Detail
	}

	return core.Snapshot{
		At:       at,
		Status:   status,
		Title:    title,
		Subtitle: fmt.Sprintf("在线 %d / 共 %d 个自定义数据源", okCount, len(results)),
		Primary:  "custom",
		Readings: readings,
	}
}

func formatResultDisplay(r Result) string {
	if !r.OK {
		return "失败(" + r.Err + ")"
	}
	if r.Text != "" {
		return r.Text
	}
	return core.Reading{Value: r.Value, Unit: r.Unit}.Format()
}

func severityRank(s core.Severity) int {
	switch s {
	case core.SeverityCritical:
		return 3
	case core.SeverityWarn:
		return 2
	case core.SeverityInfo:
		return 1
	default:
		return 0
	}
}
