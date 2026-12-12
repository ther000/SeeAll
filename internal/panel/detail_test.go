package panel

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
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

// TestBluetoothDetailListsEveryPeripheral checks clicking the unified power
// card lists every connected Bluetooth peripheral and lets the user drill down
// into the Bluetooth detail page showing each device's individual battery bar.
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
	if err := tt.Click("查看设备电量详情"); err != nil {
		t.Fatalf("cannot click unified power card: %v", err)
	}
	tt = ui.NewTester(p.View, DesignWidth, DesignHeight)
	for _, want := range []string{"AirPods Pro", "40%", "MX Master 3S", "85%"} {
		if !tt.HasText(want) {
			t.Errorf("unified power detail missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("查看AirPods Pro电量详情"); err != nil {
		t.Fatalf("cannot drill down into Bluetooth detail: %v", err)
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

	// Scroll down to listening ports card so :3000/:445 sit inside the viewport.
	tt.Scroll(float32(size.Width)/2, float32(size.Height)/2, 0, 500)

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
			{Name: "explorer", Mem: 250 << 20, CPU: 0.2, Count: 1, PID: 550, PIDs: []uint32{550}},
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

func TestServerDetailViewAndHostSwitch(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 92,
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 15, Unit: core.UnitPercent},
		},
	})
	h.Inject("servers", core.Snapshot{
		Status:   core.StatusError,
		Title:    "db 失联",
		Subtitle: "1/2 在线",
		Primary:  "load",
		Readings: []core.Reading{
			{ID: "load", Label: "服务器", Value: 34, Unit: core.UnitPercent, Text: "1/2", Severity: core.SeverityCritical},
			{ID: "link", Label: "状态", Text: "1 台失联", Severity: core.SeverityCritical},
		},
		Servers: []core.Server{
			{
				Name:       "prod",
				Target:     "root@203.0.113.10",
				Addr:       "203.0.113.10:22",
				Hostname:   "prod-web-01",
				Kernel:     "6.8.0-generic",
				Online:     true,
				RTTMs:      18,
				Cores:      4,
				CPU:        34,
				HasCPU:     true,
				Load1:      0.62,
				Load5:      0.48,
				Load15:     0.41,
				MemUsed:    3.6 * 1024 * 1024 * 1024,
				MemTotal:   8 * 1024 * 1024 * 1024,
				SwapUsed:   256 * 1024 * 1024,
				SwapTotal:  2 * 1024 * 1024 * 1024,
				NetRxRate:  1.4 * 1024 * 1024,
				NetTxRate:  320 * 1024,
				HasNetRate: true,
				NetRxTotal: 14 * 1024 * 1024 * 1024,
				NetTxTotal: 4 * 1024 * 1024 * 1024,
				NetIface:   "eth0",
				Uptime:     50 * time.Hour,
				Disks: []core.ServerDisk{
					{Mount: "/", Used: 22 * 1024 * 1024 * 1024, Total: 50 * 1024 * 1024 * 1024, Free: 28 * 1024 * 1024 * 1024},
					{Mount: "/data", Used: 80 * 1024 * 1024 * 1024, Total: 100 * 1024 * 1024 * 1024, Free: 20 * 1024 * 1024 * 1024},
				},
				CPUHistory: []float64{20, 25, 31, 34},
			},
			{
				Name:   "db",
				Target: "root@203.0.113.11",
				Addr:   "203.0.113.11:22",
				Online: false,
				Err:    "连接超时",
				RTTMs:  -1,
			},
		},
	})

	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)

	copied := ""
	p.OnCopy = func(s string) { copied = s }

	// Click server card from dashboard -> opens server drill-down page.
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("查看服务器详情"); err != nil {
		t.Fatalf("failed to open server detail from dashboard: %v", err)
	}
	for _, want := range []string{"prod", "db", "eth0", "磁盘分区", "/data", "近期趋势", "主机信息", "203.0.113.10:22"} {
		if !tt.HasText(want) {
			t.Errorf("server detail missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Scroll down to host facts card and copy server address row.
	tt.Scroll(float32(size.Width)/2, float32(size.Height)/2, 0, 500)
	if err := tt.Click("复制主机地址"); err != nil {
		t.Fatalf("failed to copy server address: %v", err)
	}
	if copied != "203.0.113.10:22" {
		t.Fatalf("copied = %q, want 203.0.113.10:22", copied)
	}

	// Scroll back to top before switching server tab.
	tt.Scroll(float32(size.Width)/2, float32(size.Height)/2, 0, -500)

	// Switch tab to offline server "db" -> shows error & reconnect action, hides online cards.
	if err := tt.Click("切换服务器 db"); err != nil {
		t.Fatalf("failed to switch to db tab: %v", err)
	}
	for _, want := range []string{"连接超时", "立即重连", "203.0.113.11:22"} {
		if !tt.HasText(want) {
			t.Errorf("offline server view missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("磁盘分区") {
		t.Error("offline server should not show stale disk section")
	}

	// Returning to dashboard resets server selection.
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("failed to click back: %v", err)
	}
	if p.selectedServer != "" {
		t.Fatalf("selectedServer = %q, want empty after CloseDetail", p.selectedServer)
	}
}

func TestEscapeReturnsFromSubpagesBeforeHidingWindow(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 20, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
	})
	p := New(h)
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)
	hidden := 0
	p.OnHide = func() { hidden++ }

	tt := ui.NewTester(p.View, size.Width, size.Height)

	// 1. From Settings page, Escape returns to dashboard without hiding.
	p.SetSelected(SettingsPage)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if p.Selected() == SettingsPage {
		t.Fatal("Escape on SettingsPage did not return to dashboard")
	}
	if hidden != 0 {
		t.Fatalf("Escape on SettingsPage hid window (%d times)", hidden)
	}

	// 2. From a Detail page, Escape returns to dashboard without hiding.
	p.OpenDetail("reading:cpu")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if p.detailTarget != "" {
		t.Fatalf("Escape on detail page left detailTarget = %q", p.detailTarget)
	}
	if hidden != 0 {
		t.Fatalf("Escape on detail page hid window (%d times)", hidden)
	}

	// 3. On the main dashboard, Escape triggers OnHide.
	tt.Key(0, ui.KeyEscape)
	if hidden != 1 {
		t.Fatalf("Escape on main dashboard called OnHide %d times, want 1", hidden)
	}
}

