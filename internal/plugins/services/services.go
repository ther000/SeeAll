// Package services probes user-configured HTTP URLs or local TCP endpoints
// (such as a home NAS, local Ollama/LLM port, or staging site) and surfaces
// their availability and latency as a single SeeAll service card.
//
// When no targets are configured, the plugin stays offline with no readings
// and Manifest.HideWhenOffline keeps it off the dashboard until needed.
package services

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	pollInterval = 30 * time.Second
	probeTimeout = 3 * time.Second
	maxTargets   = 12
)

// Target is one parsed endpoint to probe.
type Target struct {
	Name  string // human-facing label
	Raw   string // original target string
	IsTCP bool   // true for host:port TCP dial, false for HTTP(S)
	Addr  string // host:port for TCP or full URL for HTTP(S)
}

// Result is one completed probe for a Target.
type Result struct {
	Target Target
	OK     bool
	RTTMs  int
	Status string // e.g. "200", "TCP", "超时", "502"
}

// Manifest describes the service monitor plugin.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "services",
		Name:            "服务",
		Summary:         "常用网址与本地端口的在线状态与延迟",
		Kind:            plugin.KindNetwork,
		Icon:            "service",
		DefaultInstance: "服务",
		Combined:        true,
		HideWhenOffline: true,
		Settings: []plugin.Setting{
			{
				Key:         "targets",
				Label:       "探活目标",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "IP:端口 或 https://...",
				Description: "逗号或空格隔开，支持 名称=地址，留空停用",
				Wide:        true,
			},
			{
				Key:         "insecure",
				Label:       "跳过证书校验",
				Type:        plugin.SettingBool,
				Default:     "false",
				Description: "允许自签名 HTTPS（NAS / 路由器 / 内网服务）",
			},
		},
	}
}

// Plugin is the service monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return &instance{
		env: env,
	}
}

type instance struct {
	env            *plugin.Env
	probe          func(context.Context, Target) Result
	mu             sync.Mutex
	started        bool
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
	ctx := in.ctx
	wake := in.wake
	in.wg.Add(1)
	in.mu.Unlock()

	go func() {
		defer in.wg.Done()
		hasTargets := in.runOnce(ctx)
		timer := time.NewTimer(pollInterval)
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
				hasTargets = in.runOnce(ctx)
				if hasTargets {
					resetTimer(timer, pollInterval)
				} else {
					stopTimer(timer)
				}
			case <-tick:
				hasTargets = in.runOnce(ctx)
				if hasTargets {
					resetTimer(timer, pollInterval)
				} else {
					stopTimer(timer)
				}
			}
		}
	}()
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

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	in.mu.Lock()
	if !in.started {
		in.mu.Unlock()
		return
	}
	in.started = false
	cancel := in.cancel
	in.cancel = nil
	in.wake = nil
	in.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	in.wg.Wait()
}

// Poll implements plugin.Instance. When running, it wakes the background worker
// without blocking the caller (e.g. the UI thread after a settings edit).
func (in *instance) Poll() {
	in.mu.Lock()
	wake := in.wake
	started := in.started
	in.mu.Unlock()
	if started && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
		return
	}
	in.runOnce(context.Background())
}

// OnResume immediately re-probes configured endpoints after system wake.
func (in *instance) OnResume() {
	if strings.TrimSpace(in.env.Settings().Get("targets")) != "" {
		in.Poll()
	}
}

