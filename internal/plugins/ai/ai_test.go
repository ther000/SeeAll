package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

func TestQueryOllamaLMStudioAndUnload(t *testing.T) {
	unloadedModel := ""
	unloadedKeepAlive := -1.0
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			w.Write([]byte(`{"models":[{"name":"qwen2.5:14b","size":9000000000,"size_vram":8589934592,"details":{"parameter_size":"14B","quantization_level":"Q4_K_M"}}]}`))
		case "/api/generate":
			var body struct {
				Model     string  `json:"model"`
				KeepAlive float64 `json:"keep_alive"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			unloadedModel = body.Model
			unloadedKeepAlive = body.KeepAlive
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollamaSrv.Close()

	lmsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v0/models" {
			w.Write([]byte(`{"data":[{"id":"llama-3.2-3b","state":"loaded","quantization":"Q8_0"},{"id":"unloaded-model","state":"not-loaded"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer lmsSrv.Close()

	models, ok := queryOllama(context.Background(), ollamaSrv.Client(), ollamaSrv.URL)
	if !ok || len(models) != 1 || models[0].Name != "qwen2.5:14b" || !models[0].CanUnload {
		t.Fatalf("queryOllama = (%+v, %v)", models, ok)
	}

	lmsModels, ok := queryLMStudio(context.Background(), lmsSrv.Client(), lmsSrv.URL)
	if !ok || len(lmsModels) != 1 || lmsModels[0].Name != "llama-3.2-3b" {
		t.Fatalf("queryLMStudio = (%+v, %v), want only loaded model", lmsModels, ok)
	}

	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	settings.Set("endpoints", ollamaSrv.URL)
	env := plugin.NewEnv(m.ID, m, settings)
	in := &instance{env: env, client: ollamaSrv.Client()}
	in.runOnce(context.Background())

	snap := env.Snapshot()
	if snap.Status != core.StatusOK || len(snap.AIModels) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	lead, _ := snap.Reading("models")
	if lead.Unit != core.UnitBytes || lead.Value != 8589934592 {
		t.Errorf("lead reading = %+v, want 8 GB VRAM", lead)
	}
	if !strings.Contains(snap.Title, "qwen2.5:14b") {
		t.Errorf("title = %q, want model name", snap.Title)
	}

	if err := UnloadOllamaModel(ollamaSrv.URL, "qwen2.5:14b"); err != nil {
		t.Fatalf("UnloadOllamaModel: %v", err)
	}
	if unloadedModel != "qwen2.5:14b" || unloadedKeepAlive != 0 {
		t.Errorf("unload payload = (%q, %v), want (qwen2.5:14b, 0)", unloadedModel, unloadedKeepAlive)
	}
}

func TestOpenAICompatAndUnloadLMStudio(t *testing.T) {
	var unloadedV1, unloadedV0 bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			w.Write([]byte(`{"data":[{"id":"Qwen2.5-Coder-32B-Instruct-Q4_K_M"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/models/unload":
			unloadedV1 = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v0/models/fallback-model":
			unloadedV0 = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	models, ok := queryOpenAICompat(context.Background(), srv.Client(), srv.URL, "llama.cpp")
	if !ok || len(models) != 1 || models[0].Name != "Qwen2.5-Coder-32B-Instruct-Q4_K_M" || models[0].Engine != "llama.cpp" {
		t.Fatalf("queryOpenAICompat = (%+v, %v)", models, ok)
	}
	if err := UnloadModel("LM Studio", srv.URL, "llama-3.2"); err != nil || !unloadedV1 {
		t.Fatalf("UnloadModel LM Studio v1 err=%v unloadedV1=%v", err, unloadedV1)
	}

	// Fallback when /api/v1/models/unload returns 404.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/api/v0/models/fallback-model" {
			unloadedV0 = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv2.Close()
	if err := UnloadLMStudioModel(srv2.URL, "fallback-model"); err != nil || !unloadedV0 {
		t.Fatalf("UnloadLMStudioModel v0 fallback err=%v unloadedV0=%v", err, unloadedV0)
	}
}

func TestComfyUIQueryRejectFalsePositiveAndActions(t *testing.T) {
	var freedUnload, freedMem, interrupted bool
	comfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/system_stats":
			w.Write([]byte(`{
				"system": {"os":"nt","comfyui_version":"0.3.26"},
				"devices": [{"name":"cuda:0 NVIDIA GeForce RTX 3060 Laptop GPU : cudaMallocAsync","type":"cuda","vram_total":6442450944,"vram_free":2147483648,"torch_vram_total":3221225472}]
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/queue":
			w.Write([]byte(`{"queue_running":[[1,"p1"]],"queue_pending":[[2,"p2"],[3,"p3"]]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/free":
			var body struct {
				UnloadModels bool `json:"unload_models"`
				FreeMemory   bool `json:"free_memory"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			freedUnload, freedMem = body.UnloadModels, body.FreeMemory
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/interrupt":
			interrupted = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer comfySrv.Close()

	// Unrelated local server returning 200 JSON without comfyui_version must not match.
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"system":{"os":"nt"},"status":"ok"}`))
	}))
	defer otherSrv.Close()

	if _, ok := queryComfyUI(context.Background(), otherSrv.Client(), otherSrv.URL); ok {
		t.Fatalf("unrelated HTTP server was misidentified as ComfyUI")
	}

	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	settings.Set("endpoints", comfySrv.URL)
	env := plugin.NewEnv(m.ID, m, settings)
	in := &instance{env: env, client: comfySrv.Client()}
	in.runOnce(context.Background())

	snap := env.Snapshot()
	if snap.Status != core.StatusOK || len(snap.AIModels) != 1 {
		t.Fatalf("comfy snapshot = %+v", snap)
	}
	cm := snap.AIModels[0]
	if cm.Engine != "ComfyUI" || cm.Name != "NVIDIA GeForce RTX 3060 Laptop GPU" {
		t.Errorf("comfy model = %+v", cm)
	}
	if cm.VRAMBytes != 3221225472 || cm.SizeBytes != 6442450944 {
		t.Errorf("vram = (%v/%v), want (3G/6G)", cm.VRAMBytes, cm.SizeBytes)
	}
	if cm.QueueRunning != 1 || cm.QueuePending != 2 || !cm.CanInterrupt || !cm.CanUnload {
		t.Errorf("queue/actions = %+v", cm)
	}
	if cm.ParamSize != "运行 1 · 排队 2" || cm.Quant != "v0.3.26" {
		t.Errorf("meta = (%q, %q)", cm.ParamSize, cm.Quant)
	}
	aside, ok := snap.Reading("count")
	if !ok || aside.Text != "运行 1 · 排队 2" {
		t.Errorf("aside reading = (%+v, %v)", aside, ok)
	}

	if err := UnloadModel("ComfyUI", comfySrv.URL, cm.Name); err != nil {
		t.Fatalf("UnloadModel ComfyUI: %v", err)
	}
	if !freedUnload || !freedMem {
		t.Errorf("/free payload = (%v, %v), want (true, true)", freedUnload, freedMem)
	}

	if err := InterruptComfyUI(comfySrv.URL); err != nil {
		t.Fatalf("InterruptComfyUI: %v", err)
	}
	if !interrupted {
		t.Errorf("expected POST /interrupt to be called")
	}
}
