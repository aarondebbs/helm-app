package ui

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBarButtonsFit(t *testing.T) {
	th := NewTheme(false, "", "")
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		for _, w := range []int{1, 200, 420, 700, 1280, 2560} {
			w := int(float64(w) * scale)
			img, bs := DrawBar(w, scale, th, Bar{Name: "Dana's Mac mini in the back office upstairs", Live: true, Stats: "30 fps · direct · 12 ms", Displays: 2, Hover: "view"})
			if img.Rect.Dx() != w || img.Rect.Dy() != BarHeight(scale) {
				t.Fatalf("size %v", img.Rect)
			}
			last := -1 << 30
			for _, b := range bs {
				if b.R.Min.X < last || (w > 400 && (b.R.Min.X < 0 || b.R.Max.X > w)) {
					t.Errorf("w=%d scale=%v: %+v", w, scale, b)
				}
				last = b.R.Max.X
			}
			if At(bs, bs[len(bs)-1].R.Min.X+2, 5) != "full" {
				t.Errorf("w=%d: full screen is not the last button", w)
			}
		}
	}
}

func TestPageButton(t *testing.T) {
	th := NewTheme(true, "2563c9", "ffffff")
	long := "The person at the PC declined or did not answer the request, and this explanation goes on for quite a while so that it needs several lines."
	img, bs := DrawPage(1.5, th, Page{Title: "Could not connect", Text: long, Button: "Connect now", Note: long})
	if len(bs) != 1 || !bs[0].R.In(img.Rect) {
		t.Fatalf("button %v in %v", bs, img.Rect)
	}
	if c := img.RGBAAt(bs[0].R.Min.X+24, bs[0].R.Min.Y+4); c != hex("2563c9") {
		t.Errorf("the button is not in the accent colour: %v", c)
	}
	if _, bs := DrawPage(1, th, Page{Title: "x"}); len(bs) != 0 {
		t.Error("a button without a label")
	}
}

func TestChristmas(t *testing.T) {
	for d, want := range map[string]bool{"2026-11-30": false, "2026-12-01": true, "2027-01-06": true, "2027-01-07": false} {
		if tm, _ := time.Parse("2006-01-02", d); Christmas(tm) != want {
			t.Errorf("%s: %v", d, !want)
		}
	}
}

// With UI_SHOTS set to a folder it writes pictures of the window, to look at.
func TestShots(t *testing.T) {
	dir := os.Getenv("UI_SHOTS")
	if dir == "" {
		t.Skip("UI_SHOTS is not set")
	}
	shot := func(name string, th Theme, b Bar, p Page) {
		w, h, s := 1280, 720, 1.0
		if strings.HasPrefix(name, "docs") { // for the website, sharp on high-resolution screens
			w, h, s = 2560, 1600, 2
		}
		if name == "docs-update" { // this window is half as large
			s = 4
		}
		m := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(m, m.Rect, image.NewUniform(th.Bg), image.Point{}, draw.Src)
		top := 0
		if b.Name != "" { // the window from the Start menu has no bar
			bar, _ := DrawBar(w, s, th, b)
			draw.Draw(m, bar.Rect, bar, image.Point{}, draw.Src)
			top = BarHeight(s)
		}
		pg, _ := DrawPage(s, th, p)
		at := image.Pt((w-pg.Rect.Dx())/2, top+(h-top-pg.Rect.Dy())/2)
		draw.Draw(m, pg.Rect.Add(at), pg, image.Point{}, draw.Src)
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, m)
	}
	ask := Page{Title: "Dana's Mac mini", Text: "Asking the person there to allow this…", Spin: .3, Button: "Connect now", Note: "Does not wait for an answer. The PC shows that you are connected, and the activity log keeps it.", Festive: true}
	shot("dark", NewTheme(false, "", ""), Bar{Name: "Dana's Mac mini", Stats: "Waiting", Festive: true}, ask)
	quiet := ask
	quiet.Festive = false
	shot("docs", NewTheme(false, "", ""), Bar{Name: "Dana's Mac mini", Stats: "Waiting"}, quiet)
	shot("docs-update", NewTheme(false, "", ""), Bar{}, Page{Title: "Helm Viewer", Text: "Version 2.1.17 is ready. You have 2.1.16.", Spin: -1, Button: "Update now", Note: "Helm Viewer closes for this. Open it again after a minute."})
	shot("light", NewTheme(true, "", ""), Bar{Name: "Reception", Stats: "28 fps · direct · 3.1 Mbit/s · 9 ms", Live: true, Displays: 2, Hover: "view"}, Page{Title: "Could not connect", Bad: true, Text: "The PC is offline or not approved.", Spin: -1})
}
