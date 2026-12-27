package agent

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"testing"
	"time"

	"helm/internal/proto"
)

// The Christmas icons load, and the status card paints its lights exactly when the calendar says so.
func TestFestiveTray(t *testing.T) {
	for i, b := range [][]byte{iconOK, iconWarn, iconOff, iconOKXmas, iconWarnXmas, iconOffXmas} {
		if loadIcon(b) == 0 {
			t.Errorf("icon %d does not load", i)
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	tray.mu.Lock()
	tray.st, tray.stale = TrayStatus{Config: proto.Config{AllowSupport: true, ShowTray: true}, State: "connected", Computer: "RECEPTION-01", Version: "2.1.0", Updated: time.Now()}, false
	tray.mu.Unlock()
	showFlyout()
	hw := flyout.hwnd
	if hw == 0 {
		t.Skip("this session cannot show windows")
	}
	defer fDestroy.Call(hw)
	user32t.NewProc("UpdateWindow").Call(hw)
	dc, _, _ := user32t.NewProc("GetDC").Call(hw)
	defer user32t.NewProc("ReleaseDC").Call(hw, dc)
	l := flyout.layout()
	w, h := int(flyout.sc(flWidth)), int(flyout.sc(l.height))
	img, pixel := image.NewRGBA(image.Rect(0, 0, w, h)), gdi32f.NewProc("GetPixel")
	lights := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c, _, _ := pixel.Call(dc, uintptr(x), uintptr(y))
			if c == 0xFFFFFFFF {
				t.Skip("the window cannot be read here")
			}
			p := color.RGBA{uint8(c), uint8(c >> 8), uint8(c >> 16), 255}
			img.SetRGBA(x, y, p)
			if y < int(flyout.sc(12)) && p == (color.RGBA{0xe5, 0x48, 0x4d, 255}) {
				lights++
			}
		}
	}
	if (lights > 0) != festive(time.Now()) {
		t.Errorf("%d pixels of the red lights on %s", lights, time.Now().Format("2 January"))
	}
	if f := os.Getenv("HELM_SHOT"); f != "" {
		out, err := os.Create(f)
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, img); err != nil {
			t.Fatal(err)
		}
	}
}
