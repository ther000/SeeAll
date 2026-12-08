package services

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

func TestParseTargets(t *testing.T) {
	raw := "Ollama=127.0.0.1:11434, https://example.com/health；nas.local  127.0.0.1:11434 bad"
	got := ParseTargets(raw)
	if len(got) != 3 {
		t.Fatalf("ParseTargets got %d items (%+v), want 3", len(got), got)
	}
	if got[0].Name != "Ollama" || !got[0].IsTCP || got[0].Addr != "127.0.0.1:11434" {
		t.Errorf("target[0] = %+v", got[0])
	}
	if got[1].Name != "example.com" || got[1].IsTCP || got[1].Addr != "https://example.com/health" {
		t.Errorf("target[1] = %+v", got[1])
	}
	if got[2].Name != "nas.local" || got[2].IsTCP || got[2].Addr != "https://nas.local" {
		t.Errorf("target[2] = %+v", got[2])
	}
}

func TestProbeHTTPAndTCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	ctx := context.Background()
	httpTarget := Target{Name: "web", IsTCP: false, Addr: srv.URL}
	res := probeTarget(ctx, httpTarget)
	if !res.OK || res.Status != "HTTP 200" {
		t.Errorf("HTTP probe (HEAD->GET fallback) = %+v, want OK HTTP 200", res)
	}

	tcpTarget := Target{Name: "tcp", IsTCP: true, Addr: ln.Addr().String()}
	res2 := probeTarget(ctx, tcpTarget)
	if !res2.OK || res2.Status != "TCP" {
		t.Errorf("TCP probe = %+v, want OK TCP", res2)
	}
}

func TestSnapshotAllUpAndPartialDown(t *testing.T) {
	now := time.Now()
	upSnap := snapshotFor([]Result{
		{Target: Target{Name: "Ollama"}, OK: true, RTTMs: 4, Status: "TCP"},
		{Target: Target{Name: "NAS"}, OK: true, RTTMs: 12, Status: "HTTP 200"},
	}, now)
	if upSnap.Status != core.StatusOK {
		t.Fatalf("all-up status = %v, want StatusOK", upSnap.Status)
	}
	r, ok := upSnap.Reading("online")
	if !ok || r.Text != "2/2" || r.Value != 100 {
		t.Errorf("all-up reading = %+v", r)
	}

	downSnap := snapshotFor([]Result{
		{Target: Target{Name: "Ollama"}, OK: true, RTTMs: 4, Status: "TCP"},
		{Target: Target{Name: "NAS"}, OK: false, RTTMs: -1, Status: "超时"},
	}, now)
	if downSnap.Status != core.StatusError {
		t.Fatalf("partial-down status = %v, want StatusError", downSnap.Status)
	}
	r2, _ := downSnap.Reading("online")
	if r2.Text != "1/2" || r2.Severity != core.SeverityCritical {
		t.Errorf("partial-down reading = %+v", r2)
	}
	if !strings.Contains(downSnap.Title, "NAS") {
		t.Errorf("partial-down title = %q, want NAS named", downSnap.Title)
	}
}

func TestEmptyTargetsPublishesOnceAndReportsIdle(t *testing.T) {
	m := Manifest()
	env := plugin.NewEnv("services", m, plugin.NewSettings(m.Settings))
	publishes := 0
	env.SetPublishHook(func(string, core.Snapshot) { publishes++ })

	in := &instance{env: env, probe: func(context.Context, Target) Result {
		t.Fatal("probe must not run with empty targets")
		return Result{}
	}}
	if in.runOnce(context.Background()) {
		t.Fatal("empty targets reported active")
	}
	if in.runOnce(context.Background()) {
		t.Fatal("second empty runOnce reported active")
	}
	if publishes != 1 {
		t.Fatalf("empty targets published %d times, want 1", publishes)
	}
}

func TestSelfSignedHTTPSProbeAndServiceDetailURL(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	tgt := Target{Name: "NAS", Raw: srv.URL, Addr: srv.URL}
	if res := probeTargetWithTLS(context.Background(), tgt, false); res.OK {
		t.Fatalf("strict TLS probe unexpectedly accepted self-signed cert: %+v", res)
	}
	res := probeTargetWithTLS(context.Background(), tgt, true)
	if !res.OK {
		t.Fatalf("insecure TLS probe failed against self-signed cert: %+v", res)
	}
	snap := snapshotFor([]Result{res}, time.Now())
	r, ok := snap.Reading("svc_0")
	if !ok || r.Detail != srv.URL {
		t.Fatalf("svc_0 reading detail = %q, want %q", r.Detail, srv.URL)
	}
}
