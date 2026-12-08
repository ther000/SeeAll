// Package tray draws the notification-area icon and works out where the
// panel goes: next to the icon, inside the work area.
package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/egoist/mygo"
)

// Size is the icon's size in pixels: 64px gives crisp downsampling on Windows
// 11 taskbars across 100%–250% DPI scaling.
const Size = 64

// State is what the icon shows: a battery level, or that there is none.
type State struct {
	// Level is 0..100; a negative value means no reading yet.
	Level float64
	// Color is the ring's color: the reading's severity.
	Color color.NRGBA
	// Waiting draws three dots instead of a level: a source that has not
	// reported.
	Waiting bool
	// Offline draws an empty ring in gray.
	Offline bool
	// Dark tells whether the taskbar (or the macOS menu bar) is dark, so
	// the icon's ink stays visible on it.
	Dark bool
}

// Icon renders the tray icon: a subtle dial disc, a smooth SDF progress ring
// with rounded caps, and crisp rounded-geometric digits centered inside.
func Icon(s State) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))

	var (
		ink       color.NRGBA
		discFill  color.NRGBA
		discRim   color.NRGBA
		trackCol  color.NRGBA
		offRing   color.NRGBA
		offGlyph  color.NRGBA
	)
	if s.Dark {
		ink = color.NRGBA{R: 0xFA, G: 0xFA, B: 0xFC, A: 255}
		discFill = color.NRGBA{R: 0x12, G: 0x14, B: 0x1A, A: 204}
		discRim = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 30}
		trackCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 48}
		offRing = color.NRGBA{R: 0x94, G: 0x9A, B: 0xA8, A: 170}
		offGlyph = color.NRGBA{R: 0xA1, G: 0xA7, B: 0xB5, A: 220}
	} else {
		ink = color.NRGBA{R: 0x11, G: 0x14, B: 0x1C, A: 255}
		discFill = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 224}
		discRim = color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 28}
		trackCol = color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 38}
		offRing = color.NRGBA{R: 0x64, G: 0x74, B: 0x8B, A: 160}
		offGlyph = color.NRGBA{R: 0x64, G: 0x74, B: 0x8B, A: 220}
	}

	ringColor := s.Color
	if ringColor.A == 0 {
		ringColor = ink
	}

	cx, cy := float64(Size)/2, float64(Size)/2
	// Outer glass-like dial disc sits cleanly inside the 64×64 frame with 1px
	// breathing room so anti-aliasing never clips against the icon border.
	discR := float64(Size)/2 - 1.5
	ringW := float64(Size) * 0.112 // ~7.2px at 64px (crisp ~1.8px at 16px)
	ringR := discR - ringW/2 - 1.0

	// 1. Subtle dial backdrop + outer hairline rim.
	drawDiscSDF(img, cx, cy, discR, discFill)
	drawRingSDF(img, cx, cy, discR-0.6, 1.2, discRim)

	switch {
	case s.Waiting:
		drawRingSDF(img, cx, cy, ringR, ringW, trackCol)
		spacing := float64(Size) * 0.145
		dotR := float64(Size) * 0.046
		for i := -1; i <= 1; i++ {
			drawDiscSDF(img, cx+float64(i)*spacing, cy, dotR, ink)
		}
	case s.Offline || s.Level < 0:
		drawRingSDF(img, cx, cy, ringR, ringW, offRing)
		// Centered rounded dash so offline reads clearly instead of looking blank.
		dashHalf := float64(Size) * 0.135
		dashR := float64(Size) * 0.038
		drawCapsuleSDF(img, cx-dashHalf, cy, cx+dashHalf, cy, dashR, offGlyph)
	default:
		drawRingSDF(img, cx, cy, ringR, ringW, trackCol)
		level := math.Min(math.Max(s.Level, 0), 100)
		if level >= 99.5 {
			drawRingSDF(img, cx, cy, ringR, ringW, ringColor)
		} else if level > 0 {
			sweep := 360 * level / 100
			if sweep < 14 {
				sweep = 14
			}
			drawArcSDF(img, cx, cy, ringR, ringW, sweep, ringColor)
		}
		drawNumber(img, numberText(level), ink, Size)
	}
	return encode(img)
}

// numberText writes the level the way the icon shows it: whole percent.
func numberText(level float64) string {
	n := int(math.Round(level))
	if n <= 0 {
		return "0"
	}
	if n > 100 {
		n = 100
	}
	return itoa(n)
}

// drawDiscSDF paints an antialiased filled circle using exact signed distance.
func drawDiscSDF(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	if c.A == 0 {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x0 := maxInt(0, int(math.Floor(cx-r-1.5)))
	x1 := minInt(w-1, int(math.Ceil(cx+r+1.5)))
	y0 := maxInt(0, int(math.Floor(cy-r-1.5)))
	y1 := minInt(h-1, int(math.Ceil(cy+r+1.5)))
	baseA := float64(c.A) / 255
	for y := y0; y <= y1; y++ {
		dy := float64(y) + 0.5 - cy
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			d := math.Hypot(dx, dy) - r
			cov := clamp01(0.5 - d)
			if cov > 0 {
				blendAt(img, x, y, c, cov*baseA)
			}
		}
	}
}