func TestProcessOrderFreezesDuringConfirmAndUpdatesValues(t *testing.T) {
	initial := []core.Process{
		{Name: "Alpha", Mem: 500 << 20, CPU: 1, PID: 1, PIDs: []uint32{1}},
		{Name: "Beta", Mem: 300 << 20, CPU: 1, PID: 2, PIDs: []uint32{2}},
		{Name: "Gamma", Mem: 100 << 20, CPU: 1, PID: 3, PIDs: []uint32{3}},
	}
	p := New(app.NewHost(t.TempDir()))
	p.confirmKill = "Beta"
	p.confirmKillAt = time.Now()

	first := p.stabilizedProcesses(initial, 5)
	if first[0].Name != "Alpha" || first[1].Name != "Beta" {
		t.Fatalf("initial order = %v", first)
	}

	// Gamma spikes above Alpha & Beta while confirming kill on Beta:
	// existing row order must stay frozen while live Mem updates.
	spiked := []core.Process{
		{Name: "Alpha", Mem: 500 << 20, CPU: 1, PID: 1, PIDs: []uint32{1}},
		{Name: "Beta", Mem: 310 << 20, CPU: 1, PID: 2, PIDs: []uint32{2}},
		{Name: "Gamma", Mem: 900 << 20, CPU: 50, PID: 3, PIDs: []uint32{3}},
	}
	frozen := p.stabilizedProcesses(spiked, 5)
	if frozen[0].Name != "Alpha" || frozen[1].Name != "Beta" || frozen[2].Name != "Gamma" {
		t.Fatalf("order shifted while frozen: %v", frozen)
	}
	if frozen[1].Mem != 310<<20 {
		t.Errorf("frozen row did not keep live memory: got %v, want %v", frozen[1].Mem, 310<<20)
	}

	// Clearing confirmKill unfreezes and lets Gamma move to the top.
	p.confirmKill = ""
	unfrozen := p.stabilizedProcesses(spiked, 5)
	if unfrozen[0].Name != "Gamma" {
		t.Fatalf("unfrozen top process = %q, want Gamma", unfrozen[0].Name)
	}
}

