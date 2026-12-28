package agent

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strings"
	"time"
)

// The look of the chat window on Windows: colours, shapes and the arrangement of the conversation. Shapes are drawn here,
// pixel by pixel with smooth edges; the text is left to the system (chatwin_windows.go), which knows every script.
// Nothing here needs Windows, so it is tested on any machine.

type rgba struct{ R, G, B, A uint8 }

func hexRGB(n uint32) rgba { return rgba{uint8(n >> 16), uint8(n >> 8), uint8(n), 255} }

// chatTheme holds the console's colours.
type chatTheme struct {
	bg, bar, panel, line, text, muted, accent, ink, mine, hover, ok, bad rgba
	dark                                                                 bool
}

func newChatTheme(dark bool, accent string) chatTheme {
	t := chatTheme{bg: hexRGB(0xf3f6fa), bar: hexRGB(0xffffff), panel: hexRGB(0xffffff), line: hexRGB(0xdbe3ec), text: hexRGB(0x0b1b2b), muted: hexRGB(0x5b6d80),
		accent: hexRGB(0x8a6200), ink: hexRGB(0xffffff), mine: hexRGB(0xf5e8c8), hover: hexRGB(0xe9eef4), ok: hexRGB(0x1b8348), bad: hexRGB(0xb93228)}
	if dark {
		t = chatTheme{bg: hexRGB(0x0b1b2b), bar: hexRGB(0x0d2033), panel: hexRGB(0x12263a), line: hexRGB(0x1f3650), text: hexRGB(0xeaf0f6), muted: hexRGB(0x8da2b8),
			accent: hexRGB(0xe3b04b), ink: hexRGB(0x1a1204), mine: hexRGB(0x3a2f12), hover: hexRGB(0x1a3350), ok: hexRGB(0x4cc38a), bad: hexRGB(0xff7b7b), dark: true}
	}
	var n uint32
	if len(accent) == 7 && accent[0] == '#' {
		if _, err := fmt.Sscanf(accent[1:], "%06x", &n); err == nil { // the organisation's own colour
			t.accent = hexRGB(n)
			t.ink = hexRGB(0xffffff)
			if lum(t.accent) > 150 {
				t.ink = hexRGB(0x10181a)
			}
			t.mine = mix(t.panel, t.accent, 0.22)
		}
	}
	return t
}

func lum(c rgba) float64 { return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B) }

func mix(a, b rgba, t float64) rgba {
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return rgba{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}

// pixels is a picture in the layout Windows uses: blue, green, red, unused; top row first.
type pixels struct {
	b    []byte
	w, h int
}

func (p pixels) fill(r image.Rectangle, c rgba) {
	r = r.Intersect(image.Rect(0, 0, p.w, p.h))
	if r.Empty() {
		return
	}
	row := p.b[(r.Min.Y*p.w+r.Min.X)*4 : (r.Min.Y*p.w+r.Max.X)*4]
	for i := 0; i < len(row); i += 4 {
		row[i], row[i+1], row[i+2], row[i+3] = c.B, c.G, c.R, 255
	}
	for y := r.Min.Y + 1; y < r.Max.Y; y++ {
		copy(p.b[(y*p.w+r.Min.X)*4:], row)
	}
}

func (p pixels) blend(x, y int, c rgba, a float64) {
	if a <= 0 || x < 0 || y < 0 || x >= p.w || y >= p.h {
		return
	}
	a = math.Min(a, 1)
	q := p.b[(y*p.w+x)*4:]
	q[0] = uint8(float64(q[0]) + (float64(c.B)-float64(q[0]))*a + .5)
	q[1] = uint8(float64(q[1]) + (float64(c.G)-float64(q[1]))*a + .5)
	q[2] = uint8(float64(q[2]) + (float64(c.R)-float64(q[2]))*a + .5)
}

// corners are the radii at top left, top right, bottom right and bottom left.
type corners [4]float64

func allCorners(r float64) corners { return corners{r, r, r, r} }

// cover says how much of a pixel lies inside a rounded rectangle.
func (k corners) cover(r image.Rectangle, x, y int) float64 {
	px, py := float64(x)+.5, float64(y)+.5
	l, t, rr, b := float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)
	var i int
	var cx, cy float64
	switch left, top := px < (l+rr)/2, py < (t+b)/2; {
	case left && top:
		i, cx, cy = 0, l+k[0]-px, t+k[0]-py
	case top:
		i, cx, cy = 1, px-rr+k[1], t+k[1]-py
	case !left:
		i, cx, cy = 2, px-rr+k[2], py-b+k[2]
	default:
		i, cx, cy = 3, l+k[3]-px, py-b+k[3]
	}
	if cx <= 0 || cy <= 0 {
		return 1
	}
	return math.Max(0, math.Min(1, k[i]-math.Hypot(cx, cy)+.5))
}

