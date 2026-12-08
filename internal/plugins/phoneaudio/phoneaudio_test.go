package phoneaudio

import (
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

type fakeBackend struct {
	mu           sync.Mutex
	devs         []Device
	listErr      error
	connectErr   error
	activeID     string
	opened       bool
	connectCalls []string
	disconnects  int
	closed       bool
}

func (f *fakeBackend) List() ([]Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]Device(nil), f.devs...), nil
}

func (f *fakeBackend) Connect(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connectCalls = append(f.connectCalls, id)
	if f.connectErr != nil {
		return f.connectErr
	}
	f.activeID = id
	f.opened = true
	return nil
}

func (f *fakeBackend) Disconnect() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disconnects++
	f.activeID = ""
	f.opened = false
	return nil
}

func (f *fakeBackend) Active() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.activeID, f.opened
}

func (f *fakeBackend) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func newTestEnv(values map[string]string) (*plugin.Env, *core.Snapshot) {
	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	for k, v := range values {
		settings.Set(k, v)
	}
	env := plugin.NewEnv("phoneaudio", m, settings)
	return env, nil
}

func TestDisabledHidesAndDisconnects(t *testing.T) {
	env, _ := newTestEnv(map[string]string{"enabled": "false"})
	be := &fakeBackend{
		devs:     []Device{{ID: "dev-1", Name: "Pixel 8"}},
		activeID: "dev-1",
		opened:   true,
	}
	in := newInstance(env, be)
	in.Poll()

	snap := env.Snapshot()
	if snap.Status != core.StatusOffline {
		t.Fatalf("expected StatusOffline when disabled, got %v", snap.Status)
	}
	if len(snap.Readings) != 0 {
		t.Fatalf("expected no readings when disabled (so dashboard hides card), got %d", len(snap.Readings))
	}
	if be.disconnects != 1 {
		t.Fatalf("expected active connection to be disconnected when disabled, got %d disconnects", be.disconnects)
	}
}

func TestConnectOrdersActiveFirstAndDisconnectResets(t *testing.T) {
	env, _ := newTestEnv(map[string]string{"enabled": "true"})
	be := &fakeBackend{
		devs: []Device{
			{ID: "dev-z", Name: "Xiaomi 14"},
			{ID: "dev-a", Name: "Galaxy S24"},
		},
	}
	in := newInstance(env, be)
	in.Poll()

	snap := env.Snapshot()
	if len(snap.AudioDevices) != 2 {
		t.Fatalf("expected 2 paired audio devices, got %d", len(snap.AudioDevices))
	}
	if snap.AudioDevices[0].Name != "Galaxy S24" {
		t.Fatalf("expected alphabetical order before connect, got %q first", snap.AudioDevices[0].Name)
	}
	if r, ok := snap.Reading("state"); !ok || r.Text != "就绪" {
		t.Fatalf("expected ready state reading, got %+v (ok=%v)", r, ok)
	}

	if err := in.Connect("dev-z"); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	snap = env.Snapshot()
	if snap.AudioDevices[0].ID != "dev-z" || !snap.AudioDevices[0].Connected {
		t.Fatalf("expected connected device to sort first, got %+v", snap.AudioDevices)
	}
	if r, _ := snap.Reading("state"); r.Text != "播放中" || r.Detail != "Xiaomi 14" {
		t.Fatalf("expected playing state for Xiaomi 14, got %+v", r)
	}

	if err := in.Disconnect(); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	snap = env.Snapshot()
	if snap.AudioDevices[0].Connected {
		t.Fatalf("expected disconnected state, got %+v", snap.AudioDevices)
	}
	if r, _ := snap.Reading("state"); r.Text != "就绪" {
		t.Fatalf("expected ready state after disconnect, got %+v", r)
	}
}

func TestConnectFailureKeepsDeviceListAndReportsError(t *testing.T) {
	env, _ := newTestEnv(map[string]string{"enabled": "true"})
	be := &fakeBackend{
		devs:       []Device{{ID: "dev-1", Name: "Pixel 8"}},
		connectErr: errors.New("连接超时"),
	}
	in := newInstance(env, be)
	in.Poll()

	if err := in.Connect("dev-1"); err == nil {
		t.Fatal("expected connect error, got nil")
	}
	snap := env.Snapshot()
	if len(snap.AudioDevices) != 1 {
		t.Fatalf("expected device list preserved after failed connect, got %d", len(snap.AudioDevices))
	}
	if snap.Err == "" {
		t.Fatal("expected snapshot.Err to carry failure reason")
	}
}

func TestAutoConnectRunsOnceUntilResume(t *testing.T) {
	env, _ := newTestEnv(map[string]string{
		"enabled":      "true",
		"auto_connect": "pixel",
	})
	be := &fakeBackend{
		devs:       []Device{{ID: "dev-p", Name: "Pixel 8 Pro"}},
		connectErr: errors.New("offline"),
	}
	in := newInstance(env, be)
	in.Poll()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		be.mu.Lock()
		n := len(be.connectCalls)
		be.mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	in.Poll()
	time.Sleep(30 * time.Millisecond)

	be.mu.Lock()
	calls := len(be.connectCalls)
	be.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected auto_connect to try once per session, got %d calls", calls)
	}

	in.OnResume()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		be.mu.Lock()
		n := len(be.connectCalls)
		be.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	be.mu.Lock()
	calls = len(be.connectCalls)
	be.mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected OnResume to allow one auto_connect retry, got %d calls", calls)
	}
}

func TestWinRTListSmoke(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only WinRT smoke test")
	}
	be := newBackend()
	defer be.Close()

	devs, err := be.List()
	if err != nil {
		t.Skipf("WinRT AudioPlaybackConnection unavailable on this host: %v", err)
	}
	t.Logf("WinRT AudioPlaybackConnection listed %d paired device(s)", len(devs))
	for _, d := range devs {
		t.Logf("  - %s (%s)", d.Name, d.ID)
	}
}