func TestWideSettingsInputsSpanFullCardWidth(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	p := New(h)
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)
	p.SetSelected(SettingsPage)

	// Render tall enough so both narrow (本机/城市) and wide (服务器/服务器列表)
	// cards are visible without clipping.
	tt := ui.NewTester(p.View, size.Width, 1600)
	cityBox, ok := tt.Find("输入 城市")
	if !ok {
		t.Fatal("settings missing 输入 城市 field")
	}
	srvBox, ok := tt.Find("输入 服务器列表")
	if !ok {
		t.Fatal("settings missing 输入 服务器列表 field")
	}
	if cityBox.W > controlW+4 || cityBox.W < controlW-4 {
		t.Errorf("narrow field 城市 width = %.1f, expected ~%d", cityBox.W, controlW)
	}
	if srvBox.W <= float32(controlW)*2 {
		t.Errorf("wide field 服务器列表 width = %.1f, expected much wider than %d", srvBox.W, controlW)
	}
}

func TestMiniNetworkUsesStructuredUploadAndServiceDetailOpensBrowser(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()
	h.SetMiniPreset(app.MiniNetwork)

	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 15, Unit: core.UnitPercent, Severity: core.SeverityOK},
			{ID: "mem", Label: "内存", Value: 40, Unit: core.UnitPercent, Severity: core.SeverityOK},
			// Intentionally omit "上传 ..." from Detail to prove SecondaryValue is used.
			{ID: "net", Label: "网络", Value: 2 * 1024 * 1024, SecondaryValue: 512 * 1024, HasSecondary: true, Text: "2 MB/s", Detail: "custom-detail"},
		},
	})
	h.Inject("services", core.Snapshot{
		Status:  core.StatusOK,
		Primary: "online",
		Readings: []core.Reading{
			{ID: "online", Label: "在线", Value: 100, Unit: core.UnitPercent, Text: "1/1", Severity: core.SeverityOK},
			{ID: "link", Label: "状态", Text: "12 ms", Severity: core.SeverityOK},
			{ID: "svc_0", Label: "家庭NAS", Text: "HTTP 200 · 12 ms", Detail: "https://nas.local", Severity: core.SeverityOK},
		},
	})

	p := New(h)
	p.SetMini(true)
	miniSize := FitMini(1920, 1040)
	p.SetSize(miniSize)
	ttMini := ui.NewTester(p.View, miniSize.Width, miniSize.Height)
	if !ttMini.HasText("↑512K") {
		t.Errorf("MiniNetwork did not render structured upload rate ↑512K; texts=%v", ttMini.Texts())
	}

	// Open services detail and click HTTP service row -> invokes OnOpen with URL.
	p.SetMini(false)
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)
	openedURL := ""
	p.OnOpen = func(u string) error { openedURL = u; return nil }
	p.OpenDetail("device:services")
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("打开服务 家庭NAS"); err != nil {
		t.Fatalf("failed to click service row: %v", err)
	}
	if openedURL != "https://nas.local" {
		t.Fatalf("opened URL = %q, want https://nas.local", openedURL)
	}
}

func TestNetworkPortFilterAndServerSSHLauncher(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "net", Label: "网络", Value: 1024, Text: "1 KB/s", Badge: "Wi-Fi"},
		},
	})
	h.Inject("servers", core.Snapshot{
		Status:  core.StatusOK,
		Primary: "load",
		Readings: []core.Reading{
			{ID: "load", Label: "CPU", Value: 12, Unit: core.UnitPercent, Severity: core.SeverityOK},
		},
		Servers: []core.Server{
			{Name: "prod", Target: "prod-alias", Addr: "10.0.0.5:22", Online: true, HasCPU: true, CPU: 12, RTTMs: 8},
		},
	})

	p := New(h)
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)
	p.SetNetDiag(core.NetDiag{
		Ports: []core.ListeningPort{
			{Port: 3000, Address: "127.0.0.1", PID: 101, Process: "node"},
			{Port: 5432, Address: "127.0.0.1", PID: 202, Process: "postgres"},
		},
	})
	p.OpenDetail("reading:net")
	p.portFilter = "5432"
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText(":5432") || tt.HasText(":3000") {
		t.Errorf("port filter '5432' failed; texts=%v", tt.Texts())
	}

	launchedSSH := ""
	p.OnOpenSSH = func(target string) error { launchedSSH = target; return nil }
	p.OpenDetail("device:servers")
	ttSrv := ui.NewTester(p.View, size.Width, size.Height)
	if err := ttSrv.Click("打开终端 prod"); err != nil {
		t.Fatalf("failed to click SSH terminal button: %v", err)
	}
	if launchedSSH != "prod-alias" {
		t.Fatalf("OnOpenSSH called with %q, want prod-alias", launchedSSH)
	}
}

