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
