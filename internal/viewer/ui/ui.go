// Package ui draws the parts of Helm Viewer's window that are not the PC's picture: the bar at the top and the page shown
// while there is no picture yet. It draws into plain images with the console's font and colours, so it looks the same on
// every computer and can be tested without a window.
package ui

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

//go:embed Inter-Regular.otf
var interRegular []byte

//go:embed Inter-SemiBold.otf
var interSemiBold []byte

// Theme holds the colours, the same as the console's.
type Theme struct {
	Bg, Bar, Panel, Hover, Line, Text, Muted, Accent, Ink, Ok, Bad color.RGBA
	Dark                                                           bool
}

func hex(s string) color.RGBA {
	n, _ := strconv.ParseUint(s, 16, 32)
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
}

// NewTheme returns the console's dark or light colours with its accent. Empty accents mean brass.
func NewTheme(light bool, accent, ink string) Theme {
	t := Theme{Bg: hex("0b1b2b"), Bar: hex("0d2033"), Panel: hex("12263a"), Hover: hex("1a3350"), Line: hex("1f3650"), Text: hex("eaf0f6"),
		Muted: hex("8da2b8"), Accent: hex("e3b04b"), Ink: hex("1a1204"), Ok: hex("4cc38a"), Bad: hex("ff6b6b"), Dark: true}
	if light {
		t = Theme{Bg: hex("f3f6fa"), Bar: hex("ffffff"), Panel: hex("ffffff"), Hover: hex("e9eef4"), Line: hex("dbe3ec"), Text: hex("0b1b2b"),
			Muted: hex("66788b"), Accent: hex("8a6200"), Ink: hex("ffffff"), Ok: hex("1b8348"), Bad: hex("b93228")}
	}
	if accent != "" && ink != "" {
		t.Accent, t.Ink = hex(accent), hex(ink)
	}
	return t
}

// Christmas says whether the season is on, by the same calendar as the console.
func Christmas(t time.Time) bool {
	return t.Month() == time.December || (t.Month() == time.January && t.Day() <= 6)
}

// Button is a clickable place in a drawn image, in its pixels.
type Button struct {
	ID string
	R  image.Rectangle
}

// At returns the ID of the button at x, y, or "".
func At(bs []Button, x, y int) string {
	for _, b := range bs {
		if image.Pt(x, y).In(b.R) {
			return b.ID
		}
	}
	return ""
}

// BarHeight is the height of the bar in pixels at a scale (1 is 96 dpi).
func BarHeight(scale float64) int { return int(math.Round(44 * scale)) }

// Bar is what the bar at the top shows.
type Bar struct {
	Name     string // of the PC
	Live     bool
	Bad      bool   // the session has ended or failed
	Stats    string // the live numbers, or a short message
	Displays int
	Hover    string // the button under the mouse
	Full     bool
	Festive  bool
}

type canvas struct {
	*image.RGBA
	s float64
}

func newCanvas(w, h int, s float64, bg color.RGBA) canvas {
	c := canvas{image.NewRGBA(image.Rect(0, 0, w, h)), s}
	draw.Draw(c, c.Rect, image.NewUniform(bg), image.Point{}, draw.Src)
	return c
}

type faceKey struct {
	bold bool
	size float64
}

var (
	fonts [2]*opentype.Font
	faces = map[faceKey]font.Face{}
)

// face returns the console's font. size is in pixels. All drawing happens on the window's thread, so the cache has no lock.
func face(bold bool, size float64) font.Face {
	k := faceKey{bold, math.Round(size*4) / 4}
	if f := faces[k]; f != nil {
		return f
	}
	i, data := 0, interRegular
	if bold {
		i, data = 1, interSemiBold
	}
	if fonts[i] == nil {
		f, err := opentype.Parse(data)
		if err != nil {
			panic(err) // the font is part of the program
		}
		fonts[i] = f
	}
	f, err := opentype.NewFace(fonts[i], &opentype.FaceOptions{Size: k.size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err)
	}
	faces[k] = f
	return f
}

func (c canvas) width(s string, bold bool, size float64) float64 {
	return float64(font.MeasureString(face(bold, size*c.s), s)) / 64
}

// text draws s with its left edge at x (pixels) and vertically centred on y.
func (c canvas) text(s string, x, y float64, bold bool, size float64, col color.RGBA) {
	f := face(bold, size*c.s)
	base := y + size*c.s*0.36 // half of the height of Inter's capital letters
	d := font.Drawer{Dst: c, Src: image.NewUniform(col), Face: f, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(math.Round(base) * 64)}}
	d.DrawString(s)
}