func TestDockerAIDetailAndDailyTrafficCard(t *testing.T) {
	h := app.NewHost(t.TempDir())
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Readings: []core.Reading{
			{ID: "net", Label: "网络", Value: 2048, Text: "2 KB/s", Badge: "Wi-Fi"},
		},
		DailyRxBytes:    1.5 * 1024 * 1024 * 1024,
		DailyTxBytes:    256 * 1024 * 1024,
		HasDailyTraffic: true,
	})
	h.Inject("docker", core.Snapshot{
		Status:  core.StatusOK,
		Primary: "containers",
		Readings: []core.Reading{
			{ID: "containers", Label: "容器", Value: 50, Text: "1/2", Severity: core.SeverityOK},
		},
		Containers: []core.Container{
			{ID: "abcdef123456", Name: "postgres", Image: "postgres:16", State: "running", Status: "Up 2h", Ports: ":5432"},
			{ID: "123456abcdef", Name: "redis", Image: "redis:7", State: "exited", Status: "Exited (0) 1h ago"},
		},
	})
	h.Inject("ai", core.Snapshot{
		Status:  core.StatusOK,
		Primary: "models",
		Readings: []core.Reading{
			{ID: "models", Label: "模型", Value: 8 * 1024 * 1024 * 1024, Unit: core.UnitBytes, Severity: core.SeverityOK},
		},
		AIModels: []core.AIModel{
			{Engine: "Ollama", Endpoint: "http://127.0.0.1:11434", Name: "qwen2.5:14b", SizeBytes: 9 << 30, VRAMBytes: 8 << 30, ParamSize: "14B", Quant: "Q4_K_M", CanUnload: true},
		},
	})

	p := New(h)
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)

	// 1. Daily traffic card & reset callback on network detail page.
	resetCalls := 0
	p.OnResetTraffic = func() { resetCalls++ }
	p.OpenDetail("reading:net")
	ttNet := ui.NewTester(p.View, size.Width, size.Height)
	if !ttNet.HasText("今日累计流量") || !ttNet.HasText("1.5 GB") || !ttNet.HasText("256 MB") {
		t.Errorf("network detail missing daily traffic; texts=%v", ttNet.Texts())
	}
	if err := ttNet.Click("清零今日流量"); err != nil {
		t.Fatalf("failed to click reset traffic: %v", err)
	}
	if resetCalls != 1 {
		t.Fatalf("OnResetTraffic calls = %d, want 1", resetCalls)
	}

	// 2. Docker detail view renders containers cleanly and opens inline logs on click.
	var logCopied string
	p.OnCopy = func(s string) { logCopied = s }
	p.OnDockerLogs = func(pipePath, containerID string, deliver func(string, error)) {
		deliver("FATAL: database connection refused\nretrying...", nil)
	}
	p.OpenDetail("device:docker")
	ttDocker := ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"postgres", "redis", "postgres:16", ":5432"} {
		if !ttDocker.HasText(want) {
			t.Errorf("docker detail missing %q; texts=%v", want, ttDocker.Texts())
		}
	}
	if rowRect, ok := ttDocker.Find("redis"); ok {
		ttDocker.Move(rowRect.X+rowRect.W/2, rowRect.Y+rowRect.H/2)
		if err := ttDocker.Click("查看日志 redis"); err != nil {
			t.Fatalf("failed to click docker logs: %v", err)
		}
		if !ttDocker.HasText("FATAL: database connection refused\nretrying...") {
			t.Errorf("docker log card missing fetched log text: %v", ttDocker.Texts())
		}
		if err := ttDocker.Click("复制容器日志"); err != nil {
			t.Fatalf("failed to click copy docker log: %v", err)
		}
		if logCopied != "FATAL: database connection refused\nretrying..." {
			t.Errorf("logCopied = %q", logCopied)
		}
	}

	// 3. Local AI detail view renders model VRAM and unloads on click.
	unloadedEngine, unloadedEndpoint, unloadedModel := "", "", ""
	p.OnUnloadAI = func(engine, ep, model string) error {
		unloadedEngine, unloadedEndpoint, unloadedModel = engine, ep, model
		return nil
	}
	p.OpenDetail("device:ai")
	ttAI := ui.NewTester(p.View, size.Width, size.Height)
	if !ttAI.HasText("qwen2.5:14b") {
		t.Errorf("ai detail missing model name; texts=%v", ttAI.Texts())
	}
	if err := ttAI.Click("卸载模型 qwen2.5:14b"); err != nil {
		t.Fatalf("failed to click unload AI model: %v", err)
	}
	if unloadedEngine != "Ollama" || unloadedEndpoint != "http://127.0.0.1:11434" || unloadedModel != "qwen2.5:14b" {
		t.Fatalf("OnUnloadAI = (%q, %q, %q)", unloadedEngine, unloadedEndpoint, unloadedModel)
	}

	// 4. ComfyUI in AI detail renders queue metadata, free-VRAM and interrupt actions.
	interruptedEngine, interruptedEndpoint := "", ""
	p.OnInterruptAI = func(engine, ep string) error {
		interruptedEngine, interruptedEndpoint = engine, ep
		return nil
	}
	h.Inject("ai", core.Snapshot{
		Status:   core.StatusOK,
		Title:    "RTX 3060 Laptop GPU",
		Subtitle: "ComfyUI v0.3.26 · 运行 1 · 排队 2",
		Primary:  "models",
		Readings: []core.Reading{{ID: "models", Label: "模型", Value: 3 << 30, Unit: core.UnitBytes, Severity: core.SeverityOK}},
		AIModels: []core.AIModel{{
			Engine:       "ComfyUI",
			Endpoint:     "http://127.0.0.1:8188",
			Name:         "RTX 3060 Laptop GPU",
			SizeBytes:    6 << 30,
			VRAMBytes:    3 << 30,
			ParamSize:    "运行 1 · 排队 2",
			Quant:        "v0.3.26",
			CanUnload:    true,
			QueueRunning: 1,
			QueuePending: 2,
			CanInterrupt: true,
		}},
	})
	ttComfy := ui.NewTester(p.View, size.Width, size.Height)
	if !ttComfy.HasText("释放显存") || !ttComfy.HasText("中断") {
		t.Fatalf("ComfyUI detail missing action buttons; texts=%v", ttComfy.Texts())
	}
	if err := ttComfy.Click("中断任务 RTX 3060 Laptop GPU"); err != nil {
		t.Fatalf("click interrupt: %v", err)
	}
	if interruptedEngine != "ComfyUI" || interruptedEndpoint != "http://127.0.0.1:8188" {
		t.Fatalf("OnInterruptAI = (%q, %q)", interruptedEngine, interruptedEndpoint)
	}
	if err := ttComfy.Click("卸载模型 RTX 3060 Laptop GPU"); err != nil {
		t.Fatalf("click free comfy vram: %v", err)
	}
	if unloadedEngine != "ComfyUI" || unloadedEndpoint != "http://127.0.0.1:8188" {
		t.Fatalf("OnUnloadAI for ComfyUI = (%q, %q)", unloadedEngine, unloadedEndpoint)
	}
}

