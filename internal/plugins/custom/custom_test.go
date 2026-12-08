package custom

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"seeall/internal/core"
)

func TestParseSourcesSupportsHTTPAndCmd(t *testing.T) {
	raw := "余额=https://api.example.com/bal\nUPS=cmd:echo 88, backup\n127.0.0.1:9000/status"
	got := ParseSources(raw)
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want 3: %+v", len(got), got)
	}
	if got[0].Name != "余额" || got[0].IsCmd || got[0].URL != "https://api.example.com/bal" {
		t.Errorf("source 0 = %+v", got[0])
	}
	if got[1].Name != "UPS" || !got[1].IsCmd || got[1].Command != "echo 88, backup" {
		t.Errorf("source 1 = %+v", got[1])
	}
	if got[2].Name != "127.0.0.1" || got[2].URL != "https://127.0.0.1:9000/status" {
		t.Errorf("source 2 = %+v", got[2])
	}
}

func TestParseResponseAndSnapshotEscalation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte(`{"value":92.5,"unit":"%","badge":"UPS 在线","detail":"剩余 45 分钟","severity":"ok"}`))
		case "/warn":
			w.Write([]byte(`{"value":12.3,"unit":"元","badge":"余额偏低","severity":"warn"}`))
		case "/plain":
			w.Write([]byte("42.5\n"))
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	in := &instance{client: srv.Client()}
	r1 := in.fetchSource(context.Background(), Source{Name: "UPS", URL: srv.URL + "/ok"})
	if !r1.OK || !r1.HasValue || r1.Value != 92.5 || r1.Unit != core.UnitPercent || r1.Badge != "UPS 在线" {
		t.Fatalf("r1 = %+v", r1)
	}
	r2 := in.fetchSource(context.Background(), Source{Name: "API余额", URL: srv.URL + "/warn"})
	if !r2.OK || r2.Severity != core.SeverityWarn || r2.Unit != core.Unit("元") {
		t.Fatalf("r2 = %+v", r2)
	}
	r3 := in.fetchSource(context.Background(), Source{Name: "计数", URL: srv.URL + "/plain"})
	if !r3.OK || !r3.HasValue || r3.Value != 42.5 {
		t.Fatalf("r3 = %+v", r3)
	}

	snap := snapshotFor([]Result{r1, r2, r3}, time.Now())
	if snap.Status != core.StatusWarn {
		t.Fatalf("snap.Status = %v, want StatusWarn", snap.Status)
	}
	// Worst item (r2) should be promoted to lead reading.
	if snap.Readings[0].Label != "API余额" || snap.Readings[0].Severity != core.SeverityWarn {
		t.Fatalf("lead reading = %+v", snap.Readings[0])
	}
	// Failure escalates to critical.
	rFail := in.fetchSource(context.Background(), Source{Name: "挂了", URL: srv.URL + "/fail"})
	snapFail := snapshotFor([]Result{r1, rFail}, time.Now())
	if snapFail.Status != core.StatusError || snapFail.Readings[0].Severity != core.SeverityCritical {
		t.Fatalf("snapFail = %+v", snapFail)
	}
}
