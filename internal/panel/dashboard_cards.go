package panel

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"seeall/internal/app"
	"seeall/internal/core"
)

// dashColor picks the semantic instrument hue for a reading. Normal readings
// carry their distinct category hue; warning and critical severities override
// immediately so anomalies cut through the grid at a glance.
func dashColor(d dash, r core.Reading) ui.Color {
	switch r.Severity {
	case core.SeverityCritical:
		return d.Danger
	case core.SeverityWarn:
		return d.Warning
	}
	switch r.ID {
	case "gpu":
		return d.amber
	case "mem":
		if d.violet != ui.Transparent {
			return d.violet
		}
		return d.gold
	case "disk", "net":
		return d.blue
	case "temp", "cpu":
		return d.teal
	case "battery":
		return d.mint
	}
	if r.Severity != core.SeverityNone {
		return d.palette().severityColor(r.Severity)
	}
	return d.teal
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
	if r.ID != "cpu" && r.ID != "gpu" {
		return r.Detail
	}
	parts := make([]string, 0, 2)
	if r.Text == "" && r.Unit == core.UnitPercent {
		parts = append(parts, loadWord(r.Value))
	}
	switch {
	case r.ID == "gpu":
		if vram, ok := snap.Reading("vram"); ok && vram.Detail != "" {
			parts = append(parts, vram.Detail)
		} else if r.Detail != "" {
			parts = append(parts, r.Detail)
		}
	case r.Detail != "":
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

func dashChart(c *ui.Context, d dash, in *app.Instance, r core.Reading, color ui.Color) ui.Element {
	history := in.History(r.ID)
	return ui.Box(c).Shrink(0).Height(dashChartH).Draw(func(pt *ui.Painter, rect ui.Rect) {
		drawDashChart(pt, rect, d, r, history, color)
	})
}

func drawDashChart(pt *ui.Painter, r ui.Rect, d dash, reading core.Reading, history []float64, color ui.Color) {
	switch reading.ID {
	case "disk":
		if used, ok := usedFraction(reading); ok {
			drawBar(pt, r, d.track, d.trackBorder, used, color)
		}
		return
	case "temp":
		drawBar(pt, r, d.track, d.trackBorder, clamp01(reading.Value/100), color)
		return
	case "battery":
		drawBar(pt, r, d.track, d.trackBorder, clamp01(reading.Value/100), color)
		return
	case "mem":
		if len(history) >= 2 {
			drawArea(pt, r, history, color, 0, top(history), true)
			return
		}
	}
	if len(history) < 2 && !dashShaped(reading.ID) {
		return
	}
	if !varies(history) {
		drawCalmLine(pt, r, color)
		return
	}
	lo, hi := spanOf(history)
	drawArea(pt, r, history, color, lo, hi, true)
}

func dashShaped(id string) bool {
	switch id {
	case "cpu", "gpu", "mem", "net":
		return true
	}
	return false
}

func top(values []float64) float64 {
	hi := 0.0
	for _, v := range values {
		hi = math.Max(hi, v)
	}
	hi *= 1.08
	if hi <= 0 {
		return 1
	}
	return hi
}

func spanOf(values []float64) (lo, hi float64) {
	lo, hi = values[0], values[0]
	for _, v := range values {
		lo = math.Min(lo, v)
		hi = math.Max(hi, v)
	}
	if hi-lo < 1e-9 {
		hi = lo + 1
	}
	pad := (hi - lo) * 0.22
	return lo - pad, hi + pad
}

func point(r ui.Rect, i, n int, v, lo, hi float64) (x, y float32) {
	if n <= 1 {
		return r.X, r.Y + r.H/2
	}
	x = r.X + r.W*float32(i)/float32(n-1)
	at := clamp01((v - lo) / (hi - lo))
	y = r.Y + r.H - r.H*float32(at)
	return x, y
}

// drawArea renders a silky quadratic-smoothed area curve with a soft vertical
// fade underneath, a luminous stroke along the crest, and an optional live
// beacon dot at the rightmost sample.
func drawArea(pt *ui.Painter, r ui.Rect, values []float64, color ui.Color, lo, hi float64, beacon bool) {
	if len(values) < 2 || r.W <= 2 || r.H <= 2 {
		return
	}
	// Reserve 3px on the right when drawing a live beacon so the dot never
	// clips against the chart box edge.
	plot := r
	if beacon {
		plot.W = max32(plot.W-3.5, 2)
	}
	plot.Y += 1.5
	plot.H = max32(plot.H-3, 2)

	xs := make([]float32, len(values))
	ys := make([]float32, len(values))
	for i, v := range values {
		xs[i], ys[i] = point(plot, i, len(values), v, lo, hi)
	}

	line := &ui.Path{}
	area := &ui.Path{}

	line.MoveTo(xs[0], ys[0])
	area.MoveTo(xs[0], r.Y+r.H)
	area.LineTo(xs[0], ys[0])

	if len(values) == 2 {
		line.LineTo(xs[1], ys[1])
		area.LineTo(xs[1], ys[1])
	} else {
		for i := 1; i < len(values)-1; i++ {
			midX := (xs[i] + xs[i+1]) * 0.5
			midY := (ys[i] + ys[i+1]) * 0.5
			line.QuadTo(xs[i], ys[i], midX, midY)
			area.QuadTo(xs[i], ys[i], midX, midY)
		}
		last := len(values) - 1
		line.QuadTo(xs[last-1], ys[last-1], xs[last], ys[last])
		area.QuadTo(xs[last-1], ys[last-1], xs[last], ys[last])
	}
	last := len(values) - 1
	area.LineTo(xs[last], r.Y+r.H)
	area.Close()

	pt.FillPathGradient(area, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: color.Alpha(0.32), At: 0},
		{Color: color.Alpha(0.08), At: 0.65},
		{Color: color.Alpha(0.0), At: 1},
	}})
	pt.StrokePath(line, 1.75, color)

	if beacon {
		lx, ly := xs[last], ys[last]
		halo := &ui.Path{}
		halo.Circle(lx, ly, 4.2)
		pt.FillPath(halo, color.Alpha(0.24))
		dot := &ui.Path{}
		dot.Circle(lx, ly, 2.2)
		pt.FillPath(dot, color)
	}
}

