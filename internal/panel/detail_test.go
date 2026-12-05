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

func TestNetworkDetailDiagnosticsAndPortRelease(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 92,
		Readings: []core.Reading{
			{ID: "net", Label: "网络", Value: 12000, Unit: core.UnitBytes, Text: "12 KB/s", Badge: "以太网", Detail: "上传 4 KB/s"},
		},
	})
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)

	fetched := 0
	var proxyCalls []bool
	var killed []core.Process
	p.OnFetchNetDiag = func(deliver func(core.NetDiag)) {
		fetched++
		deliver(core.NetDiag{
			ProxyEnabled: true,
			ProxyServer:  "127.0.0.1:7890",
			Probes: []core.NetProbe{
				{Label: "默认网关", Target: "192.168.0.1", RTTMs: 1, OK: true},
				{Label: "公网延迟", Target: "223.5.5.5", RTTMs: 24, OK: true},
			},
			Ports: []core.ListeningPort{
				{Port: 3000, Address: "127.0.0.1", PID: 4200, Process: "node"},
				{Port: 445, Address: "0.0.0.0", PID: 4, Process: "System"},
			},
		})
	}
	p.OnSetProxy = func(on bool) error {
		proxyCalls = append(proxyCalls, on)
		return nil
	}
	p.OnKillProcess = func(proc core.Process) error {
		killed = append(killed, proc)
		return nil
	}

	p.OpenDetail("reading:net")
	if fetched != 1 {
		t.Fatalf("opening network detail fetched %d times, want 1", fetched)
	}

	tt := ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"网络排障", "系统代理", "127.0.0.1:7890", "1 ms", "24 ms", ":3000", "node"} {
		if !tt.HasText(want) {
			t.Errorf("network detail missing %q; texts=%v", want, tt.Texts())
		}
	}

	if err := tt.Click("切换系统代理"); err != nil {
		t.Fatalf("failed to toggle system proxy switch: %v", err)
	}
	if len(proxyCalls) != 1 || proxyCalls[0] != false {
		t.Fatalf("proxyCalls = %v, want [false]", proxyCalls)
	}

	// Hover user port :3000 -> two-step release.
	portRect, ok := tt.Find(":3000")
	if !ok {
		t.Fatalf("cannot find :3000 row")
	}
	tt.Move(portRect.X+portRect.W/2, portRect.Y+portRect.H/2)
	if err := tt.Click("释放端口 3000 (PID 4200)"); err != nil {
		t.Fatalf("cannot click release button for :3000: %v", err)
	}
	if len(killed) != 0 {
		t.Fatalf("first click killed port without confirmation")
	}
	if err := tt.Click("确认释放端口 3000 (PID 4200)"); err != nil {
		t.Fatalf("cannot confirm release for :3000: %v", err)
	}
	if len(killed) != 1 || killed[0].PID != 4200 || killed[0].Name != "node" {
		t.Fatalf("killed = %+v, want PID 4200 node", killed)
	}

	// Hover System port :445 -> must NOT expose release button.
	sysPortRect, ok := tt.Find(":445")
	if !ok {
		t.Fatalf("cannot find :445 row")
	}
	tt.Move(sysPortRect.X+sysPortRect.W/2, sysPortRect.Y+sysPortRect.H/2)
	if _, found := tt.Find("释放端口 445 (PID 4)"); found {
		t.Error("protected System port :445 exposed a release button")
	}
}

func TestPowerPlanSwitcherAndFullProcessView(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 90,
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 22, Unit: core.UnitPercent, Badge: "3.2 GHz"},
		},
		Processes: []core.Process{
			{Name: "chrome", Mem: 1200 << 20, CPU: 8.2, Count: 12, PID: 100, PIDs: []uint32{100}},
			{Name: "code", Mem: 900 << 20, CPU: 4.1, Count: 6, PID: 200, PIDs: []uint32{200}},
			{Name: "QQ", Mem: 500 << 20, CPU: 1.0, Count: 2, PID: 300, PIDs: []uint32{300}},
			{Name: "node", Mem: 400 << 20, CPU: 12.5, Count: 1, PID: 400, PIDs: []uint32{400}},
			{Name: "go", Mem: 300 << 20, CPU: 2.0, Count: 1, PID: 500, PIDs: []uint32{500}},
			{Name: "spotify", Mem: 200 << 20, CPU: 0.5, Count: 1, PID: 600, PIDs: []uint32{600}},
		},
	})
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)

	// 1. Power plan switcher on CPU detail page.
	curPlan := "balanced"
	p.OnPowerPlan = func() string { return curPlan }
	p.OnSetPowerPlan = func(plan string) error {
		curPlan = plan
		return nil
	}
	p.OpenDetail("reading:cpu")
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("电源模式") {
		t.Fatalf("CPU detail missing power plan switcher: %v", tt.Texts())
	}
	if err := tt.Click("切换电源模式 高性能"); err != nil {
		t.Fatalf("failed to click high performance power plan: %v", err)
	}
	if curPlan != "high" {
		t.Fatalf("curPlan = %q, want high", curPlan)
	}
	p.CloseDetail()

	// 2. Dashboard shows "全部" button when >5 processes exist; clicking opens full process view.
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("查看全部进程"); err != nil {
		t.Fatalf("failed to open expanded process view: %v", err)
	}
	if !tt.HasText("全部进程") || !tt.HasText("spotify") {
		t.Fatalf("expanded process view missing 6th process spotify: %v", tt.Texts())
	}
}