func (p pixels) round(r image.Rectangle, k corners, c rgba) {
	m := int(math.Ceil(math.Max(math.Max(k[0], k[1]), math.Max(k[2], k[3]))))
	for y := max(r.Min.Y, 0); y < min(r.Max.Y, p.h); y++ {
		if y >= r.Min.Y+m && y < r.Max.Y-m {
			p.fill(image.Rect(r.Min.X, y, r.Max.X, y+1), c)
			continue
		}
		for x := r.Min.X; x < r.Max.X; x++ {
			if x == r.Min.X+m && r.Max.X-m > x {
				p.fill(image.Rect(x, y, r.Max.X-m, y+1), c)
				x = r.Max.X - m
			}
			p.blend(x, y, c, k.cover(r, x, y))
		}
	}
}

// box is a rounded rectangle with a thin border.
func (p pixels) box(r image.Rectangle, rad float64, c, line rgba, bw int) {
	p.round(r, allCorners(rad), line)
	p.round(r.Inset(bw), allCorners(math.Max(0, rad-float64(bw))), c)
}

func (p pixels) disc(cx, cy, r float64, c rgba) {
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			p.blend(x, y, c, r-math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy)+.5)
		}
	}
}

// stroke draws connected lines with round ends. The points are in units of a 24 by 24 picture placed in r.
func (p pixels) stroke(r image.Rectangle, width float64, c rgba, pts ...float64) {
	s := float64(r.Dx()) / 24
	hw := width * s / 2
	n := len(pts)/2 - 1
	for y := r.Min.Y - 1; y <= r.Max.Y; y++ {
		for x := r.Min.X - 1; x <= r.Max.X; x++ {
			px, py, d := float64(x)+.5-float64(r.Min.X), float64(y)+.5-float64(r.Min.Y), math.Inf(1)
			for i := 0; i < n; i++ {
				ax, ay, bx, by := pts[2*i]*s, pts[2*i+1]*s, pts[2*i+2]*s, pts[2*i+3]*s
				vx, vy := bx-ax, by-ay
				t := 0.0
				if l := vx*vx + vy*vy; l > 0 {
					t = math.Max(0, math.Min(1, ((px-ax)*vx+(py-ay)*vy)/l))
				}
				d = math.Min(d, math.Hypot(px-ax-t*vx, py-ay-t*vy))
			}
			p.blend(x, y, c, hw-d+.5)
		}
	}
}

func arc(cx, cy, r, from, to float64) []float64 {
	var out []float64
	const n = 14
	for i := 0; i <= n; i++ {
		a := (from + (to-from)*float64(i)/n) * math.Pi / 180
		out = append(out, cx+r*math.Cos(a), cy+r*math.Sin(a))
	}
	return out
}

