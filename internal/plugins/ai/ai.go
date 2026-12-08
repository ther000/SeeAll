// Package ai watches local LLM inference runtimes (Ollama & LM Studio) with
// zero presence when neither service is running (HideWhenOffline). When a
// runtime is active, it reports loaded models, VRAM footprint, and supports
// one-click Ollama model unloading to reclaim GPU memory.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	defaultOllamaURL   = "http://127.0.0.1:11434"
	defaultLMStudioURL = "http://127.0.0.1:1234"

	visibleActiveInterval = 6 * time.Second
	hiddenActiveInterval  = 30 * time.Second
	idleVisibleInterval   = 20 * time.Second
	idleHiddenInterval    = 60 * time.Second
	probeTimeout          = 700 * time.Millisecond
	unloadTimeout         = 6 * time.Second
	maxBodyBytes          = 1 << 20
)

// Manifest describes the local AI inference plugin.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "ai",
		Name:            "本地 AI",
		Summary:         "Ollama / LM Studio 驻留显存模型与一键卸载",
		Kind:            plugin.KindNetwork,
		Icon:            "ai",
		DefaultInstance: "本地 AI",
		Combined:        true,
		HideWhenOffline: true,
		Settings: []plugin.Setting{
			{
				Key:         "endpoints",
				Label:       "推理地址",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "默认 Ollama / LM Studio，或填 llama-server / vLLM 地址",
				Description: "留空自动探测本机 11434 与 1234，支持 OpenAI 兼容 /v1/models，未启动自动隐藏",
				Wide:        true,
			},
		},
	}
}

// Plugin is the local AI runtime monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return &instance{
		env:     env,
		visible: true,
		client:  &http.Client{Timeout: probeTimeout},
	}
}

type instance struct {
	env    *plugin.Env
	client *http.Client

	mu             sync.Mutex
	started        bool
	visible        bool
	active         bool
	publishedEmpty bool
	ctx            context.Context
	cancel         context.CancelFunc
	wake           chan struct{}
	wg             sync.WaitGroup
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
		in.runOnce(ctx)
		timer := time.NewTimer(in.currentInterval())
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				in.runOnce(ctx)
				resetTimer(timer, in.currentInterval())
			case <-timer.C:
				in.runOnce(ctx)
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
	cancel := in.cancel
	in.cancel = nil
	in.wake = nil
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

// SetVisible adapts AI polling frequency to panel visibility.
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

// OnResume refreshes local AI runtime state promptly after wake.
func (in *instance) OnResume() { in.Poll() }

func (in *instance) currentInterval() time.Duration {
	in.mu.Lock()
	vis, active := in.visible, in.active
	in.mu.Unlock()
	if !active {
		if vis {
			return idleVisibleInterval
		}
		return idleHiddenInterval
	}
	if vis {
		return visibleActiveInterval
	}
	return hiddenActiveInterval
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

type endpointSpec struct {
	engine string // "Ollama" or "LM Studio"
	base   string
}

func parseEndpoints(raw string) []endpointSpec {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []endpointSpec{
			{engine: "Ollama", base: defaultOllamaURL},
			{engine: "LM Studio", base: defaultLMStudioURL},
		}
	}
	raw = strings.NewReplacer("，", ",", "；", ",", ";", ",", "\r", " ", "\n", " ", "\t", " ").Replace(raw)
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
	var out []endpointSpec
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimRight(strings.TrimSpace(p), "/")
		if p == "" {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(p), "http://") && !strings.HasPrefix(strings.ToLower(p), "https://") {
			p = "http://" + p
		}
		u, err := url.Parse(p)
		if err != nil || u.Host == "" {
			continue
		}
		base := u.String()
		if seen[base] {
			continue
		}
		seen[base] = true
		engine := "Auto"
		lower := strings.ToLower(p)
		switch {
		case u.Port() == "11434" || strings.Contains(lower, "ollama"):
			engine = "Ollama"
		case u.Port() == "1234" || strings.Contains(lower, "lmstudio"):
			engine = "LM Studio"
		case strings.Contains(lower, "vllm"):
			engine = "vLLM"
		case strings.Contains(lower, "llama"):
			engine = "llama.cpp"
		}
		out = append(out, endpointSpec{engine: engine, base: base})
	}
	return out
}

