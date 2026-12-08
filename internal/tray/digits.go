package tray

import (
	"image"
	"image/color"
	"math"
)

// digitGeom describes a single digit in normalized coordinates where y runs
// 0..1 and x runs 0..advance. Each primitive is evaluated by exact SDF and
// combined via min(), yielding smooth rounded joins with zero overdraw.
type digitGeom struct {
	advance float64
	segs    [][4]float64 // x1, y1, x2, y2
	arcs    []glyphArc
	rings   [][3]float64 // cx, cy, r (full 360-degree ring)
	stadium [][5]float64 // x1, y1, x2, y2, r (pill outline)
}

// glyphArc is a clockwise circular arc from startDeg to endDeg where 0 deg is
// 12 o'clock (0, -1).
type glyphArc struct {
	cx, cy, r         float64
	startDeg, endDeg  float64
}

var vectorDigits = map[rune]digitGeom{
	'0': {
		advance: 0.60,
		stadium: [][5]float64{{0.30, 0.28, 0.30, 0.72, 0.27}},
	},
	'1': {
		advance: 0.40,
		segs: [][4]float64{
			{0.23, 0.04, 0.23, 0.96},
			{0.06, 0.21, 0.23, 0.04},
			{0.09, 0.96, 0.35, 0.96},
		},
	},
	'2': {
		advance: 0.60,
		arcs: []glyphArc{
			{cx: 0.30, cy: 0.28, r: 0.25, startDeg: -68, endDeg: 132},
		},
		segs: [][4]float64{
			{0.30 + 0.25*math.Sin(132*math.Pi/180), 0.28 - 0.25*math.Cos(132*math.Pi/180), 0.05, 0.96},
			{0.05, 0.96, 0.56, 0.96},
		},
	},
	'3': {
		advance: 0.60,
		arcs: []glyphArc{
			{cx: 0.29, cy: 0.25, r: 0.22, startDeg: -65, endDeg: 180},
			{cx: 0.29, cy: 0.73, r: 0.24, startDeg: 0, endDeg: 245},
		},
		segs: [][4]float64{
			{0.23, 0.48, 0.29, 0.48},
		},
	},
	'4': {
		advance: 0.62,
		segs: [][4]float64{
			{0.42, 0.04, 0.04, 0.67},
			{0.04, 0.67, 0.58, 0.67},
			{0.42, 0.04, 0.42, 0.96},
		},
	},
	'5': {
		advance: 0.60,
		segs: [][4]float64{
			{0.52, 0.04, 0.11, 0.04},
			{0.11, 0.04, 0.09, 0.48},
		},
		arcs: []glyphArc{
			{cx: 0.29, cy: 0.69, r: 0.26, startDeg: -50, endDeg: 232},
		},
	},
	'6': {
		advance: 0.60,
		rings:   [][3]float64{{0.30, 0.70, 0.26}},
		arcs: []glyphArc{
			{cx: 0.35, cy: 0.36, r: 0.31, startDeg: -90, endDeg: 22},
		},
		segs: [][4]float64{
			{0.04, 0.36, 0.04, 0.70},
		},
	},
	'7': {
		advance: 0.58,
		segs: [][4]float64{
			{0.04, 0.04, 0.54, 0.04},
			{0.54, 0.04, 0.21, 0.96},
		},
	},
	'8': {
		advance: 0.60,
		rings: [][3]float64{
			{0.30, 0.25, 0.21},
			{0.30, 0.72, 0.25},
		},
	},
	'9': {
		advance: 0.60,
		rings:   [][3]float64{{0.30, 0.30, 0.26}},
		arcs: []glyphArc{
			{cx: 0.25, cy: 0.64, r: 0.31, startDeg: 90, endDeg: 202},
		},
		segs: [][4]float64{
			{0.56, 0.30, 0.56, 0.64},
		},
	},
}