func TestDiskDetailShowsNVMeSMARTHealth(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 90,
		Readings: []core.Reading{
			{ID: "disk", Label: "可用空间", Value: 150 << 30, Unit: core.UnitBytes, Badge: "C:"},
		},
		Volumes: []core.Volume{
			{
				Drive:        "C:",
				Label:        "Windows",
				Free:         150 << 30,
				Total:        476 << 30,
				HasTemp:      true,
				TempC:        46,
				HasHealth:    true,
				HealthPct:    96,
				WrittenBytes: 14.5 * 1024 * 1024 * 1024 * 1024,
				PowerOnHours: 1240,
			},
			{
				Drive:           "D:",
				Label:           "Data",
				Free:            300 << 30,
				Total:           953 << 30,
				HasHealth:       true,
				HealthPct:       12,
				CriticalWarning: 0x04,
			},
		},
	})
	size := Fit(1920, 1080, 1.5)
	p.OpenDetail("reading:disk")
	tt := ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"健康 96%", "通电 1240 小时", "健康 12%", "硬件告警"} {
		if !tt.HasText(want) {
			t.Errorf("disk detail missing %q; texts=%v", want, tt.Texts())
		}
	}
}

func TestNetDetailShowsInboundRemoteSessionsAndSharedUSB(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 90,
		Readings: []core.Reading{
			{ID: "net", Label: "网络", Value: 1200, Unit: core.UnitBytes, Text: "1.2 KB/s", Badge: "Wi-Fi"},
		},
	})
	copied := ""
	p.OnCopy = func(s string) { copied = s }
	p.OnFetchNetDiag = func(deliver func(core.NetDiag)) {
		deliver(core.NetDiag{
			Inbound: []core.InboundSession{
				{Proto: "RDP", Remote: "10.0.0.5", User: "Administrator", Port: 3389, Process: "svchost"},
				{Proto: "SSH", Remote: "100.64.0.9", Port: 22, Process: "sshd"},
			},
			SharedUSBs: []core.SharedUSBDevice{
				{BusID: "7-4", Device: "XBOX 360 手柄", State: "Attached"},
			},
		})
	}
	size := Fit(1920, 1080, 1.5)
	p.OpenDetail("reading:net")
	tt := ui.NewTester(p.View, size.Width, size.Height)
	for _, want := range []string{"入站远程会话", "3 项活跃", "RDP", "10.0.0.5", "SSH", "100.64.0.9", "XBOX 360 手柄", "7-4 · Attached"} {
		if !tt.HasText(want) {
			t.Errorf("net detail missing %q; texts=%v", want, tt.Texts())
		}
	}
	if err := tt.Click("复制入站来源 100.64.0.9"); err != nil {
		t.Fatalf("click copy inbound remote: %v", err)
	}
	if copied != "100.64.0.9" {
		t.Errorf("copied = %q, want 100.64.0.9", copied)
	}
}

