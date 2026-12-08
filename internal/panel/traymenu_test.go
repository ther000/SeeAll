package panel

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
)

// TestTrayMenuFitsAndDispatchesActions verifies the custom Acrylic tray flyout
// fits cleanly inside TrayMenuWidth × TrayMenuHeight without clipping the quit
// row, and dispatches status, device, toggle, timer, tray-mode and appearance
// actions accurately.
func TestTrayMenuFitsAndDispatchesActions(t *testing.T) {
	_, p := dashFixture(t)
	var (
		openedDash bool
		openedDev  string
		toggledPin bool
		awakeDur   time.Duration
		trayMode   string
		appearance string
		quitCalled bool
		dismissed  int
	)
	act := TrayMenuActions{
		PanelVisible: true,
		Hotkey:       "Alt+S",
		OnOpenDashboard: func() { openedDash = true },
		OnOpenDevice:    func(id string) { openedDev = id },
		OnTogglePin:     func() { toggledPin = true },
		OnSetAwake:      func(d time.Duration) { awakeDur = d },
		OnSetTrayMode:   func(mode string) { trayMode = mode },
		OnSetAppearance: func(mode string) { appearance = mode },
		OnQuit:          func() { quitCalled = true },
		OnDismiss:       func() { dismissed++ },
	}
	w, h := TrayMenuWidth, p.TrayMenuHeight()
	view := func(c *ui.Context) { p.TrayMenuView(c, act) }
	tt := ui.NewTester(view, w, h)

	quitRect, ok := tt.Find("退出 SeeAll")
	if !ok {
		t.Fatalf("tray menu missing quit button: %v", tt.Texts())
	}
	if quitRect.Y+quitRect.H > float32(h)+1 {
		t.Errorf("quit button overflows tray menu height: bottom=%.1f > height=%d", quitRect.Y+quitRect.H, h)
	}
	if !tt.HasText("隐藏面板") {
		t.Errorf("expected 隐藏面板 when PanelVisible=true: %v", tt.Texts())
	}

	if err := tt.Click("打开主面板"); err != nil {
		t.Fatalf("click status card: %v", err)
	}
	if !openedDash {
		t.Errorf("clicking status card did not invoke OnOpenDashboard")
	}

	if err := tt.Click("查看鼠标"); err != nil {
		t.Fatalf("click mouse chip: %v", err)
	}
	if openedDev != "mouse" {
		t.Errorf("openedDev = %q, want mouse", openedDev)
	}

	if err := tt.Click("固定面板"); err != nil {
		t.Fatalf("click pin tile: %v", err)
	}
	if !toggledPin {
		t.Errorf("clicking pin tile did not invoke OnTogglePin")
	}

	if err := tt.Click("定时常亮 1时"); err != nil {
		t.Fatalf("click 1h awake timer: %v", err)
	}
	if awakeDur != time.Hour {
		t.Errorf("awakeDur = %v, want 1h", awakeDur)
	}

	if err := tt.Click("托盘显示 CPU"); err != nil {
		t.Fatalf("click tray mode CPU: %v", err)
	}
	if trayMode != app.TrayCPU {
		t.Errorf("trayMode = %q, want %q", trayMode, app.TrayCPU)
	}

	if err := tt.Click("外观 深色"); err != nil {
		t.Fatalf("click appearance dark: %v", err)
	}
	if appearance != app.AppearanceDark {
		t.Errorf("appearance = %q, want %q", appearance, app.AppearanceDark)
	}

	if err := tt.Click("退出 SeeAll"); err != nil {
		t.Fatalf("click quit: %v", err)
	}
	if !quitCalled || dismissed == 0 {
		t.Errorf("quitCalled=%v dismissed=%d, want true and >0", quitCalled, dismissed)
	}
}
