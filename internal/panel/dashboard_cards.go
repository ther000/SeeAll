package panel

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

// dashColor maps a reading to our restrained glass-and-waveform semantic palette:
//   - Warning / Critical override immediately in amber / red.
//   - Battery & wireless peripheral charge use calm mint green.
//   - Dynamic telemetry uses the theme's ink (light) or ice-blue (dark) tone.
func dashColor(d dash, r core.Reading) ui.Color {
	switch r.Severity {
	case core.SeverityCritical:
		return d.Danger
	case core.SeverityWarn:
		return d.Warning
	}
	switch r.ID {
	case "battery":
		return d.mint
	case "state":
		if r.Severity == core.SeverityOK {
			return d.mint
		}
		if r.Severity == core.SeverityInfo {
			return d.Accent
		}
		return d.muted
	case "disk":
		return d.meterFill
	case "cpu", "gpu", "mem", "net", "temp":
		return d.waveCol
	}
	if r.Severity != core.SeverityNone {
		return d.palette().severityColor(r.Severity)
	}
	return d.waveCol
}

// isWaveReading returns true for fast-changing metrics that render as a 60-bar
// shared-timeline waveform, and false for slow-moving capacity/charge meters.
func isWaveReading(id string) bool {
	switch id {
	case "cpu", "gpu", "mem", "net", "temp":
		return true
	}
	return false
}

func dashIcon(id string) *ui.SVG {
	switch id {
	case "gpu":
		return iconGPU
	case "mem":
		return iconMem
	case "disk":
		return iconDisk
	case "net":
		return iconNet
	case "temp":
		return iconTemp
	case "battery":
		return iconBattery
	case "cpu":
		return iconCPU
	}
	return iconGauge
}

func dashValue(r core.Reading) (value, unit string) {
	if r.Text != "" {
		return splitUnit(r.Text)
	}
	if r.Unit == core.UnitPercent {
		return core.FormatNumber(r.Value), "%"
	}
	return splitUnit(r.Format())
}

func splitUnit(s string) (value, unit string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	i := len(s)
	for i > 0 {
		c := s[i-1]
		if c >= '0' && c <= '9' || c == '.' || c == '-' {
			break
		}
		i--
	}
	if i == 0 || i == len(s) {
		return s, ""
	}
	value = strings.TrimSpace(s[:i])
	if value == "" {
		return s, ""
	}
	return value, strings.TrimSpace(s[i:])
}

func dashDetail(snap core.Snapshot, r core.Reading) string {
	if r.ID == "net" && strings.HasPrefix(strings.TrimSpace(r.Detail), "上传") {
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Detail), "上传"))
		if rest != "" {
			return "↑ " + rest
		}
	}
	if r.ID != "cpu" && r.ID != "gpu" {
		return r.Detail
	}
	if r.ID == "gpu" {
		if vram, ok := snap.Reading("vram"); ok && vram.Detail != "" {
			return vram.Detail
		}
		return r.Detail
	}
	parts := make([]string, 0, 2)
	if r.Text == "" && r.Unit == core.UnitPercent {
		parts = append(parts, loadWord(r.Value))
	}
	if r.Detail != "" {
		parts = append(parts, r.Detail)
	}
	return strings.Join(parts, " · ")
}

func loadWord(percent float64) string {
	switch {
	case percent < 30:
		return "低负载"
	case percent < 70:
		return "中负载"
	}
	return "高负载"
}

func usedFraction(r core.Reading) (float64, bool) {
	if v, ok := percentIn(r.Detail); ok {
		return clamp01(v / 100), true
	}
	if v, ok := percentIn(r.Badge); ok {
		return clamp01(v / 100), true
	}
	return 0, false
}