func TestProcessGPUSortFilterAndNetDiagPublicIPFlushDNS(t *testing.T) {
	h, p := fixture(t)
	h.Inject("system", core.Snapshot{
		Status: core.StatusOK,
		Health: 90,
		Readings: []core.Reading{
			{ID: "net", Label: "网络", Value: 1200, Unit: core.UnitBitmap, Text: "1.2 KB/s", Badge: "Wi-Fi"},
		},
		Processes: []core.Process{
			{Name: "chrome", Mem: 1200 << 20, CPU: 4.0, GPU: 0.0, PID: 100, PIDs: []uint32{100}},
			{Name: "blender", Mem: 200 << 20, CPU: 12.0, GPU: 68.5, PID: 200, PIDs: []uint32{200}},
			{Name: "code", Mem: 800 << 20, CPU: 2.0, GPU: 0.0, PID: 300, PIDs: []uint32{300}},
		},
	})
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)

	// 1. Full process view: GPU filter keeps only GPU-active processes and switches to GPU sort.
	p.OpenDetail("procs")
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("chrome") || !tt.HasText("blender") {
		t.Fatalf("process detail missing expected rows: %v", tt.Texts())
	}
	if err := tt.Click("仅看 GPU 占用"); err != nil {
		t.Fatalf("click GPU filter failed: %v", err)
	}
	if !tt.HasText("blender") || tt.HasText("chrome") {
		t.Fatalf("GPU filter did not isolate blender: %v", tt.Texts())
	}
	if !tt.HasText("68.5") {
		t.Fatalf("GPU percentage not shown for blender: %v", tt.Texts())
	}
	p.CloseDetail()

	// 2. Network detail: public IP copy and FlushDNS button.
	var copied string
	var flushed bool
	p.OnCopy = func(s string) { copied = s }
	p.OnFlushDNS = func() error {
		flushed = true
		return nil
	}
	p.OnFetchNetDiag = func(deliver func(core.NetDiag)) {
		deliver(core.NetDiag{
			ProxyServer:    "127.0.0.1:7890",
			PublicIP:       "123.147.244.125",
			PublicLocation: "中国 重庆 联通",
		})
	}
	p.OpenDetail("reading:net")
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("123.147.244.125") || !tt.HasText("中国 重庆 联通") {
		t.Fatalf("network detail missing public IP/location: %v", tt.Texts())
	}
	if err := tt.Click("出口 IP"); err != nil {
		t.Fatalf("click public IP row failed: %v", err)
	}
	if copied != "123.147.244.125" {
		t.Errorf("copied = %q, want 123.147.244.125", copied)
	}
	if err := tt.Click("刷新 DNS 缓存"); err != nil {
		t.Fatalf("click flush DNS failed: %v", err)
	}
	if !flushed {
		t.Errorf("OnFlushDNS was not called")
	}
}