// fit shortens s with an ellipsis until it is at most w pixels wide.
func (c canvas) fit(s string, w float64, bold bool, size float64) string {
	if c.width(s, bold, size) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 {
		r = r[:len(r)-1]
		if t := strings.TrimRight(string(r), " ·") + "…"; c.width(t, bold, size) <= w {
			return t
		}
	}
	return ""
}

// outline is a shape made of lines and curves, in pixels.
type outline struct {
	ops            []([6]float32)
	n              []int // how many of the six numbers an operation uses; 0 closes the shape, 2 with move starts one
	move           []bool
	x0, y0, x1, y1 float32
}

func (o *outline) add(move bool, v ...float32) {
	var a [6]float32
	copy(a[:], v)
	if len(o.ops) == 0 {
		o.x0, o.y0, o.x1, o.y1 = v[0], v[1], v[0], v[1]
	}
	for i := 0; i+1 < len(v); i += 2 {
		o.x0, o.x1 = min(o.x0, v[i]), max(o.x1, v[i])
		o.y0, o.y1 = min(o.y0, v[i+1]), max(o.y1, v[i+1])
	}
	o.ops, o.n, o.move = append(o.ops, a), append(o.n, len(v)), append(o.move, move)
}

func (o *outline) MoveTo(x, y float32)                 { o.add(true, x, y) }
func (o *outline) LineTo(x, y float32)                 { o.add(false, x, y) }
func (o *outline) CubeTo(ax, ay, bx, by, x, y float32) { o.add(false, ax, ay, bx, by, x, y) }
func (o *outline) ClosePath()                          { o.add(false) }

// path fills the outline that f draws. Only the part of the picture it covers is worked on.
func (c canvas) path(col color.RGBA, f func(z *outline)) {
	var o outline
	f(&o)
	at := image.Rect(int(math.Floor(float64(o.x0))), int(math.Floor(float64(o.y0))), int(math.Ceil(float64(o.x1)))+1, int(math.Ceil(float64(o.y1)))+1)
	dx, dy := float32(at.Min.X), float32(at.Min.Y)
	z := vector.NewRasterizer(at.Dx(), at.Dy())
	for i, v := range o.ops {
		switch {
		case o.n[i] == 0:
			z.ClosePath()
		case o.n[i] == 6:
			z.CubeTo(v[0]-dx, v[1]-dy, v[2]-dx, v[3]-dy, v[4]-dx, v[5]-dy)
		case o.move[i]:
			z.MoveTo(v[0]-dx, v[1]-dy)
		default:
			z.LineTo(v[0]-dx, v[1]-dy)
		}
	}
	z.Draw(c, at, image.NewUniform(col), image.Point{})
}

func roundRect(z *outline, x0, y0, x1, y1, r float64) {
	const k = 0.5523
	p := func(x, y float64) (float32, float32) { return float32(x), float32(y) }
	cube := func(ax, ay, bx, by, cx, cy float64) {
		z.CubeTo(float32(ax), float32(ay), float32(bx), float32(by), float32(cx), float32(cy))
	}
	z.MoveTo(p(x0+r, y0))
	z.LineTo(p(x1-r, y0))
	cube(x1-r+r*k, y0, x1, y0+r-r*k, x1, y0+r)
	z.LineTo(p(x1, y1-r))
	cube(x1, y1-r+r*k, x1-r+r*k, y1, x1-r, y1)
	z.LineTo(p(x0+r, y1))
	cube(x0+r-r*k, y1, x0, y1-r+r*k, x0, y1-r)
	z.LineTo(p(x0, y0+r))
	cube(x0, y0+r-r*k, x0+r-r*k, y0, x0+r, y0)
	z.ClosePath()
}

func (c canvas) box(x0, y0, x1, y1, r float64, col color.RGBA) {
	c.path(col, func(z *outline) { roundRect(z, x0, y0, x1, y1, r) })
}

func (c canvas) dot(x, y, r float64, col color.RGBA) { c.box(x-r, y-r, x+r, y+r, r, col) }

func alpha(col color.RGBA, a float64) color.RGBA {
	m := func(v uint8) uint8 { return uint8(math.Round(float64(v) * a)) }
	return color.RGBA{m(col.R), m(col.G), m(col.B), m(255)}
}

// quad fills a polygon.
func (c canvas) poly(col color.RGBA, pts ...[2]float64) {
	c.path(col, func(z *outline) {
		for i, p := range pts {
			if i == 0 {
				z.MoveTo(float32(p[0]), float32(p[1]))
			} else {
				z.LineTo(float32(p[0]), float32(p[1]))
			}
		}
		z.ClosePath()
	})
}

