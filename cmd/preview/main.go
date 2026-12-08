// Command preview renders the panel to PNG files without a window, so that
// its layout can be checked on machines without a desktop session and
// compared between changes.
//
//	go run ./cmd/preview -out docs
package main

import (
	"flag"
	"fmt"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
	"seeall/internal/panel"
	"seeall/internal/tray"
)

func main() {
	out := flag.String("out", "docs", "directory for the PNG files")
	scale := flag.Float64("scale", 2, "pixel scale")
	width := flag.Int("width", 0, "panel width in DIPs; 0 takes the display's")
	height := flag.Int("height", 0, "panel height in DIPs; 0 takes the display's")
	appearance := flag.String("appearance", "light", "panel appearance: light, dark, or auto")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}

	// The preview draws the panel this machine gets: a 2560×1440 display at
	// 150% scaling, so the work area is 1706×912 DIPs, less the margin that
	// keeps the panel off the screen edge and above the taskbar. The design is
	// in pixels, so the scale decides how many DIPs the same pixels take.
	const displayScale = 1.5
	area := tray.Inset(mygo.Rectangle{Width: 1706, Height: 912},
		panel.MarginDIP(displayScale))
	fitted := panel.Fit(area.Width, area.Height, displayScale)

	// The panel has two pages: the machine's dashboard and the settings. Both
	// are drawn at the size this display gives the panel — 440×740 DIPs — and
	// the scale is pixels per design pixel, so a shot is 1320×2220 at -scale 2
	// whichever page it shows.
	//
	// Drawing the view at 660×1110 DIPs instead would show a 100% display,
	// where the panel keeps the design's pixels but draws its page in DIPs:
	// that panel is a good deal taller than its dashboard, and the shot would
	// be a third empty.
	shotScale := float32(*scale) * float32(displayScale)
	shots := []struct {
		name     string
		row      string
		mini     bool
		trayMenu bool
		detail   string
	}{
		// No row: the dashboard is one page whichever monitor the app
		// remembers.
		{"panel-dashboard", "", false, false, ""},
		{"panel-dashboard-settings", panel.SettingsPage, false, false, ""},
		{"panel-mini", "", true, false, ""},
		{"panel-detail", "", false, false, "reading:gpu"},
		{"panel-traymenu", "", false, true, ""},
	}
	for _, shot := range shots {
		size := fitted
		if shot.mini {
			size = panel.FitMini(area.Width, area.Height)
		}
		hHost, p := fixture(size)
		hHost.SetAppearance(*appearance)
		if shot.row != "" {
			p.SetSelected(shot.row)
		}
		if shot.mini {
			p.Mini = true
		}
		if shot.detail != "" {
			p.OpenDetail(shot.detail)
		}
		w, h := size.Width, size.Height
		view := p.View
		if shot.trayMenu {
			w, h = panel.TrayMenuWidth, p.TrayMenuHeight()
			act := panel.TrayMenuActions{
				PanelVisible: true,
				Hotkey:       "Alt+S",
			}
			view = func(c *ui.Context) { p.TrayMenuView(c, act) }
		} else if !shot.mini {
			if *width != 0 {
				w = *width
			}
			if *height != 0 {
				h = *height
			}
		}
		img := ui.Render(view, w, h, shotScale)
		path := filepath.Join(*out, shot.name+".png")
		f, err := os.Create(path)
		if err != nil {
			log.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			log.Fatal(err)
		}
		f.Close()
		fmt.Printf("wrote %s (%d×%d)\n", path, w, h)
	}
}