// icon draws one of the window's small pictures.
func (p pixels) icon(name string, r image.Rectangle, c rgba) {
	switch name {
	case "clip":
		pts := []float64{20, 11.2, 12, 19.2}
		pts = append(pts, arc(8.6, 15.8, 4.8, 45, 225)...)
		pts = append(pts, 13.4, 4.2)
		pts = append(pts, arc(15.6, 6.4, 3.1, 225, 405)...)
		pts = append(pts, 10.1, 16.3)
		pts = append(pts, arc(9.1, 15.3, 1.4, 45, 225)...)
		pts = append(pts, 15.2, 7.2)
		p.stroke(r, 1.7, c, pts...)
	case "camera":
		p.stroke(r, 1.7, c, 4.5, 7.5, 8, 7.5, 9.5, 5, 14.5, 5, 16, 7.5, 19.5, 7.5, 21, 9, 21, 17.5, 19.5, 19, 4.5, 19, 3, 17.5, 3, 9, 4.5, 7.5)
		p.stroke(r, 1.7, c, arc(12, 13, 3.4, 0, 360)...)
	case "send":
		p.stroke(r, 2.2, c, 12, 19, 12, 5.5)
		p.stroke(r, 2.2, c, 6, 11.2, 12, 5.2, 18, 11.2)
	case "close":
		p.stroke(r, 2, c, 7, 7, 17, 17)
		p.stroke(r, 2, c, 17, 7, 7, 17)
	case "save":
		p.stroke(r, 1.9, c, 12, 4, 12, 15)
		p.stroke(r, 1.9, c, 7, 10.5, 12, 15.5, 17, 10.5)
		p.stroke(r, 1.9, c, 5, 20, 19, 20)
	case "file":
		p.stroke(r, 1.7, c, 14, 3, 6.5, 3, 5, 4.5, 5, 19.5, 6.5, 21, 17.5, 21, 19, 19.5, 19, 8, 14, 3)
		p.stroke(r, 1.7, c, 14, 3, 14, 8, 19, 8)
	case "helm": // the mark of Helm Cloud: a hub with eight computers
		s := float64(r.Dx()) / 24
		p.disc(float64(r.Min.X)+12*s, float64(r.Min.Y)+12*s, 2.3*s, c)
		for i := 0; i < 8; i++ {
			sin, cos := math.Sincos(float64(i) * math.Pi / 4)
			p.stroke(r, .9, mix(c, rgba{128, 128, 128, 255}, .35), 12+3.6*cos, 12+3.6*sin, 12+7*cos, 12+7*sin)
			x, y, h, w := 12+9.6*cos, 12+9.6*sin, .55, 1.4
			if i == 5 {
				h, w = .85, .8 // one of them is hollow
			}
			var pts []float64
			for k := 0; k <= 4; k++ {
				sn, cs := math.Sincos(float64(i)*math.Pi/4 + float64(k)*math.Pi/2 + math.Pi/4)
				pts = append(pts, x+h*math.Sqrt2*cs, y+h*math.Sqrt2*sn)
			}
			p.stroke(r, w, c, pts...)
		}
	}
}

// picture places an image of the size of r, with rounded corners.
func (p pixels) picture(im *image.RGBA, r image.Rectangle, k corners) {
	for y := max(0, r.Min.Y); y < min(r.Max.Y, p.h); y++ {
		for x := max(0, r.Min.X); x < min(r.Max.X, p.w); x++ {
			i := im.PixOffset(im.Rect.Min.X+x-r.Min.X, im.Rect.Min.Y+y-r.Min.Y)
			if !(image.Pt(im.Rect.Min.X+x-r.Min.X, im.Rect.Min.Y+y-r.Min.Y).In(im.Rect)) {
				continue
			}
			q := im.Pix[i : i+4]
			a := float64(q[3]) / 255
			if a == 0 {
				continue
			}
			c := rgba{uint8(math.Min(255, float64(q[0])/a)), uint8(math.Min(255, float64(q[1])/a)), uint8(math.Min(255, float64(q[2])/a)), 255} // premultiplied
			p.blend(x, y, c, a*k.cover(r, x, y))
		}
	}
}

// fit returns the size of a w by h picture made small enough for maxW by maxH.
func fit(w, h, maxW, maxH int) (int, int) {
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	f := math.Min(1, math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h)))
	return max(1, int(float64(w)*f)), max(1, int(float64(h)*f))
}

// shrink makes a smaller copy by averaging, so that text in a screenshot stays readable.
func shrink(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	rgbaSrc, _ := src.(*image.RGBA)
	for y := 0; y < h; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		y1 = max(y1, y0+1)
		for x := 0; x < w; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			x1 = max(x1, x0+1)
			// at most 6 by 6 samples per point: enough for a preview, and quick for a very large picture
			sx, sy := max(1, (x1-x0)/6), max(1, (y1-y0)/6)
			var r, g, bl, a, n uint64
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					if rgbaSrc != nil {
						q := rgbaSrc.Pix[rgbaSrc.PixOffset(xx, yy):]
						r, g, bl, a = r+uint64(q[0]), g+uint64(q[1]), bl+uint64(q[2]), a+uint64(q[3])
					} else {
						c0, c1, c2, c3 := src.At(xx, yy).RGBA()
						r, g, bl, a = r+uint64(c0>>8), g+uint64(c1>>8), bl+uint64(c2>>8), a+uint64(c3>>8)
					}
					n++
				}
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return out
}

// ---- the conversation ----

// Fonts the window asks the system for.
const (
	cfText = iota
	cfBold
	cfSmall
	cfTitle
	cfCount
)

type measureFunc func(s string, font, width int) (w, h int)

// chatItem is one thing in the conversation: a line with the day, or a message. Positions count from the top of the
// conversation, in pixels.
type chatItem struct {
	day    string
	note   string // about the encryption, on top
	typing string // who is writing, at the end
	msg    chatLine
	bubble image.Rectangle
	text   image.Rectangle
	pic    image.Rectangle // where the picture goes
	file   image.Rectangle // where the card of a file goes
	meta   string          // time and state, below the last bubble of a group
	metaR  image.Rectangle
	mine   bool
}