func (in *instance) runOnce(parent context.Context) bool {
	if parent.Err() != nil {
		return false
	}
	raw := strings.TrimSpace(in.env.Settings().Get("targets"))
	targets := ParseTargets(raw)
	if len(targets) == 0 {
		in.mu.Lock()
		alreadyEmpty := in.publishedEmpty
		in.publishedEmpty = true
		in.mu.Unlock()
		if !alreadyEmpty {
			in.env.Publish(core.Snapshot{
				At:      time.Now(),
				Status:  core.StatusOffline,
				Primary: "online",
			})
		}
		return false
	}
	in.mu.Lock()
	in.publishedEmpty = false
	in.mu.Unlock()

	ctx, cancel := context.WithTimeout(parent, probeTimeout+500*time.Millisecond)
	defer cancel()

	insecure := in.env.Settings().Bool("insecure", false)
	probeFn := in.probe
	if probeFn == nil {
		probeFn = func(c context.Context, t Target) Result {
			return probeTargetWithTLS(c, t, insecure)
		}
	}

	results := make([]Result, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t Target) {
			defer wg.Done()
			results[idx] = probeFn(ctx, t)
		}(i, tgt)
	}
	wg.Wait()
	if parent.Err() != nil {
		return true
	}

	snap := snapshotFor(results, time.Now())
	if snap.Status == core.StatusError {
		msg := snap.Subtitle
		in.mu.Lock()
		if in.lastLog != msg {
			in.lastLog = msg
			in.env.Logf("services: %s", msg)
		}
		in.mu.Unlock()
	} else {
		in.mu.Lock()
		in.lastLog = ""
		in.mu.Unlock()
	}
	in.env.Publish(snap)
	return true
}

// ParseTargets splits a comma/semicolon/whitespace-separated target list into
// up to maxTargets normalized HTTP(S) or TCP endpoints.
func ParseTargets(raw string) []Target {
	raw = strings.NewReplacer("，", ",", "；", ",", ";", ",", "\r", " ", "\n", " ", "\t", " ").Replace(raw)
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' '
	})
	out := make([]Target, 0, len(parts))
	seen := map[string]bool{}
	for _, item := range parts {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name := ""
		addr := item
		if eq := strings.IndexByte(item, '='); eq > 0 && eq < len(item)-1 {
			// Only split name=addr when the left side is not already a URL scheme.
			left := strings.TrimSpace(item[:eq])
			if !strings.Contains(left, "://") && !strings.Contains(left, "?") {
				name = left
				addr = strings.TrimSpace(item[eq+1:])
			}
		}
		t, ok := normalizeTarget(name, addr)
		if !ok || seen[t.Addr] {
			continue
		}
		seen[t.Addr] = true
		out = append(out, t)
		if len(out) >= maxTargets {
			break
		}
	}
	return out
}

func normalizeTarget(name, raw string) (Target, bool) {
	if raw == "" {
		return Target{}, false
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return Target{}, false
		}
		if name == "" {
			name = u.Host
		}
		return Target{Name: name, Raw: raw, IsTCP: false, Addr: u.String()}, true
	}
	// host:port -> TCP probe (e.g. "127.0.0.1:11434", "localhost:8080")
	if host, port, err := net.SplitHostPort(raw); err == nil && host != "" && port != "" {
		if name == "" {
			name = raw
		}
		return Target{Name: name, Raw: raw, IsTCP: true, Addr: net.JoinHostPort(host, port)}, true
	}
	// Bare domain without scheme -> default to HTTPS.
	if strings.Contains(raw, ".") && !strings.ContainsAny(raw, " /\\") {
		u := "https://" + raw
		if name == "" {
			name = raw
		}
		return Target{Name: name, Raw: raw, IsTCP: false, Addr: u}, true
	}
	return Target{}, false
}

var probeHTTPClient = &http.Client{
	Timeout: probeTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

var probeInsecureHTTPClient = &http.Client{
	Timeout: probeTimeout,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
	CheckRedirect: probeHTTPClient.CheckRedirect,
}

func probeTarget(ctx context.Context, t Target) Result {
	return probeTargetWithTLS(ctx, t, false)
}

func probeTargetWithTLS(ctx context.Context, t Target, insecureSkipVerify bool) Result {
	start := time.Now()
	if t.IsTCP {
		dialer := net.Dialer{Timeout: probeTimeout}
		conn, err := dialer.DialContext(ctx, "tcp", t.Addr)
		rtt := int(time.Since(start).Milliseconds())
		if err != nil {
			return Result{Target: t, OK: false, RTTMs: -1, Status: "不可达"}
		}
		conn.Close()
		return Result{Target: t, OK: true, RTTMs: rtt, Status: "TCP"}
	}

	client := probeHTTPClient
	if insecureSkipVerify {
		client = probeInsecureHTTPClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, t.Addr, nil)
	if err != nil {
		return Result{Target: t, OK: false, RTTMs: -1, Status: "无效地址"}
	}
	req.Header.Set("User-Agent", "SeeAll/1.0")
	resp, err := client.Do(req)
	if err == nil && (resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented) {
		resp.Body.Close()
		reqGet, _ := http.NewRequestWithContext(ctx, http.MethodGet, t.Addr, nil)
		if reqGet != nil {
			reqGet.Header.Set("User-Agent", "SeeAll/1.0")
			resp, err = client.Do(reqGet)
		}
	}
	rtt := int(time.Since(start).Milliseconds())
	if err != nil {
		status := "不可达"
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			status = "超时"
		}
		return Result{Target: t, OK: false, RTTMs: -1, Status: status}
	}
	resp.Body.Close()
	ok := resp.StatusCode >= 200 && resp.StatusCode < 400
	return Result{
		Target: t,
		OK:     ok,
		RTTMs:  rtt,
		Status: fmt.Sprintf("HTTP %d", resp.StatusCode),
	}
}