// fixture builds a host with the built-in plugins and fills it with the data a
// real machine and its mouse would show, so the preview is deterministic.
func fixture(size panel.Metrics) (*app.Host, *panel.App) {
	dir, err := os.MkdirTemp("", "seeall-preview")
	if err != nil {
		log.Fatal(err)
	}
	host := app.NewHost(dir)
	if err := host.Load(); err != nil {
		log.Fatal(err)
	}
	// Stop the plugins' own polling: the preview shows what it injects.
	host.Stop()
	host.OnChange = func() {}
	host.ClearHistory()

	now := time.Now()
	inject := func(id string, snap core.Snapshot, history map[string][]float64) {
		if !host.Inject(id, snap) {
			log.Fatalf("预览：没有实例 %q", id)
		}
		for reading, values := range history {
			host.InjectHistory(id, reading, values)
		}
	}

	inject("mouse", core.Snapshot{
		At: now.Add(-2 * time.Second), Status: core.StatusOK,
		Title: "Rapoo Gaming Device", Subtitle: "无线 · 72%", Primary: "battery",
		Readings: []core.Reading{
			{ID: "battery", Label: "电量", Value: 72, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Detail: "2 秒前"},
			{ID: "link", Label: "连接", Text: "无线", Severity: core.SeverityOK},
			{ID: "dpi", Label: "DPI", Value: 1200, Severity: core.SeverityNone, Detail: "来自状态帧"},
		},
	}, map[string][]float64{"battery": wave(72, 40, 8, 3)})
	inject("bluetooth", core.Snapshot{Status: core.StatusOffline, Primary: "battery"}, nil)

	// The machine, as the dashboard describes it: the sky over it, a score, the
	// four facts across the top, the six parts of it, the battery, and the
	// programs behind the numbers.
	inject("system", core.Snapshot{
		At: now.Add(-1 * time.Second), Status: core.StatusOK,
		Title: "DESKTOP-4K1", Subtitle: "Windows 11 26H2 · windows/amd64", Primary: "cpu",
		Health: 90, HealthNote: "很好", HealthDetail: "扣分项：温度 54°C (-10)",
		Weather: &core.Weather{
			TempC: 18, FeelsLikeC: 17, HasFeelsLike: true,
			Humidity: 62, HasHumidity: true,
			LowC: 14, HighC: 21, HasRange: true,
			Text: "多云", Kind: "partly", Place: "重庆",
			At: now.Add(-4 * time.Minute),
		},
		Facts: []core.Fact{
			{Value: "Ryzen 7 6800H"},
			{Value: "13.7 GB"},
			{Value: "Windows 11 26H2"},
			{Label: "已运行", Value: "2天2小时"},
		},
		Processes: []core.Process{
			{Name: "chrome", Mem: 1520 * 1024 * 1024, CPU: 8.4, Count: 18, PID: 1001, PIDs: []uint32{1001}},
			{Name: "Code", Mem: 780 * 1024 * 1024, CPU: 2.1, Count: 9, PID: 1002, PIDs: []uint32{1002}},
			{Name: "QQ", Mem: 391 * 1024 * 1024, CPU: 0, Count: 4, PID: 1024, PIDs: []uint32{1024}},
			{Name: "DeepSeek Harness", Mem: 254 * 1024 * 1024, CPU: 0, Count: 2, PID: 2048, PIDs: []uint32{2048}},
			{Name: "Windows 服务主进程", Mem: 222 * 1024 * 1024, CPU: 3.3, Count: 12, PID: 300},
			{Name: "msedgewebview2", Mem: 186 * 1024 * 1024, CPU: 0.4, Count: 6, PID: 3072, PIDs: []uint32{3072}},
			{Name: "Everything", Mem: 143 * 1024 * 1024, CPU: 0, Count: 1, PID: 4096, PIDs: []uint32{4096}},
			{Name: "Quicker", Mem: 128 * 1024 * 1024, CPU: 0, Count: 1, PID: 5120, PIDs: []uint32{5120}},
			{Name: "explorer", Mem: 112 * 1024 * 1024, CPU: 0.2, Count: 1, PID: 5200},
			{Name: "SearchHost", Mem: 94 * 1024 * 1024, CPU: 0.1, Count: 1, PID: 5300},
			{Name: "dwm", Mem: 86 * 1024 * 1024, CPU: 0.6, Count: 1, PID: 5400},
			{Name: "WeChat", Mem: 74 * 1024 * 1024, CPU: 0, Count: 3, PID: 5500, PIDs: []uint32{5500}},
		},
		Volumes: []core.Volume{
			{Drive: "C:", Label: "系统", Free: 63 * 1024 * 1024 * 1024, Total: 159 * 1024 * 1024 * 1024},
			{Drive: "D:", Label: "数据", Free: 320 * 1024 * 1024 * 1024, Total: 512 * 1024 * 1024 * 1024},
		},
		Readings: []core.Reading{
			{ID: "cpu", Label: "CPU", Value: 5, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "2.24 GHz", Detail: "16 线程"},
			{ID: "gpu", Label: "GPU", Value: 4, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "RTX 3060", Detail: "50°C · 2.1 / 5.9 GB",
				Details: []core.Fact{
					{Label: "显卡型号", Value: "NVIDIA GeForce RTX 3060 Laptop GPU"},
					{Label: "显存占用", Value: "2.1 GB / 5.9 GB"},
					{Label: "GPU 温度", Value: "50°C"},
				}},
			{ID: "mem", Label: "内存", Value: 46, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "压力正常", Detail: "6.39 GB / 13.7 GB"},
			{ID: "disk", Label: "可用空间", Value: 63 * 1024 * 1024 * 1024, Unit: core.UnitBytes,
				Severity: core.SeverityOK, Badge: "C: · 159 GB", Detail: "已用 96 GB · 60%"},
			{ID: "net", Label: "网络", Text: "<1 KB/s",
				Severity: core.SeverityOK, Badge: "Wi-Fi", Detail: "上传 <1 KB/s"},
			{ID: "temp", Label: "温度", Value: 54, Text: "54°C",
				Severity: core.SeverityOK, Badge: "正常", Detail: "系统 54° · GPU 50°"},
			{ID: "vram", Label: "显存", Value: 36, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Detail: "2.1 GB / 5.9 GB"},
			{ID: "battery", Label: "电池", Value: 100, Unit: core.UnitPercent,
				Severity: core.SeverityOK, Badge: "健康 78%", Detail: "已充满"},
			{ID: "uptime", Label: "开机", Text: "2天2小时", Severity: core.SeverityNone},
		},
	}, map[string][]float64{
		// A processor at rest draws a dashed line, a busy one a shape.
		"cpu":     flat(5, 60),
		"gpu":     wave(4, 60, 3, 4),
		"mem":     wave(46, 60, 3, 11),
		"net":     {900, 1400, 3000, 9000, 22000, 41000, 52000},
		"battery": flat(100, 60),
	})

	p := panel.New(host)
	p.SetSize(size)
	return host, p
}

// wave makes a plausible history of count samples that ends at v.
func wave(v float64, count int, wobble, seed float64) []float64 {
	out := make([]float64, 0, count)
	for i := 0; i < count; i++ {
		phase := float64(i)/3 + seed
		drift := wobble * float64(i) / float64(count)
		out = append(out, math.Max(0, v-drift+wobble*0.6*math.Sin(phase)))
	}
	return out
}

// flat makes a history of one value: a reading that is not moving.
func flat(v float64, count int) []float64 {
	out := make([]float64, count)
	for i := range out {
		out[i] = v
	}
	return out
}
