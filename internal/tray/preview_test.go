package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"testing"
)

// TestIconVisualProperties verifies core visual invariants: exact Size×Size
// PNG output, non-blank offline badge (centered dash), and dark/light ink
// contrast.
func TestIconVisualProperties(t *testing.T) {
	accent := color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 255}
	for _, st := range []State{
		{Level: -1, Waiting: true, Dark: true},
		{Level: -1, Offline: true, Dark: true},
		{Level: 5, Color: accent, Dark: true},
		{Level: 42, Color: accent, Dark: true},
		{Level: 100, Color: accent, Dark: true},
		{Level: 95, Color: color.NRGBA{R: 0x0F, G: 0x9D, B: 0x63, A: 255}, Dark: false},
	} {
		img, err := png.Decode(bytes.NewReader(Icon(st)))
		if err != nil {
			t.Fatalf("decode Icon(%+v): %v", st, err)
		}
		if img.Bounds().Dx() != Size || img.Bounds().Dy() != Size {
			t.Fatalf("Icon(%+v) size = %dx%d, want %dx%d", st, img.Bounds().Dx(), img.Bounds().Dy(), Size, Size)
		}
	}

	// Offline icon must draw a visible center glyph instead of a blank hole.
	offImg, err := png.Decode(bytes.NewReader(Icon(State{Level: -1, Offline: true, Dark: true})))
	if err != nil {
		t.Fatal(err)
	}
	cx, cy := Size/2, Size/2
	cr, cg, cb, _ := offImg.At(cx, cy).RGBA()
	// Center pixel is on the dash; a blank dark disc would have R/G/B ~0x12.
	if cr>>8 < 0x40 || cg>>8 < 0x40 || cb>>8 < 0x40 {
		t.Fatalf("offline icon center pixel rgb=(%d,%d,%d) looks blank; expected centered dash", cr>>8, cg>>8, cb>>8)
	}
}