// logo draws the Helm Cloud mark, a hub with eight PCs around it, size pixels wide. lit goes round the PCs while it waits;
// negative lights them all.
func (c canvas) logo(cx, cy, size float64, col color.RGBA, lit float64, festive bool) {
	k := size / 70
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		sin, cos := math.Sincos(a)
		at := func(x, y float64) [2]float64 { return [2]float64{cx + (x*cos-y*sin)*k, cy + (x*sin+y*cos)*k} }
		c.poly(alpha(col, .55), at(10, -1), at(22, -1), at(22, 1), at(10, 1))
		on := 1.0
		if lit >= 0 {
			d := math.Mod(lit-float64(i)/8+1, 1) // how long ago the light passed
			on = .25 + .75*math.Pow(1-d, 2)
		}
		c.path(alpha(col, on), func(z *outline) {
			const r, kk = 2.2, 0.5523
			mv := func(x, y float64) { p := at(x, y); z.MoveTo(float32(p[0]), float32(p[1])) }
			ln := func(x, y float64) { p := at(x, y); z.LineTo(float32(p[0]), float32(p[1])) }
			cu := func(ax, ay, bx, by, x, y float64) {
				a, b, e := at(ax, ay), at(bx, by), at(x, y)
				z.CubeTo(float32(a[0]), float32(a[1]), float32(b[0]), float32(b[1]), float32(e[0]), float32(e[1]))
			}
			const x0, y0, x1, y1 = 24.5, -4.0, 32.5, 4.0
			mv(x0+r, y0)
			ln(x1-r, y0)
			cu(x1-r+r*kk, y0, x1, y0+r-r*kk, x1, y0+r)
			ln(x1, y1-r)
			cu(x1, y1-r+r*kk, x1-r+r*kk, y1, x1-r, y1)
			ln(x0+r, y1)
			cu(x0+r-r*kk, y1, x0, y1-r+r*kk, x0, y1-r)
			ln(x0, y0+r)
			cu(x0, y0+r-r*kk, x0+r-r*kk, y0, x0+r, y0)
			z.ClosePath()
		})
	}
	c.dot(cx, cy, 6.5*k, col)
	if festive { // the hat from the console
		sin, cos := math.Sincos(14 * math.Pi / 180)
		at := func(x, y float64) (float32, float32) {
			return float32(cx + (x*cos-y*sin+3)*k), float32(cy + (x*sin+y*cos-20)*k)
		}
		c.path(hex("d8323c"), func(z *outline) {
			cu := func(ax, ay, bx, by, x, y float64) {
				a0, a1 := at(ax, ay)
				b0, b1 := at(bx, by)
				e0, e1 := at(x, y)
				z.CubeTo(a0, a1, b0, b1, e0, e1)
			}
			z.MoveTo(at(-17, 0))
			cu(-15, -15, -4, -23, 9, -19)
			cu(17, -17, 21, -10, 23, -3)
			cu(18, -8, 15, -8, 14, 0)
			z.ClosePath()
		})
		c.path(hex("ffffff"), func(z *outline) {
			z.MoveTo(at(-19, -3))
			z.LineTo(at(16, -3))
			z.LineTo(at(17, 1.5))
			z.LineTo(at(16, 6))
			z.LineTo(at(-19, 6))
			z.LineTo(at(-20, 1.5))
			z.ClosePath()
		})
		x, y := at(23, -1)
		c.dot(float64(x), float64(y), 5*k, hex("ffffff"))
	}
}