func TestPhoneAudioDetailConnectDisconnectAndEmptyState(t *testing.T) {
	h, p := fixture(t)
	size := Fit(1920, 1040, 1.5)
	p.SetSize(size)

	var connectedID string
	var disconnected int
	var openedPath string
	p.OnPhoneAudioConnect = func(id string) error {
		connectedID = id
		return nil
	}
	p.OnPhoneAudioDisconnect = func() error {
		disconnected++
		return nil
	}
	p.OnOpen = func(path string) error {
		openedPath = path
		return nil
	}

	// 1. Ready state with paired phone: clicking Connect passes exact device ID.
	h.Inject("phoneaudio", core.Snapshot{
		Status:   core.StatusOK,
		Primary:  "state",
		Subtitle: "点击设备即可把手机声音接到电脑播放",
		Readings: []core.Reading{
			{ID: "state", Label: "手机音频", Text: "就绪", Badge: "1 台设备", Detail: "vivo X80"},
		},
		AudioDevices: []core.AudioDevice{
			{ID: "bt-vivo-x80", Name: "vivo X80"},
		},
	})
	p.OpenDetail("device:phoneaudio")
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("vivo X80") || !tt.HasText("待连接") {
		t.Fatalf("phoneaudio detail missing device or ready label: %v", tt.Texts())
	}
	if err := tt.Click("连接 vivo X80"); err != nil {
		t.Fatalf("failed to click connect button: %v", err)
	}
	if connectedID != "bt-vivo-x80" {
		t.Fatalf("connectedID = %q, want bt-vivo-x80", connectedID)
	}

	// 2. Playing state: clicking Disconnect triggers OnPhoneAudioDisconnect.
	h.Inject("phoneaudio", core.Snapshot{
		Status:   core.StatusOK,
		Primary:  "state",
		Title:    "vivo X80",
		Subtitle: "vivo X80 · 正在通过电脑播放声音",
		Readings: []core.Reading{
			{ID: "state", Label: "手机音频", Text: "播放中", Severity: core.SeverityOK, Badge: "蓝牙音频", Detail: "vivo X80"},
		},
		AudioDevices: []core.AudioDevice{
			{ID: "bt-vivo-x80", Name: "vivo X80", Connected: true},
		},
	})
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("播放中") || !tt.HasText("正在播放手机声音") {
		t.Fatalf("phoneaudio playing state missing labels: %v", tt.Texts())
	}
	if err := tt.Click("断开 vivo X80"); err != nil {
		t.Fatalf("failed to click disconnect button: %v", err)
	}
	if disconnected != 1 {
		t.Fatalf("disconnected = %d, want 1", disconnected)
	}

	// 3. Empty paired list: clicking button opens Windows Bluetooth settings.
	h.Inject("phoneaudio", core.Snapshot{
		Status:   core.StatusOK,
		Primary:  "state",
		Subtitle: "未发现支持蓝牙音频的已配对手机",
		Readings: []core.Reading{
			{ID: "state", Label: "手机音频", Text: "未配对", Badge: "蓝牙音频", Detail: "点此配对手机"},
		},
	})
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if err := tt.Click("打开系统蓝牙设置"); err != nil {
		t.Fatalf("failed to click open bluetooth settings: %v", err)
	}
	if openedPath != "ms-settings:bluetooth" {
		t.Fatalf("openedPath = %q, want ms-settings:bluetooth", openedPath)
	}
}

