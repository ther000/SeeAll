package panel

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"seeall/internal/core"
)

// TestCardClickOpensDetailAndBackReturns checks clicking a metric card enters
// its drill-down page with trend stats and details, and clicking Back returns
// to the main dashboard.
func TestCardClickOpensDetailAndBackReturns(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	for i := range snap.Readings {
		if snap.Readings[i].ID == "gpu" {
			snap.Readings[i].Details = []core.Fact{
				{Label: "显卡型号", Value: "RTX 3060 Laptop"},
				{Label: "显存占用", Value: "2.1 GB / 5.9 GB"},
			}
		}
	}
	h.Inject("system", snap)

	size := Fit(1706, 912, 1.5)
	p.SetSize(size)
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("查看GPU详情"); err != nil {
		t.Fatalf("cannot click GPU card: %v", err)
	}
	tt = ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"近期趋势", "峰值", "均值", "RTX 3060 Laptop"} {
		if !tt.HasText(want) {
			t.Errorf("GPU detail page missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("cannot click back from detail: %v", err)
	}
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("高占用进程") {
		t.Errorf("back from detail did not return to dashboard: %v", tt.Texts())
	}
}

// TestDiskDetailListsAllVolumesAndOpensChosenDrive checks clicking the disk
// card shows every fixed volume and clicking D: opens D:\.
func TestDiskDetailListsAllVolumesAndOpensChosenDrive(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	snap.Volumes = []core.Volume{
		{Drive: "C:", Label: "系统", Free: 63 << 30, Total: 159 << 30},
		{Drive: "D:", Label: "数据", Free: 300 << 30, Total: 512 << 30},
	}
	h.Inject("system", snap)

	var opened []string
	p.OnOpen = func(target string) error {
		opened = append(opened, target)
		return nil
	}

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if err := tt.Click("查看可用空间详情"); err != nil {
		t.Fatalf("cannot click disk card: %v", err)
	}
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	if !tt.HasText("D: · 数据") {
		t.Fatalf("disk detail missing D: volume: %v", tt.Texts())
	}
	if err := tt.Click("打开分区 D:"); err != nil {
		t.Fatalf("cannot click D: row: %v", err)
	}
	if len(opened) != 1 || opened[0] != `D:\` {
		t.Errorf("opened = %v, want [D:\\]", opened)
	}
}

// TestBluetoothDetailListsEveryPeripheral checks clicking a multi-device
// Bluetooth card shows each connected peripheral's individual battery bar.
func TestBluetoothDetailListsEveryPeripheral(t *testing.T) {
	h, p := dashFixture(t)
	h.Inject("bluetooth", core.Snapshot{
		Status: core.StatusOK, Title: "AirPods Pro", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 40, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "link", Label: "连接", Text: "蓝牙 · 2 台", Severity: core.SeverityOK},
		},
		Peripherals: []core.Peripheral{
			{Name: "AirPods Pro", Battery: 40, Link: "蓝牙"},
			{Name: "MX Master 3S", Battery: 85, Link: "蓝牙"},
		},
	})

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	if err := tt.Click("查看蓝牙详情"); err != nil {
		t.Fatalf("cannot click Bluetooth card: %v", err)
	}
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	for _, want := range []string{"已连接设备（2）", "AirPods Pro", "40%", "MX Master 3S", "85%"} {
		if !tt.HasText(want) {
			t.Errorf("Bluetooth detail missing %q: %v", want, tt.Texts())
		}
	}
}

// TestProcessRowActionsRequireConfirmationAndProtectSystem checks hovering a
// user process reveals Reveal + Kill (requiring a second click to confirm),
// while protected system processes never expose a kill button.
func TestProcessRowActionsRequireConfirmationAndProtectSystem(t *testing.T) {
	h, p := dashFixture(t)
	snap := h.Instance("system").Snapshot()
	snap.Processes = []core.Process{
		{Name: "QQ", Mem: 391 << 20, Count: 3, PID: 1001, PIDs: []uint32{1001, 1002, 1003}, Path: `C:\QQ\QQ.exe`},
		{Name: "Windows 服务主进程", Mem: 222 << 20, Count: 10, PID: 400, PIDs: []uint32{400}},
	}
	h.Inject("system", snap)

	var revealed string
	var killed []string
	p.OnReveal = func(path string) { revealed = path }
	p.OnKillProcess = func(proc core.Process) error {
		killed = append(killed, proc.Name)
		return nil
	}

	tt := ui.NewTester(p.View, DesignWidth, DesignHeight)
	// Hover QQ row to reveal action buttons.
	qqRect, ok := tt.Find("QQ · 3")
	if !ok {
		// RichText may expose concatenated text; check any matching text.
		found := false
		for _, txt := range tt.Texts() {
			if strings.HasPrefix(txt, "QQ") {
				qqRect, found = tt.Find(txt)
				break
			}
		}
		if !found {
			t.Fatalf("cannot find QQ row in %v", tt.Texts())
		}
	}
	tt.Move(qqRect.X+qqRect.W/2, qqRect.Y+qqRect.H/2)
	if err := tt.Click("打开目录 QQ"); err != nil {
		t.Fatalf("cannot click reveal button on hovered QQ row: %v", err)
	}
	if revealed != `C:\QQ\QQ.exe` {
		t.Errorf("revealed = %q, want C:\\QQ\\QQ.exe", revealed)
	}

	// Re-hover and click kill once: must only arm confirmation, not kill yet.
	tt.Move(qqRect.X+qqRect.W/2, qqRect.Y+qqRect.H/2)
	if err := tt.Click("结束进程 QQ"); err != nil {
		t.Fatalf("cannot click kill button: %v", err)
	}
	if len(killed) != 0 {
		t.Fatalf("first click killed process without confirmation: %v", killed)
	}
	if err := tt.Click("确认结束 QQ"); err != nil {
		t.Fatalf("cannot click confirm kill button: %v", err)
	}
	if len(killed) != 1 || killed[0] != "QQ" {
		t.Fatalf("killed = %v, want [QQ]", killed)
	}

	// Hover protected process: must NOT show a kill button.
	sysRect, ok := tt.Find("Windows 服务主进程 · 10")
	if !ok {
		for _, txt := range tt.Texts() {
			if strings.HasPrefix(txt, "Windows 服务主进程") {
				sysRect, ok = tt.Find(txt)
				break
			}
		}
	}
	if !ok {
		t.Fatalf("cannot find protected process row: %v", tt.Texts())
	}
	tt.Move(sysRect.X+sysRect.W/2, sysRect.Y+sysRect.H/2)
	if _, found := tt.Find("结束进程 Windows 服务主进程"); found {
		t.Error("protected process unexpectedly exposed a kill button")
	}
}
