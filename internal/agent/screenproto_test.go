package agent

import "testing"

func TestAbsPointAcrossTwoMonitors(t *testing.T) {
	// two 1920x1080 monitors side by side; virtual desktop is 3840x1080 at 0,0
	left := MonRect{X: 0, Y: 0, W: 1920, H: 1080, Primary: true}
	right := MonRect{X: 1920, Y: 0, W: 1920, H: 1080}
	x, y := AbsPoint(left, 0, 0, 3840, 1080, 0, 0)
	if x != 0 || y != 0 {
		t.Errorf("left top-left: %d,%d", x, y)
	}
	x, _ = AbsPoint(right, 0, 0, 3840, 1080, 1, 0)
	if x != 65535 {
		t.Errorf("right edge of the right monitor must be 65535, got %d", x)
	}
	x, _ = AbsPoint(right, 0, 0, 3840, 1080, 0, 0)
	if x < 32700 || x > 32900 {
		t.Errorf("left edge of the right monitor should be near the middle, got %d", x)
	}
	// a monitor to the left of the primary has negative coordinates
	neg := MonRect{X: -1920, Y: 0, W: 1920, H: 1080}
	x, _ = AbsPoint(neg, -1920, 0, 3840, 1080, 0, 0)
	if x != 0 {
		t.Errorf("negative origin: %d", x)
	}
}

func TestChangedRectsAndCopy(t *testing.T) {
	const w, h, tile = 100, 70, 32
	prev := make([]byte, w*h*4)
	cur := make([]byte, w*h*4)
	if got := ChangedRects(nil, cur, w, h, tile); len(got) != 4*3 {
		t.Fatalf("nil prev must mark every tile changed, got %d", len(got))
	}
	if got := ChangedRects(prev, cur, w, h, tile); len(got) != 0 {
		t.Fatalf("identical frames changed %d tiles", len(got))
	}
	cur[(40*w+70)*4+1] = 9 // one pixel in the tile at column 2, row 1 (tiles are 32 wide)
	got := ChangedRects(prev, cur, w, h, tile)
	if len(got) != 1 || got[0] != (Rect{64, 32, 32, 32}) {
		t.Fatalf("expected one tile, got %+v", got)
	}
	CopyRect(prev, cur, w, got[0])
	if len(ChangedRects(prev, cur, w, h, tile)) != 0 {
		t.Fatal("after CopyRect the frames must match")
	}
	rgba := RectRGBA(cur, w, Rect{70, 40, 1, 1})
	if rgba[0] != 0 || rgba[1] != 9 || rgba[3] != 255 {
		t.Fatalf("BGRA to RGBA: %v", rgba)
	}
}