// drawCalmLine draws a steady/idle reading as a crisp horizontal telemetry
// baseline with a whisper gradient wash and calm live beacon on the right.
func drawCalmLine(pt *ui.Painter, r ui.Rect, color ui.Color) {
	if r.W <= 6 || r.H <= 2 {
		return
	}
	endX := r.X + r.W - 3.5
	y := r.Y + r.H*0.64

	wash := ui.Rect{X: r.X, Y: y, W: endX - r.X, H: r.Y + r.H - y}
	if wash.H > 1 {
		pt.FillGradient(wash, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: color.Alpha(0.16), At: 0},
			{Color: color.Alpha(0.0), At: 1},
		}}, 0)
	}
	pt.Line(r.X, y, endX, y, 1.4, color.Alpha(0.75))

	halo := &ui.Path{}
	halo.Circle(endX, y, 3.8)
	pt.FillPath(halo, color.Alpha(0.22))
	dot := &ui.Path{}
	dot.Circle(endX, y, 2.0)
	pt.FillPath(dot, color)
}

// drawBar renders a recessed precision capsule track with a luminous horizontal
// gradient fill.
func drawBar(pt *ui.Painter, r ui.Rect, track, trackBorder ui.Color, v float64, color ui.Color) {
	const h = 6
	y := r.Y + (r.H-h)/2
	tr := ui.Rect{X: r.X, Y: y, W: r.W, H: h}
	pt.Fill(tr, track, h/2)
	if trackBorder != ui.Transparent {
		pt.Stroke(tr, trackBorder, h/2, 1)
	}
	frac := clamp01(v)
	if frac <= 0 {
		return
	}
	fw := max32(r.W*float32(frac), h)
	if fw > r.W {
		fw = r.W
	}
	pt.FillGradient(ui.Rect{X: r.X, Y: y, W: fw, H: h}, ui.LinearGradient{
		Angle: 90,
		Stops: []ui.GradientStop{
			{Color: color.Alpha(0.68), At: 0},
			{Color: color, At: 1},
		},
	}, h/2)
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

func varies(values []float64) bool {
	if len(values) < 4 {
		return false
	}
	lo, hi := values[0], values[0]
	for _, v := range values {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	return hi-lo > 1e-9
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