func (in *instance) runOnce(parent context.Context) {
	if parent.Err() != nil {
		return
	}
	specs := parseEndpoints(in.env.Settings().Get("endpoints"))
	ctx, cancel := context.WithTimeout(parent, probeTimeout+200*time.Millisecond)
	defer cancel()

	type probeRes struct {
		engine string
		online bool
		models []core.AIModel
	}
	results := make([]probeRes, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func(idx int, spec endpointSpec) {
			defer wg.Done()
			var models []core.AIModel
			var ok bool
			engine := spec.engine
			switch spec.engine {
			case "LM Studio":
				models, ok = queryLMStudio(ctx, in.client, spec.base)
			case "Ollama":
				models, ok = queryOllama(ctx, in.client, spec.base)
			case "vLLM", "llama.cpp":
				models, ok = queryOpenAICompat(ctx, in.client, spec.base, spec.engine)
			default:
				if m, hit := queryOllama(ctx, in.client, spec.base); hit {
					engine, models, ok = "Ollama", m, true
				} else if m, hit := queryLMStudio(ctx, in.client, spec.base); hit {
					engine, models, ok = "LM Studio", m, true
				} else if m, hit := queryOpenAICompat(ctx, in.client, spec.base, "OpenAI API"); hit {
					engine, models, ok = "OpenAI API", m, true
				}
			}
			results[idx] = probeRes{engine: engine, online: ok, models: models}
		}(i, sp)
	}
	wg.Wait()
	if parent.Err() != nil {
		return
	}

	var engines []string
	var models []core.AIModel
	for _, r := range results {
		if !r.online {
			continue
		}
		engines = append(engines, r.engine)
		models = append(models, r.models...)
	}

	if len(engines) == 0 {
		in.mu.Lock()
		in.active = false
		alreadyEmpty := in.publishedEmpty
		in.publishedEmpty = true
		in.mu.Unlock()
		if !alreadyEmpty {
			in.env.Publish(core.Snapshot{
				At:      time.Now(),
				Status:  core.StatusOffline,
				Primary: "models",
			})
		}
		return
	}

	in.mu.Lock()
	in.active = true
	in.publishedEmpty = false
	in.mu.Unlock()
	in.env.Publish(snapshotFor(engines, models, time.Now()))
}

func queryOllama(ctx context.Context, client *http.Client, base string) ([]core.AIModel, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/ps", nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, false
	}
	var payload struct {
		Models []struct {
			Name     string  `json:"name"`
			Model    string  `json:"model"`
			Size     float64 `json:"size"`
			SizeVRAM float64 `json:"size_vram"`
			Details  struct {
				ParameterSize     string `json:"parameter_size"`
				QuantizationLevel string `json:"quantization_level"`
			} `json:"details"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, false
	}
	out := make([]core.AIModel, 0, len(payload.Models))
	for _, m := range payload.Models {
		name := m.Name
		if name == "" {
			name = m.Model
		}
		if name == "" {
			continue
		}
		out = append(out, core.AIModel{
			Engine:    "Ollama",
			Endpoint:  base,
			Name:      name,
			SizeBytes: m.Size,
			VRAMBytes: m.SizeVRAM,
			ParamSize: m.Details.ParameterSize,
			Quant:     m.Details.QuantizationLevel,
			CanUnload: true,
		})
	}
	return out, true
}

func queryLMStudio(ctx context.Context, client *http.Client, base string) ([]core.AIModel, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v0/models", nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, false
	}
	var payload struct {
		Data []struct {
			ID           string `json:"id"`
			State        string `json:"state"`
			Quantization string `json:"quantization"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, false
	}
	var out []core.AIModel
	for _, m := range payload.Data {
		if strings.EqualFold(m.State, "loaded") && m.ID != "" {
			out = append(out, core.AIModel{
				Engine:    "LM Studio",
				Endpoint:  base,
				Name:      m.ID,
				Quant:     m.Quantization,
				CanUnload: true,
			})
		}
	}
	return out, true
}