// drawRingSDF paints a full 360-degree ring with exact analytic antialiasing
// and zero seam artifacts.
func drawRingSDF(img *image.NRGBA, cx, cy, radius, width float64, c color.NRGBA) {
	if c.A == 0 {
		return
	}
	halfW := width / 2
	outer := radius + halfW
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x0 := maxInt(0, int(math.Floor(cx-outer-1.5)))
	x1 := minInt(w-1, int(math.Ceil(cx+outer+1.5)))
	y0 := maxInt(0, int(math.Floor(cy-outer-1.5)))
	y1 := minInt(h-1, int(math.Ceil(cy+outer+1.5)))
	baseA := float64(c.A) / 255
	for y := y0; y <= y1; y++ {
		dy := float64(y) + 0.5 - cy
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			d := math.Abs(math.Hypot(dx, dy)-radius) - halfW
			cov := clamp01(0.5 - d)
			if cov > 0 {
				blendAt(img, x, y, c, cov*baseA)
			}
		}
	}
}

// drawArcSDF paints a clockwise arc starting at 12 o'clock spanning sweepDeg
// (0 < sweepDeg < 360) with rounded end caps and single-pass exact SDF AA.
func drawArcSDF(img *image.NRGBA, cx, cy, radius, width, sweepDeg float64, c color.NRGBA) {
	if c.A == 0 || sweepDeg <= 0 {
		return
	}
	halfW := width / 2
	outer := radius + halfW
	sweepRad := sweepDeg * math.Pi / 180
	// Start cap at 12 o'clock (0, -radius), end cap at (sin(sweep), -cos(sweep))*radius.
	sx, sy := 0.0, -radius
	ex, ey := radius*math.Sin(sweepRad), -radius*math.Cos(sweepRad)

	w, h := img.Rect.Dx(), img.Rect.Dy()
	x0 := maxInt(0, int(math.Floor(cx-outer-1.5)))
	x1 := minInt(w-1, int(math.Ceil(cx+outer+1.5)))
	y0 := maxInt(0, int(math.Floor(cy-outer-1.5)))
	y1 := minInt(h-1, int(math.Ceil(cy+outer+1.5)))
	baseA := float64(c.A) / 255

	for y := y0; y <= y1; y++ {
		dy := float64(y) + 0.5 - cy
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			// Angle clockwise from 12 o'clock in [0, 2*pi).
			ang := math.Atan2(dx, -dy)
			if ang < 0 {
				ang += 2 * math.Pi
			}
			var dist float64
			if ang <= sweepRad {
				dist = math.Abs(math.Hypot(dx, dy) - radius)
			} else {
				dStart := math.Hypot(dx-sx, dy-sy)
				dEnd := math.Hypot(dx-ex, dy-ey)
				dist = math.Min(dStart, dEnd)
			}
			cov := clamp01(0.5 - (dist - halfW))
			if cov > 0 {
				blendAt(img, x, y, c, cov*baseA)
			}
		}
	}
}

// drawCapsuleSDF paints a rounded line segment from (x1,y1) to (x2,y2) with
// stroke radius r using exact signed distance.
func drawCapsuleSDF(img *image.NRGBA, x1, y1, x2, y2, r float64, c color.NRGBA) {
	if c.A == 0 {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	minX := maxInt(0, int(math.Floor(math.Min(x1, x2)-r-1.5)))
	maxX := minInt(w-1, int(math.Ceil(math.Max(x1, x2)+r+1.5)))
	minY := maxInt(0, int(math.Floor(math.Min(y1, y2)-r-1.5)))
	maxY := minInt(h-1, int(math.Ceil(math.Max(y1, y2)+r+1.5)))
	baseA := float64(c.A) / 255
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			d := segDist(px, py, x1, y1, x2, y2) - r
			cov := clamp01(0.5 - d)
			if cov > 0 {
				blendAt(img, x, y, c, cov*baseA)
			}
		}
	}
}

// segDist returns the Euclidean distance from point (px,py) to segment (x1,y1)-(x2,y2).
func segDist(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

// blendAt paints c over the pixel at x, y with alpha, in straight alpha.
func blendAt(img *image.NRGBA, x, y int, c color.NRGBA, alpha float64) {
	if alpha <= 0 || x < 0 || y < 0 || x >= img.Rect.Dx() || y >= img.Rect.Dy() {
		return
	}
	i := img.PixOffset(x, y)
	dst := img.Pix[i : i+4 : i+4]
	sa := alpha
	da := float64(dst[3]) / 255
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return
	}
	src := [3]uint8{c.R, c.G, c.B}
	for k := 0; k < 3; k++ {
		out := (float64(src[k])*sa + float64(dst[k])*da*(1-sa)) / outA
		dst[k] = uint8(math.Round(out))
	}
	dst[3] = uint8(math.Round(outA * 255))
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [4]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func encode(img *image.NRGBA) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

// AppIcon draws the app icon: a rounded square in the panel's accent color
// with the ring the tray shows, so the two never disagree.
func AppIcon(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	accent := color.NRGBA{R: 0x0D, G: 0x94, B: 0x88, A: 255}
	fillRoundRect(img, float64(size), accent)

	white := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	soft := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x3D}
	cx, cy := float64(size)/2, float64(size)/2
	radius := float64(size) * 0.30
	const width = 0.072

	drawRingSDF(img, cx, cy, radius, float64(size)*width, soft)
	drawArcSDF(img, cx, cy, radius, float64(size)*width, 262, white)
	return img
}

// fillRoundRect fills a size×size square with rounded corners.
func fillRoundRect(img *image.NRGBA, size float64, c color.NRGBA) {
	radius := size * 0.22
	n := int(size)
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			fx := float64(px) + 0.5
			fy := float64(py) + 0.5
			dx := math.Max(math.Abs(fx-size/2)-(size/2-radius), 0)
			dy := math.Max(math.Abs(fy-size/2)-(size/2-radius), 0)
			cover := 0.5 - (math.Hypot(dx, dy) - radius)
			if cover <= 0 {
				continue
			}
			blendAt(img, px, py, c, math.Min(cover, 1))
		}
	}
}

var _ = mygo.App