func TestPhoneAudioHeaderButtonAndNoCard(t *testing.T) {
	h, p := dashFixture(t)
	h.SetAppearance("dark")
	size := Fit(1706, 912, 1.5) // 440×740 DIP
	p.SetSize(size)

	// 1. Offline / disabled (no readings): neither header button nor card is shown.
	tt := ui.NewTester(p.View, size.Width, size.Height)
	if _, ok := tt.Find(phoneAudioLabel); ok {
		t.Fatalf("disabled phoneaudio should not appear in header; texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("查看手机音频详情"); ok {
		t.Fatalf("disabled phoneaudio should not render a dashboard card")
	}

	// 2. Enabled (playing): rendered as a compact header icon button, never as a
	// grid card, aligned with Refresh/Settings and clear of the weather block.
	h.Inject("phoneaudio", core.Snapshot{
		Status:   core.StatusOK,
		Primary:  "state",
		Title:    "vivo X80",
		Subtitle: "vivo X80 · 正在通过电脑播放声音",
		Readings: []core.Reading{
			{ID: "state", Label: "手机音频", Value: 100, Text: "播放中", Severity: core.SeverityOK, Badge: "蓝牙音频", Detail: "vivo X80"},
			{ID: "link", Label: "连接", Text: "蓝牙音频"},
		},
		AudioDevices: []core.AudioDevice{
			{ID: "bt-vivo-x80", Name: "vivo X80", Connected: true},
		},
	})
	tt = ui.NewTester(p.View, size.Width, size.Height)

	if _, ok := tt.Find("查看手机音频详情"); ok {
		t.Fatalf("phoneaudio should not occupy a dashboard grid card anymore")
	}
	btnRect, ok := tt.Find(phoneAudioLabel)
	if !ok {
		t.Fatalf("enabled phoneaudio header button missing; texts=%v", tt.Texts())
	}
	refreshRect, ok := tt.Find("刷新")
	if !ok {
		t.Fatalf("refresh button missing")
	}
	gearRect, ok := tt.Find("打开设置")
	if !ok {
		t.Fatalf("settings button missing")
	}
	if abs(btnRect.Y-refreshRect.Y) > 1 {
		t.Errorf("phoneaudio button y=%.1f not aligned with refresh y=%.1f", btnRect.Y, refreshRect.Y)
	}
	if btnRect.W > 30 || btnRect.H > 30 {
		t.Errorf("phoneaudio button size %.1f×%.1f should be a compact icon control", btnRect.W, btnRect.H)
	}
	if btnRect.X <= refreshRect.X || btnRect.X+btnRect.W >= gearRect.X {
		t.Errorf("phoneaudio button x=%.1f..%.1f not between refresh (%.1f) and settings (%.1f)",
			btnRect.X, btnRect.X+btnRect.W, refreshRect.X, gearRect.X)
	}
	if cityRect, ok := tt.Find("重庆"); ok && btnRect.X < cityRect.X+cityRect.W {
		t.Errorf("phoneaudio button at x=%.1f overlaps weather city ending at %.1f", btnRect.X, cityRect.X+cityRect.W)
	}
	if gearRect.X+gearRect.W > float32(size.Width)+0.5 {
		t.Errorf("settings button pushed past panel width %d: ends at %.1f", size.Width, gearRect.X+gearRect.W)
	}

	// 3. Clicking the header icon opens the phoneaudio detail page.
	if err := tt.Click(phoneAudioLabel); err != nil {
		t.Fatalf("failed to click phoneaudio header button: %v", err)
	}
	if p.DetailTarget() != "device:phoneaudio" {
		t.Fatalf("DetailTarget = %q, want device:phoneaudio", p.DetailTarget())
	}
	tt = ui.NewTester(p.View, size.Width, size.Height)
	if !tt.HasText("vivo X80") || !tt.HasText("播放中") {
		t.Fatalf("phoneaudio detail page did not render after clicking header button: %v", tt.Texts())
	}
	p.CloseDetail()

	// 4. Narrow panel hides the phoneaudio header button before essential controls.
	narrow := Fit(400, 400, 1)
	p.SetSize(narrow)
	tt = ui.NewTester(p.View, narrow.Width, narrow.Height)
	if _, ok := tt.Find(phoneAudioLabel); ok {
		t.Errorf("narrow header at %d DIPs still shows phoneaudio button", narrow.Width)
	}
	if gear, ok := tt.Find("打开设置"); !ok || gear.X+gear.W > float32(narrow.Width)+0.5 {
		t.Errorf("narrow header lost or clipped settings button: ok=%v rect=%+v width=%d", ok, gear, narrow.Width)
	}
}

func TestPhoneAudioButtonStateMapping(t *testing.T) {
	on, tip := phoneAudioButtonState(core.Snapshot{
		Status:  core.StatusOK,
		Primary: "state",
		Title:   "vivo X80",
		Readings: []core.Reading{
			{ID: "state", Text: "播放中", Severity: core.SeverityOK, Detail: "vivo X80"},
		},
		AudioDevices: []core.AudioDevice{{ID: "1", Name: "vivo X80", Connected: true}},
	})
	if !on || !strings.Contains(tip, "播放中") || !strings.Contains(tip, "vivo X80") {
		t.Errorf("playing state = (%v, %q), want active with device name", on, tip)
	}

	on, tip = phoneAudioButtonState(core.Snapshot{
		Status:  core.StatusOK,
		Primary: "state",
		Readings: []core.Reading{
			{ID: "state", Text: "就绪", Severity: core.SeverityNone, Detail: "vivo X80"},
		},
		AudioDevices: []core.AudioDevice{{ID: "1", Name: "vivo X80"}},
	})
	if on || !strings.Contains(tip, "就绪") || !strings.Contains(tip, "vivo X80") {
		t.Errorf("ready state = (%v, %q), want inactive with ready tooltip", on, tip)
	}

	on, tip = phoneAudioButtonState(core.Snapshot{
		Status:  core.StatusOK,
		Primary: "state",
		Readings: []core.Reading{
			{ID: "state", Text: "未配对", Severity: core.SeverityNone},
		},
	})
	if on || !strings.Contains(tip, "未发现已配对手机") {
		t.Errorf("unpaired state = (%v, %q), want inactive with pairing hint", on, tip)
	}
}