func chatDay(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	d := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 12, 0, 0, 0, time.Local) }
	switch int(math.Round(d(now).Sub(d(t)).Hours() / 24)) {
	case 0:
		return "Today"
	case 1:
		return "Yesterday"
	}
	return t.Format("Monday, 2 January")
}

func chatMeta(m chatLine) string {
	s := m.At.Local().Format("15:04")
	switch {
	case m.From != "user":
		return "Support · " + s
	case m.Read:
		return s + " · Seen"
	case m.Wait:
		return s + " · Waiting"
	}
	return s + " · Sent"
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// showsPicture says whether the window can show the file of a message in place.
func showsPicture(m chatLine) bool {
	return m.File != nil && (m.File.Image == "png" || m.File.Image == "jpeg" || m.File.Image == "gif") && m.File.W > 0 && m.File.H > 0
}

// arrange lays the messages out for a window of the given width, between a note and who is typing, and returns the total height.
func arrange(note, typing string, msgs []chatLine, width int, s float64, now time.Time, measure measureFunc) ([]chatItem, int) {
	px := func(v float64) int { return int(math.Round(v * s)) }
	side, y := px(16), px(14)
	maxW := min((width-2*side)*82/100, px(520))
	var out []chatItem
	if note != "" {
		_, h := measure(note, cfSmall, width-4*side)
		out = append(out, chatItem{note: note, metaR: image.Rect(2*side, y, width-2*side, y+h)})
		y += h + px(12)
	}
	day := ""
	for i, m := range msgs {
		if d := chatDay(m.At, now); d != day {
			day = d
			_, h := measure(d, cfSmall, width)
			out = append(out, chatItem{day: d, metaR: image.Rect(0, y+px(4), width, y+px(4)+h)})
			y += h + px(16)
		}
		it := chatItem{msg: m, mine: m.From == "user"}
		padX, padY := px(12), px(8)
		w, h := 0, 0
		if showsPicture(m) {
			pw, ph := fit(m.File.W, m.File.H, min(maxW, px(280)), px(240))
			pw, ph = max(pw, px(64)), max(ph, px(40))
			it.pic = image.Rect(0, 0, pw, ph)
			w, h = pw, ph
		} else if m.File != nil {
			fw := min(maxW, px(260))
			it.file = image.Rect(0, 0, fw, px(58))
			w, h = fw, px(58)
		}
		if m.Text != "" {
			room := maxW - 2*padX
			if m.File != nil {
				room = max(w-2*padX, px(120))
			}
			tw, th := measure(m.Text, cfText, room)
			above := padY
			if m.File != nil && !showsPicture(m) {
				above = 0 // the card has room of its own
			}
			it.text = image.Rect(padX, h+above, padX+tw, h+above+th)
			w, h = max(w, tw+2*padX), h+above+th+padY
		}
		w = max(w, px(36))
		x := side
		if it.mine {
			x = width - side - w
		}
		at := image.Pt(x, y)
		it.bubble = image.Rect(0, 0, w, h).Add(at)
		it.text, it.pic, it.file = it.text.Add(at), it.pic.Add(at), it.file.Add(at)
		y += h
		// messages of one side within a few minutes belong together and share one time
		if i+1 < len(msgs) && msgs[i+1].From == m.From && msgs[i+1].At.Sub(m.At) < 5*time.Minute && chatDay(msgs[i+1].At, now) == day {
			y += px(3)
		} else {
			it.meta = chatMeta(m)
			_, mh := measure(it.meta, cfSmall, width)
			it.metaR = image.Rect(side+px(4), y+px(3), width-side-px(4), y+px(3)+mh)
			y += mh + px(14)
		}
		out = append(out, it)
	}
	if typing != "" {
		_, h := measure(typing, cfSmall, width)
		out = append(out, chatItem{typing: typing, metaR: image.Rect(side+px(4), y, width-side-px(4), y+h)})
		y += h + px(12)
	}
	return out, y
}

func fileTag(name string) string {
	e := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))
	if e == "" || len([]rune(e)) > 4 {
		return ""
	}
	return e
}

// pictureName is the name a picture is opened under. The ending always says picture, whatever the sender called it, so
// that opening it can never start a program.
func pictureName(name, kind string) string {
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if name == "" {
		name = "picture"
	}
	return name + "." + map[string]string{"png": "png", "jpeg": "jpg", "gif": "gif", "webp": "webp"}[kind]
}
