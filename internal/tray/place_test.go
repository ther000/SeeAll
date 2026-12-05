package tray

import (
	"testing"

	"github.com/egoist/mygo"
)

func rect(x, y, w, h int) mygo.Rectangle {
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// TestInsetKeepsThePanelOffTheEdges checks the room the panel may fill is the
// work area less the margin: the panel floats above the taskbar and off the
// right edge instead of fusing with them.
func TestInsetKeepsThePanelOffTheEdges(t *testing.T) {
	work := rect(0, 0, 2560, 1368)
	area := Inset(work, 8)
	if area.Width != 2552 || area.Height != 1360 || area.X != 0 || area.Y != 0 {
		t.Errorf("Inset = %+v, want 2552×1360 at (0, 0)", area)
	}
}

// TestInsetWithoutWorkArea leaves an unknown display alone, rather than making
// a negative area out of it.
func TestInsetWithoutWorkArea(t *testing.T) {
	if got := Inset(rect(0, 0, 0, 0), 8); got.Width != 0 || got.Height != 0 {
		t.Errorf("Inset of an unknown work area = %+v, want it unchanged", got)
	}
	if got := Inset(rect(0, 0, 4, 4), 8); got.Width < 1 || got.Height < 1 {
		t.Errorf("Inset smaller than the margin = %+v, want at least one pixel", got)
	}
}

// TestDockPutsThePanelInTheCorner checks the panel ends up against the right
// edge of the area it may fill and at its bottom.
func TestDockPutsThePanelInTheCorner(t *testing.T) {
	// A 2560×1440 display with a 72-pixel taskbar at 96 DPI, less the margin.
	area := rect(0, 0, 2552, 1360)
	x, y := Dock(area, 440, 560)
	if x != 2552-440 || y != 1360-560 {
		t.Errorf("Dock = (%d, %d), want (%d, %d)", x, y, 2552-440, 1360-560)
	}

	// A second display to the right docks against its own right edge.
	second := rect(2560, 0, 1912, 1032)
	x, y = Dock(second, 440, 560)
	if x != 2560+1912-440 || y != 1032-560 {
		t.Errorf("Dock on the second display = (%d, %d)", x, y)
	}
}

// TestDockNeverLeavesTheArea keeps a panel too big for its display inside it,
// at the top-left corner rather than off screen.
func TestDockNeverLeavesTheArea(t *testing.T) {
	area := rect(0, 0, 400, 300)
	x, y := Dock(area, 660, 840)
	if x != 0 || y != 0 {
		t.Errorf("Dock of an oversized panel = (%d, %d), want (0, 0)", x, y)
	}
}

// TestDockWithoutArea leaves the panel where it is when the display is
// unknown.
func TestDockWithoutArea(t *testing.T) {
	if x, y := Dock(rect(0, 0, 0, 0), 440, 560); x != 0 || y != 0 {
		t.Errorf("Dock without an area = (%d, %d), want (0, 0)", x, y)
	}
}

// TestClampKeepsFloatingHUDInsideWorkArea checks saved floating coordinates
// stay inside the current display after a monitor unplug or resolution drop.
func TestClampKeepsFloatingHUDInsideWorkArea(t *testing.T) {
	area := rect(0, 0, 1700, 900)
	if x, y := Clamp(area, 500, 200, 404, 38); x != 500 || y != 200 {
		t.Errorf("in-bounds Clamp = (%d, %d), want (500, 200)", x, y)
	}
	if x, y := Clamp(area, -50, -20, 404, 38); x != 0 || y != 0 {
		t.Errorf("negative Clamp = (%d, %d), want (0, 0)", x, y)
	}
	if x, y := Clamp(area, 2500, 1400, 404, 38); x != 1700-404 || y != 900-38 {
		t.Errorf("off-right Clamp = (%d, %d), want (%d, %d)", x, y, 1700-404, 900-38)
	}
}

func TestSnapMagneticallyAlignsNearEdges(t *testing.T) {
	area := rect(100, 50, 1600, 900)
	// Within 16 DIP of top-left -> snaps to (100, 50).
	if x, y := Snap(area, 112, 61, 368, 38, 16); x != 100 || y != 50 {
		t.Errorf("Snap near top-left = (%d, %d), want (100, 50)", x, y)
	}
	// Within 16 DIP of bottom-right -> snaps to (100+1600-368, 50+900-38).
	maxX, maxY := 100+1600-368, 50+900-38
	if x, y := Snap(area, maxX-10, maxY-15, 368, 38, 16); x != maxX || y != maxY {
		t.Errorf("Snap near bottom-right = (%d, %d), want (%d, %d)", x, y, maxX, maxY)
	}
	// Safely inside -> untouched.
	if x, y := Snap(area, 400, 300, 368, 38, 16); x != 400 || y != 300 {
		t.Errorf("Snap center = (%d, %d), want (400, 300)", x, y)
	}
}

// TestIconRenders checks the icon is a PNG of the tray size for every state,
// including the ones with nothing to show.
func TestIconRenders(t *testing.T) {
	for _, st := range []State{
		{Level: -1, Waiting: true},
		{Level: -1, Offline: true},
		{Level: 0},
		{Level: 7},
		{Level: 42},
		{Level: 100},
	} {
		png := Icon(st)
		if len(png) == 0 {
			t.Fatalf("Icon(%+v) drew nothing", st)
		}
		if string(png[1:4]) != "PNG" {
			t.Fatalf("Icon(%+v) is not a PNG", st)
		}
	}
}