// DrawBar draws the bar at the top and returns where its buttons are.
func DrawBar(w int, scale float64, t Theme, b Bar) (*image.RGBA, []Button) {
	h := BarHeight(scale)
	c := newCanvas(max(w, 1), h, scale, t.Bar)
	mid := float64(h) / 2
	line := image.Rect(0, h-max(1, int(scale)), w, h)
	draw.Draw(c, line, image.NewUniform(t.Line), image.Point{}, draw.Src)

	type item struct {
		id, label string
		menu      bool
	}
	items := []item{{"cad", "Ctrl+Alt+Del", false}, {"clip", "Clipboard", true}}
	if b.Displays > 1 {
		items = append(items, item{"display", "Display", true})
	}
	items = append(items, item{"view", "View", true})
	if b.Full {
		items = append(items, item{"full", "Leave full screen", false})
	} else {
		items = append(items, item{"full", "Full screen", false})
	}
	const size, pad, gap = 12.5, 11, 4
	arrow := 13 * scale
	width := func(it item) float64 {
		n := c.width(it.label, true, size) + 2*pad*scale
		if it.menu {
			n += arrow
		}
		return n
	}
	need := func() (n float64) {
		for _, it := range items {
			n += width(it) + gap*scale
		}
		return
	}
	for len(items) > 2 && need() > float64(w)-170*scale { // a narrow window keeps the last ones
		items = items[1:]
	}
	x := float64(w) - need() - 6*scale
	left := x
	var out []Button
	for _, it := range items {
		n := width(it)
		y0, y1 := 8*scale, float64(h)-9*scale
		col := t.Muted
		if b.Hover == it.id {
			c.box(x, y0, x+n, y1, 7*scale, t.Hover)
			col = t.Text
		}
		if !b.Live && it.id != "full" && it.id != "view" {
			col = alphaOver(t.Muted, t.Bar, .45)
		}
		c.text(it.label, x+pad*scale, mid-.5*scale, true, size, col)
		if it.menu {
			ax, ay := x+n-pad*scale-3*scale, mid-1.5*scale
			d, s := 3.2*scale, .8*scale
			c.poly(col, [2]float64{ax - d - s, ay}, [2]float64{ax - d, ay - s}, [2]float64{ax, ay + d - s}, [2]float64{ax + d, ay - s}, [2]float64{ax + d + s, ay}, [2]float64{ax, ay + d + s})
		}
		out = append(out, Button{it.id, image.Rect(int(x), 0, int(x+n), h)})
		x += n + gap*scale
	}

	c.logo(23*scale, mid, 25*scale, t.Accent, -1, b.Festive)
	tx := 44 * scale
	name := c.fit(b.Name, left-tx-12*scale, true, 14)
	c.text(name, tx, mid-.5*scale, true, 14, t.Text)
	tx += c.width(name, true, 14) + 16*scale
	dot := t.Muted
	if b.Bad {
		dot = t.Bad
	} else if b.Live {
		dot = t.Ok
	}
	if tx+8*scale < left {
		c.dot(tx, mid, 3.5*scale, dot)
	}
	tx += 10 * scale
	if room := left - tx - 14*scale; room > 40*scale {
		c.text(c.fit(b.Stats, room, false, 12.5), tx, mid-.5*scale, false, 12.5, t.Muted)
	}
	return c.RGBA, out
}

func alphaOver(a, b color.RGBA, k float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*k + float64(y)*(1-k))) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}

// Page is what the window shows while there is no picture.
type Page struct {
	Title, Text string
	Bad         bool
	Spin        float64 // 0 to 1, goes round while it waits; negative stands still
	Button      string  // label, empty for none
	Note        string  // small, under the button
	Hover       bool
	Festive     bool
}

// PageSize is the size of a page in pixels. The rest of the window is Theme.Bg.
func PageSize(scale float64) (w, h int) { return int(560 * scale), int(340 * scale) }

// wrap breaks s into lines of at most w pixels, and keeps its own line breaks.
func (c canvas) wrap(s string, w float64, bold bool, size float64) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			if t := strings.TrimSpace(line + " " + word); line != "" && c.width(t, bold, size) > w {
				out = append(out, line)
				line = word
			} else {
				line = t
			}
		}
		out = append(out, line)
	}
	return out
}

// DrawPage draws the page and returns where its button is, with the ID "go".
func DrawPage(scale float64, t Theme, p Page) (*image.RGBA, []Button) {
	w, h := PageSize(scale)
	c := newCanvas(w, h, scale, t.Bg)
	cx, y := float64(w)/2, 52*scale
	col := t.Accent
	if p.Bad {
		col = t.Muted
	}
	c.logo(cx, y, 74*scale, col, p.Spin, p.Festive)
	y += 72 * scale
	centre := func(s string, bold bool, size, lead float64, col color.RGBA, room float64) {
		for _, ln := range c.wrap(s, room, bold, size) {
			c.text(ln, cx-c.width(ln, bold, size)/2, y, bold, size, col)
			y += lead * scale
		}
	}
	centre(c.fit(p.Title, float64(w)-20*scale, true, 24), true, 24, 34, t.Text, float64(w))
	tc := t.Muted
	if p.Bad {
		tc = t.Bad
	}
	centre(p.Text, false, 14.5, 22, tc, 440*scale)
	var out []Button
	if p.Button != "" {
		n := c.width(p.Button, true, 14.5) + 44*scale
		y += 6 * scale
		r := [4]float64{cx - n/2, y, cx + n/2, y + 40*scale}
		bg := t.Accent
		if p.Hover {
			bg = alphaOver(t.Accent, t.Text, .85)
		}
		c.box(r[0], r[1], r[2], r[3], 20*scale, bg)
		c.text(p.Button, r[0]+22*scale, y+20*scale, true, 14.5, t.Ink)
		out = []Button{{"go", image.Rect(int(r[0]), int(r[1]), int(r[2]), int(r[3]))}}
		y += 60 * scale
	}
	if p.Note != "" {
		centre(p.Note, false, 12.5, 18, t.Muted, 420*scale)
	}
	return c.RGBA, out
}

// BGRA turns the bytes of an opaque picture into the order Windows paints, in place.
func BGRA(m *image.RGBA) *image.RGBA {
	for i := 0; i+3 < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+2] = m.Pix[i+2], m.Pix[i]
	}
	return m
}