func percentIn(s string) (float64, bool) {
	end := strings.IndexByte(s, '%')
	if end <= 0 {
		return 0, false
	}
	start := end
	for start > 0 {
		c := s[start-1]
		if c >= '0' && c <= '9' || c == '.' {
			start--
			continue
		}
		break
	}
	if start == end {
		return 0, false
	}
	v, err := strconv.ParseFloat(s[start:end], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func dashChart(c *ui.Context, d dash, in *app.Instance, r core.Reading, color ui.Color, height float32) ui.Element {
	var history []float64
	if in != nil {
		history = in.History(r.ID)
	}
	return ui.Box(c).Shrink(0).Height(height).Draw(func(pt *ui.Painter, rect ui.Rect) {
		drawDashChart(pt, rect, d, r, history, color)
	})
}

func drawDashChart(pt *ui.Painter, r ui.Rect, d dash, reading core.Reading, history []float64, color ui.Color) {
	if isWaveReading(reading.ID) {
		drawWaveformBars(pt, r, d, history, reading.Value, 60, reading.ID == "net",
			reading.Severity == core.SeverityWarn, reading.Severity == core.SeverityCritical, true)
		return
	}
	switch reading.ID {
	case "disk":
		if used, ok := usedFraction(reading); ok {
			drawTickedMeter(pt, r, d, used, color)
		}
		return
	case "battery":
		drawTickedMeter(pt, r, d, clamp01(reading.Value/100), color)
		return
	case "state":
		drawStatusTrack(pt, r, d, clamp01(reading.Value/100), color)
		return
	}
	if reading.Unit == core.UnitPercent {
		drawTickedMeter(pt, r, d, clamp01(reading.Value/100), color)
		return
	}
	if reading.Text != "" && !isNumericText(reading.Text) {
		drawStatusTrack(pt, r, d, clamp01(reading.Value/100), color)
		return
	}
	if len(history) >= 2 {
		drawWaveformBars(pt, r, d, history, reading.Value, 60, true,
			reading.Severity == core.SeverityWarn, reading.Severity == core.SeverityCritical, true)
	}
}

// downsampleMax reduces a history slice to at most bars buckets by taking the
// maximum value in each bucket so short spikes are never smoothed away.
func downsampleMax(values []float64, current float64, bars int) []float64 {
	if bars <= 0 {
		return nil
	}
	if len(values) == 0 {
		return []float64{current}
	}
	if len(values) <= bars {
		out := make([]float64, len(values))
		copy(out, values)
		out[len(out)-1] = current
		return out
	}
	out := make([]float64, bars)
	n := len(values)
	for i := 0; i < bars; i++ {
		start := i * n / bars
		end := (i + 1) * n / bars
		if end <= start {
			end = start + 1
		}
		if end > n {
			end = n
		}
		mx := values[start]
		for j := start + 1; j < end; j++ {
			if values[j] > mx {
				mx = values[j]
			}
		}
		out[i] = mx
	}
	out[bars-1] = current
	return out
}

// drawWaveformBars renders an honest-scale vertical bar track with a 50% dashed
// guide and a whisper baseline so low-load metrics remain visibly alive.
func drawWaveformBars(pt *ui.Painter, r ui.Rect, d dash, history []float64, current float64, bars int, relative, warn, crit, showGuides bool) {
	if r.W <= 4 || r.H <= 3 || bars <= 0 {
		return
	}
	if showGuides {
		midY := r.Y + r.H*0.5
		for x := r.X; x < r.X+r.W; x += 5 {
			segW := min32(2, r.X+r.W-x)
			pt.Fill(ui.Rect{X: x, Y: midY, W: segW, H: 1}, d.waveMid, 0)
		}
	}
	pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, d.waveBase, 0)

	samples := downsampleMax(history, current, bars)
	if len(samples) == 0 {
		return
	}
	scale := 100.0
	if relative {
		scale = 4.0
		for _, v := range samples {
			if v > scale {
				scale = v
			}
		}
	}

	col := d.waveCol
	peakCol := d.wavePeak
	if crit {
		col = d.Danger
		peakCol = d.Danger
	} else if warn {
		col = d.Warning
		peakCol = d.Warning
	}

	gap := float32(1.2)
	if bars <= 16 {
		gap = 1.4
	}
	bw := (r.W - gap*float32(bars-1)) / float32(bars)
	if bw < 1 {
		bw = 1
		gap = max32(0, (r.W-bw*float32(bars))/float32(max(bars-1, 1)))
	}
	rad := min32(bw*0.35, 1.0)
	offset := bars - len(samples)
	baseAlpha := float32(0.30)
	if d.Dark {
		baseAlpha = 0.36
	}
	usableH := max32(r.H-2, 2)
	minH := float32(2.2)
	if r.H <= 12 {
		minH = 1.6
	}

	for i, v := range samples {
		frac := clamp01(v / scale)
		h := max32(minH, float32(frac)*usableH)
		x := r.X + float32(offset+i)*(bw+gap)
		y := r.Y + r.H - 1 - h
		c := col
		alpha := baseAlpha + 0.56*float32(frac)
		if i == len(samples)-1 {
			c = peakCol
			alpha = 0.98
		}
		pt.Fill(ui.Rect{X: x, Y: y, W: bw, H: h}, c.Alpha(alpha), rad)
	}
}

// drawTickedMeter renders a quiet 6px horizontal meter with subtle 25%/50%/75%
// tick cuts for slow-moving capacity and battery readings.
func drawTickedMeter(pt *ui.Painter, r ui.Rect, d dash, frac float64, color ui.Color) {
	const h = float32(6)
	if r.W <= 4 {
		return
	}
	y := r.Y + (r.H-h)/2
	pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, d.track, h/2)
	clamped := clamp01(frac)
	if clamped > 0 {
		fw := max32(r.W*float32(clamped), h)
		if fw > r.W {
			fw = r.W
		}
		pt.Fill(ui.Rect{X: r.X, Y: y, W: fw, H: h}, color, h/2)
	}
	for _, at := range []float32{0.25, 0.50, 0.75} {
		tx := r.X + r.W*at
		pt.Fill(ui.Rect{X: tx, Y: y, W: 1, H: h}, d.tickCut, 0)
	}
}

// drawStatusTrack renders a calm 6px smooth pill bar aligned vertically with
// drawTickedMeter for discrete status cards (such as phone audio playback).
func drawStatusTrack(pt *ui.Painter, r ui.Rect, d dash, frac float64, color ui.Color) {
	const h = float32(6)
	if r.W <= 4 {
		return
	}
	y := r.Y + (r.H-h)/2
	pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, d.track, h/2)
	clamped := clamp01(frac)
	if clamped <= 0 {
		return
	}
	fw := max32(r.W*float32(clamped), h)
	if fw > r.W {
		fw = r.W
	}
	pt.Fill(ui.Rect{X: r.X, Y: y, W: fw, H: h}, color, h/2)
}

// isNumericText reports whether s starts with a numeric measurement (such as
// "42%", "1.2 GB", or "3/4"), as opposed to a localized status word like "播放中".
func isNumericText(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	c := s[0]
	return (c >= '0' && c <= '9') || c == '-' || c == '<' || c == '>'
}

// drawBar renders a clean pill bar (used by detail volume strips and mini steady items).
func drawBar(pt *ui.Painter, r ui.Rect, track ui.Color, v float64, color ui.Color) {
	h := min32(5, max32(r.H, 3))
	y := r.Y + (r.H-h)/2
	pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, track, h/2)
	frac := clamp01(v)
	if frac <= 0 {
		return
	}
	fw := max32(r.W*float32(frac), h)
	if fw > r.W {
		fw = r.W
	}
	pt.Fill(ui.Rect{X: r.X, Y: y, W: fw, H: h}, color, h/2)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