func snapshotFor(results []Result, at time.Time) core.Snapshot {
	total := len(results)
	if total == 0 {
		return core.Snapshot{At: at, Status: core.StatusOffline, Primary: "online"}
	}
	up := 0
	sumRTT := 0
	var downNames []string
	var tipLines []string
	readings := make([]core.Reading, 0, total+2)

	for _, r := range results {
		if r.OK {
			up++
			sumRTT += r.RTTMs
			ms := "<1 ms"
			if r.RTTMs > 0 {
				ms = fmt.Sprintf("%d ms", r.RTTMs)
			}
			tipLines = append(tipLines, fmt.Sprintf("%s · 在线 (%s)", r.Target.Name, ms))
		} else {
			downNames = append(downNames, r.Target.Name)
			tipLines = append(tipLines, fmt.Sprintf("%s · %s", r.Target.Name, r.Status))
		}
	}

	pct := 100.0 * float64(up) / float64(total)
	sev := core.SeverityOK
	status := core.StatusOK
	linkBadge := "全部在线"
	title := ""
	subtitle := ""

	if up == total {
		avg := 0
		if up > 0 {
			avg = sumRTT / up
		}
		if avg <= 0 {
			linkBadge = "<1 ms"
		} else {
			linkBadge = fmt.Sprintf("%d ms", avg)
		}
		if total == 1 {
			title = results[0].Target.Name
		} else {
			title = fmt.Sprintf("%s 等 %d 项正常", results[0].Target.Name, total)
		}
		subtitle = fmt.Sprintf("%d/%d 在线 · 平均 %s", up, total, linkBadge)
	} else {
		sev = core.SeverityCritical
		status = core.StatusError
		linkBadge = fmt.Sprintf("%d 项异常", len(downNames))
		title = strings.Join(downNames, "、") + " 不可达"
		subtitle = fmt.Sprintf("%d/%d 在线 · %s", up, total, title)
	}

	readings = append(readings,
		core.Reading{
			ID:       "online",
			Label:    "在线",
			Value:    pct,
			Unit:     core.UnitPercent,
			Text:     fmt.Sprintf("%d/%d", up, total),
			Severity: sev,
			Detail:   subtitle,
			Tooltip:  strings.Join(tipLines, "\n"),
			At:       at,
		},
		core.Reading{
			ID:       "link",
			Label:    "状态",
			Text:     linkBadge,
			Severity: sev,
			At:       at,
		},
	)
	for i, r := range results {
		val := r.Status
		rSev := core.SeverityCritical
		if r.OK {
			rSev = core.SeverityOK
			ms := "<1 ms"
			if r.RTTMs > 0 {
				ms = fmt.Sprintf("%d ms", r.RTTMs)
			}
			val = fmt.Sprintf("%s · %s", r.Status, ms)
		}
		readings = append(readings, core.Reading{
			ID:       fmt.Sprintf("svc_%d", i),
			Label:    r.Target.Name,
			Text:     val,
			Detail:   r.Target.Addr,
			Severity: rSev,
			At:       at,
		})
	}

	return core.Snapshot{
		At:       at,
		Status:   status,
		Title:    title,
		Subtitle: subtitle,
		Primary:  "online",
		Readings: readings,
	}
}