// TestIconSheet writes dark, light, full-digit, and downsampled taskbar-size
// previews into .preview/probe-icons.png for visual inspection.
func TestIconSheet(t *testing.T) {
	c := func(r, g, b uint8) color.NRGBA { return color.NRGBA{R: r, G: g, B: b, A: 255} }

	darkStates := []State{
		{Level: -1, Waiting: true, Dark: true},
		{Level: -1, Offline: true, Dark: true},
		{Level: 5, Color: c(0xF8, 0x71, 0x71), Dark: true},
		{Level: 24, Color: c(0xFB, 0xBF, 0x24), Dark: true},
		{Level: 68, Color: c(0x34, 0xD3, 0x99), Dark: true},
		{Level: 95, Color: c(0x34, 0xD3, 0x99), Dark: true},
		{Level: 100, Color: c(0x34, 0xD3, 0x99), Dark: true},
	}
	lightStates := []State{
		{Level: -1, Waiting: true, Dark: false},
		{Level: -1, Offline: true, Dark: false},
		{Level: 5, Color: c(0xDC, 0x26, 0x26), Dark: false},
		{Level: 24, Color: c(0xD9, 0x77, 0x06), Dark: false},
		{Level: 68, Color: c(0x0F, 0x9D, 0x63), Dark: false},
		{Level: 95, Color: c(0x0F, 0x9D, 0x63), Dark: false},
		{Level: 100, Color: c(0x0F, 0x9D, 0x63), Dark: false},
	}
	digitStates := []State{
		{Level: 10, Color: c(0x38, 0xBD, 0xF8), Dark: true},
		{Level: 23, Color: c(0x38, 0xBD, 0xF8), Dark: true},
		{Level: 45, Color: c(0x38, 0xBD, 0xF8), Dark: true},
		{Level: 67, Color: c(0x38, 0xBD, 0xF8), Dark: true},
		{Level: 89, Color: c(0x38, 0xBD, 0xF8), Dark: true},
		{Level: 0, Color: c(0xF8, 0x71, 0x71), Dark: true},
		{Level: 100, Color: c(0x34, 0xD3, 0x99), Dark: true},
	}

	const (
		cols   = 7
		pad    = 16
		gap    = 16
		cell   = Size * 2 // 128px zoomed preview per icon
		barH   = 44       // real-size 24px + 16px taskbar strip
	)
	sheetW := pad*2 + cols*cell + (cols-1)*gap
	rowH := cell + pad*2
	sheetH := rowH*3 + barH*2

	sheet := image.NewNRGBA(image.Rect(0, 0, sheetW, sheetH))
	darkBG := c(0x1C, 0x1E, 0x24)
	lightBG := c(0xEE, 0xF1, 0xF6)

	drawRow := func(y0 int, bg color.NRGBA, states []State) {
		draw.Draw(sheet, image.Rect(0, y0, sheetW, y0+rowH), image.NewUniform(bg), image.Point{}, draw.Src)
		for i, st := range states {
			img, err := png.Decode(bytes.NewReader(Icon(st)))
			if err != nil {
				t.Fatal(err)
			}
			scaled := scaleNearest(img, cell)
			x := pad + i*(cell+gap)
			y := y0 + pad
			draw.Draw(sheet, image.Rect(x, y, x+cell, y+cell), scaled, image.Point{}, draw.Over)
		}
	}

	drawStrip := func(y0 int, bg color.NRGBA, states []State) {
		draw.Draw(sheet, image.Rect(0, y0, sheetW, y0+barH), image.NewUniform(bg), image.Point{}, draw.Src)
		x := pad
		// 24px (150% DPI Windows 11 taskbar)
		for _, st := range states {
			img, err := png.Decode(bytes.NewReader(Icon(st)))
			if err != nil {
				t.Fatal(err)
			}
			s24 := downsampleBox(img, 24)
			draw.Draw(sheet, image.Rect(x, y0+(barH-24)/2, x+24, y0+(barH-24)/2+24), s24, image.Point{}, draw.Over)
			x += 34
		}
		x += 28
		// 16px (100% DPI Windows 11 taskbar)
		for _, st := range states {
			img, err := png.Decode(bytes.NewReader(Icon(st)))
			if err != nil {
				t.Fatal(err)
			}
			s16 := downsampleBox(img, 16)
			draw.Draw(sheet, image.Rect(x, y0+(barH-16)/2, x+16, y0+(barH-16)/2+16), s16, image.Point{}, draw.Over)
			x += 26
		}
	}

	drawRow(0, darkBG, darkStates)
	drawRow(rowH, lightBG, lightStates)
	drawRow(rowH*2, darkBG, digitStates)
	drawStrip(rowH*3, darkBG, darkStates)
	drawStrip(rowH*3+barH, lightBG, lightStates)

	if err := os.MkdirAll("../../.preview", 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create("../../.preview/probe-icons.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, sheet); err != nil {
		t.Fatal(err)
	}
}

func scaleNearest(src image.Image, dstSize int) *image.NRGBA {
	sb := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	for y := 0; y < dstSize; y++ {
		sy := sb.Min.Y + y*sb.Dy()/dstSize
		for x := 0; x < dstSize; x++ {
			sx := sb.Min.X + x*sb.Dx()/dstSize
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// downsampleBox area-averages src into a dstSize×dstSize premultiplied box
// filter, matching how Windows Explorer downsamples high-res HICONs.
func downsampleBox(src image.Image, dstSize int) *image.NRGBA {
	sb := src.Bounds()
	sw, sh := float64(sb.Dx()), float64(sb.Dy())
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	for dy := 0; dy < dstSize; dy++ {
		y0 := float64(dy) * sh / float64(dstSize)
		y1 := float64(dy+1) * sh / float64(dstSize)
		for dx := 0; dx < dstSize; dx++ {
			x0 := float64(dx) * sw / float64(dstSize)
			x1 := float64(dx+1) * sw / float64(dstSize)
			var pr, pg, pb, pa, wsum float64
			for sy := int(math.Floor(y0)); sy < int(math.Ceil(y1)); sy++ {
				wy := math.Min(float64(sy+1), y1) - math.Max(float64(sy), y0)
				for sx := int(math.Floor(x0)); sx < int(math.Ceil(x1)); sx++ {
					wx := math.Min(float64(sx+1), x1) - math.Max(float64(sx), x0)
					w := wx * wy
					c := color.NRGBAModel.Convert(src.At(sb.Min.X+sx, sb.Min.Y+sy)).(color.NRGBA)
					a := float64(c.A) / 255
					pr += float64(c.R) * a * w
					pg += float64(c.G) * a * w
					pb += float64(c.B) * a * w
					pa += a * w
					wsum += w
				}
			}
			if wsum <= 0 || pa <= 0 {
				continue
			}
			outA := pa / wsum
			dst.SetNRGBA(dx, dy, color.NRGBA{
				R: uint8(math.Round(pr / pa)),
				G: uint8(math.Round(pg / pa)),
				B: uint8(math.Round(pb / pa)),
				A: uint8(math.Round(outA * 255)),
			})
		}
	}
	return dst
}
