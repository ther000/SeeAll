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