// drawNumber centers rounded geometric digits inside the ring hole using
// single-pass analytic SDF rendering.
func drawNumber(img *image.NRGBA, text string, ink color.NRGBA, size int) {
	if text == "" || ink.A == 0 {
		return
	}
	runes := []rune(text)
	n := len(runes)

	// Scale glyph height, tracking, and stroke weight by digit count so 1, 2,
	// and 3 digits all stay balanced and well inside the ring's inner radius.
	var gh, gapFrac, strokeFrac float64
	switch n {
	case 1:
		gh = float64(size) * 0.42
		gapFrac = 0.16
		strokeFrac = 0.078
	case 2:
		gh = float64(size) * 0.365
		gapFrac = 0.16
		strokeFrac = 0.074
	default:
		gh = float64(size) * 0.28
		gapFrac = 0.17
		strokeFrac = 0.058
	}

	gap := gh * gapFrac
	strokeR := float64(size) * strokeFrac / 2

	totalW := 0.0
	for i, r := range runes {
		g, ok := vectorDigits[r]
		if !ok {
			continue
		}
		if i > 0 {
			totalW += gap
		}
		totalW += g.advance * gh
	}

	ox := (float64(size) - totalW) / 2
	oy := (float64(size) - gh) / 2

	cursorX := ox
	for i, r := range runes {
		g, ok := vectorDigits[r]
		if !ok {
			continue
		}
		if i > 0 {
			cursorX += gap
		}
		drawDigitSDF(img, g, cursorX, oy, gh, strokeR, ink)
		cursorX += g.advance * gh
	}
}

func drawDigitSDF(img *image.NRGBA, g digitGeom, ox, oy, scale, strokeR float64, c color.NRGBA) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	pad := strokeR + 2.0
	x0 := maxInt(0, int(math.Floor(ox-pad)))
	x1 := minInt(w-1, int(math.Ceil(ox+g.advance*scale+pad)))
	y0 := maxInt(0, int(math.Floor(oy-pad)))
	y1 := minInt(h-1, int(math.Ceil(oy+scale+pad)))
	baseA := float64(c.A) / 255

	for y := y0; y <= y1; y++ {
		ny := (float64(y) + 0.5 - oy) / scale
		for x := x0; x <= x1; x++ {
			nx := (float64(x) + 0.5 - ox) / scale
			minD := math.Inf(1)

			for _, s := range g.segs {
				if d := segDist(nx, ny, s[0], s[1], s[2], s[3]); d < minD {
					minD = d
				}
			}
			for _, a := range g.arcs {
				if d := arcDist(nx, ny, a.cx, a.cy, a.r, a.startDeg, a.endDeg); d < minD {
					minD = d
				}
			}
			for _, rg := range g.rings {
				if d := math.Abs(math.Hypot(nx-rg[0], ny-rg[1]) - rg[2]); d < minD {
					minD = d
				}
			}
			for _, st := range g.stadium {
				if d := math.Abs(segDist(nx, ny, st[0], st[1], st[2], st[3]) - st[4]); d < minD {
					minD = d
				}
			}

			distPx := minD*scale - strokeR
			cov := clamp01(0.5 - distPx)
			if cov > 0 {
				blendAt(img, x, y, c, cov*baseA)
			}
		}
	}
}

// arcDist returns the Euclidean distance from (px,py) to the circular arc
// centered at (cx,cy) with radius r spanning clockwise from startDeg to endDeg
// (0 deg = 12 o'clock, endDeg > startDeg).
func arcDist(px, py, cx, cy, r, startDeg, endDeg float64) float64 {
	dx, dy := px-cx, py-cy
	startRad := startDeg * math.Pi / 180
	endRad := endDeg * math.Pi / 180
	sweep := endRad - startRad

	// Angle of (px,py) clockwise from 12 o'clock, shifted relative to startRad in [0, 2*pi).
	ang := math.Atan2(dx, -dy) - startRad
	ang = math.Mod(ang, 2*math.Pi)
	if ang < 0 {
		ang += 2 * math.Pi
	}
	if ang <= sweep {
		return math.Abs(math.Hypot(dx, dy) - r)
	}
	sx, sy := cx+r*math.Sin(startRad), cy-r*math.Cos(startRad)
	ex, ey := cx+r*math.Sin(endRad), cy-r*math.Cos(endRad)
	return math.Min(math.Hypot(px-sx, py-sy), math.Hypot(px-ex, py-ey))
}