func queryOpenAICompat(ctx context.Context, client *http.Client, base, engine string) ([]core.AIModel, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, false
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Data == nil {
		return nil, false
	}
	out := make([]core.AIModel, 0, len(payload.Data))
	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		out = append(out, core.AIModel{
			Engine:   engine,
			Endpoint: base,
			Name:     id,
		})
	}
	return out, true
}

func snapshotFor(engines []string, models []core.AIModel, at time.Time) core.Snapshot {
	badge := engines[0]
	if len(engines) > 1 {
		badge = fmt.Sprintf("%d 引擎", len(engines))
	}

	var totalVRAM float64
	var tipLines []string
	for _, m := range models {
		totalVRAM += m.VRAMBytes
		line := m.Name
		if m.VRAMBytes > 0 {
			line += " · 显存 " + core.FormatBytes(m.VRAMBytes)
		}
		tipLines = append(tipLines, line)
	}

	lead := core.Reading{
		ID:       "models",
		Label:    "模型",
		Severity: core.SeverityOK,
		Tooltip:  strings.Join(tipLines, "\n"),
		At:       at,
	}
	title := ""
	asideText := ""

	switch {
	case len(models) == 0:
		lead.Text = "空闲"
		lead.Severity = core.SeverityInfo
		title = strings.Join(engines, " / ") + " 已就绪"
	case totalVRAM > 0:
		lead.Value = totalVRAM
		lead.Unit = core.UnitBytes
		asideText = fmt.Sprintf("%d 模型", len(models))
		title = models[0].Name
		if len(models) > 1 {
			title = fmt.Sprintf("%s 等 %d 个", models[0].Name, len(models))
		}
	default:
		lead.Value = float64(len(models))
		lead.Text = fmt.Sprintf("%d 模型", len(models))
		title = models[0].Name
	}

	readings := []core.Reading{
		lead,
		{ID: "link", Label: "引擎", Text: badge, Severity: lead.Severity, At: at},
	}
	if asideText != "" {
		readings = append(readings, core.Reading{
			ID: "count", Label: "", Text: asideText, Severity: core.SeverityNone, At: at,
		})
	}

	return core.Snapshot{
		At:       at,
		Status:   core.StatusOK,
		Title:    title,
		Subtitle: fmt.Sprintf("%s · %d 个已加载模型", strings.Join(engines, " / "), len(models)),
		Primary:  "models",
		Readings: readings,
		AIModels: models,
	}
}

// UnloadModel evicts a loaded model from Ollama or LM Studio VRAM.
func UnloadModel(engine, endpoint, model string) error {
	if strings.EqualFold(strings.TrimSpace(engine), "LM Studio") {
		return UnloadLMStudioModel(endpoint, model)
	}
	return UnloadOllamaModel(endpoint, model)
}

// UnloadLMStudioModel attempts to unload a model from LM Studio via its REST
// API (POST /api/v1/models/unload, falling back to DELETE /api/v0/models/{id}).
func UnloadLMStudioModel(endpoint, model string) error {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		endpoint = defaultLMStudioURL
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("模型名为空")
	}
	payload, err := json.Marshal(map[string]any{"instance_id": model})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), unloadTimeout)
	defer cancel()
	client := &http.Client{Timeout: unloadTimeout}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/models/unload", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
		return nil
	}

	req2, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint+"/api/v0/models/"+url.PathEscape(model), nil)
	if err != nil {
		return err
	}
	resp2, err := client.Do(req2)
	if err != nil {
		return err
	}
	resp2.Body.Close()
	if resp2.StatusCode == http.StatusOK || resp2.StatusCode == http.StatusNoContent {
		return nil
	}
	return errors.New("当前 LM Studio 版本未开放 API 卸载，请在 LM Studio 界面操作")
}

// UnloadOllamaModel asks a local Ollama instance to immediately evict model
// from GPU VRAM by posting keep_alive=0 to /api/generate.
func UnloadOllamaModel(endpoint, model string) error {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		endpoint = defaultOllamaURL
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("模型名为空")
	}
	payload, err := json.Marshal(map[string]any{
		"model":      model,
		"keep_alive": 0,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), unloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/generate", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: unloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Ollama 返回状态 %d", resp.StatusCode)
	}
	return nil
}
