// Helm Viewer for Mac: the remote-screen client for administrators, the counterpart of the Windows Helm Viewer.
// The console opens it with a helm:// link; it can also be started from a terminal with the link as its argument.
package main

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"

	"helm/internal/viewer"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

var version = "dev"

type app struct {
	link viewer.Link
	sess *viewer.Session

	dirty atomic.Bool
	mu    sync.Mutex
	msg   string // what to tell the person while there is no picture, or when the session ended
	bad   bool
	live  bool
	again bool         // the connection broke off and is being set up again
	title atomic.Value // string

	img    *ebiten.Image
	iw, ih int
	rgba   []byte

	sw, sh         int // window size in pixels, set by Layout
	vx, vy, vw, vh float64
	lastX, lastY   float64
	held           [3]bool
	skipUp         map[ebiten.Key]bool
	keys           []ebiten.Key
	lastTitle      string
	clip           clipSync
}

func (a *app) setMsg(m string, bad bool) { a.mu.Lock(); a.msg, a.bad = m, bad; a.mu.Unlock() }

func (a *app) setAgain(on bool) { a.mu.Lock(); a.again = on; a.mu.Unlock() }

func (a *app) connect() {
	s, err := viewer.Dial(context.Background(), a.link.WSURL(), viewer.Events{
		Dirty:  func() { a.dirty.Store(true) },
		Clip:   func(t string, ok bool) { a.clip.fromPC(t, ok) },
		Status: func(m string, bad bool) { a.setMsg(m, bad) },
		Again:  func(m string) { a.setMsg(m, false); a.setAgain(true) },
		Back:   func() { a.setAgain(false) },
		Stats: func(st viewer.Stats) {
			a.title.Store(route(st.Route) + fmt.Sprintf("%.0f fps · %.0f KB/s · capture %.0f ms · encode %.0f ms · decode %.0f ms · link %d ms", st.FPS, st.KBps, st.Grab, st.Enc, st.Dec, st.Net))
		},
	})
	if err != nil {
		a.setMsg(err.Error(), true)
		return
	}
	a.mu.Lock()
	a.sess, a.live = s, true
	a.msg = "Connected. Waiting for the first picture…"
	a.mu.Unlock()
	s.Tune(60, 60, 1)
	stopClip := make(chan struct{})
	if !a.link.ViewOnly {
		go a.clip.run(s, stopClip)
	}
	err = s.Run()
	close(stopClip)
	a.mu.Lock()
	a.live = false
	if err != nil {
		a.msg, a.bad = "The session ended: "+err.Error(), true
	} else {
		a.msg, a.bad = "The session ended.", false
	}
	a.mu.Unlock()
}

func (a *app) session() *viewer.Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.live {
		return nil
	}
	return a.sess
}

func (a *app) Update() error {
	if t, _ := a.title.Load().(string); t != "" && t != a.lastTitle {
		a.lastTitle = t
		ebiten.SetWindowTitle(a.link.Name + " — " + t)
	}
	s := a.session()
	if a.dirty.Swap(false) && s != nil {
		s.WithPixels(func(pix []byte, w, h int) {
			if a.img == nil || w != a.iw || h != a.ih || len(a.rgba) != len(pix) {
				a.img, a.iw, a.ih = ebiten.NewImage(w, h), w, h
				a.rgba = make([]byte, len(pix))
			}
			for i := 0; i+3 < len(pix); i += 4 { // the viewer keeps BGRA; the window wants RGBA
				a.rgba[i], a.rgba[i+1], a.rgba[i+2], a.rgba[i+3] = pix[i+2], pix[i+1], pix[i], 255
			}
			a.img.WritePixels(a.rgba)
		})
	}
	a.mu.Lock()
	again := a.again
	a.mu.Unlock()
	if s == nil || again || a.link.ViewOnly || a.iw == 0 {
		return nil
	}
	scale := ebiten.Monitor().DeviceScaleFactor()
	cx, cy := ebiten.CursorPosition()
	fx, fy := (float64(cx)*scale-a.vx)/a.vw, (float64(cy)*scale-a.vy)/a.vh
	in := fx >= 0 && fx <= 1 && fy >= 0 && fy <= 1
	if in && (fx != a.lastX || fy != a.lastY) {
		s.Move(fx, fy)
		a.lastX, a.lastY = fx, fy
	}
	for i, b := range []ebiten.MouseButton{ebiten.MouseButtonLeft, ebiten.MouseButtonMiddle, ebiten.MouseButtonRight} {
		if in && inpututil.IsMouseButtonJustPressed(b) {
			a.held[i] = true
			s.Button(i, true, fx, fy)
		}
		if a.held[i] && inpututil.IsMouseButtonJustReleased(b) {
			a.held[i] = false
			s.Button(i, false, fx, fy)
		}
	}
	if wx, wy := ebiten.Wheel(); in && (wx != 0 || wy != 0) {
		s.Wheel(wx*100, -wy*100)
	}
	ctrl := ebiten.IsKeyPressed(ebiten.KeyMetaLeft) || ebiten.IsKeyPressed(ebiten.KeyMetaRight) || ebiten.IsKeyPressed(ebiten.KeyControlLeft) || ebiten.IsKeyPressed(ebiten.KeyControlRight)
	alt := ebiten.IsKeyPressed(ebiten.KeyAltLeft) || ebiten.IsKeyPressed(ebiten.KeyAltRight)
	a.keys = inpututil.AppendJustPressedKeys(a.keys[:0])
	for _, k := range a.keys {
		if k == ebiten.KeyBackspace && ctrl && alt { // Ctrl+Option+Delete sends Ctrl+Alt+Del
			if a.skipUp == nil {
				a.skipUp = map[ebiten.Key]bool{}
			}
			a.skipUp[k] = true
			s.CtrlAltDel()
			continue
		}
		if sk, ok := scanFor[k]; ok {
			s.Key(sk.scan, sk.ext, false)
		}
	}
	a.keys = inpututil.AppendJustReleasedKeys(a.keys[:0])
	for _, k := range a.keys {
		if a.skipUp[k] {
			delete(a.skipUp, k)
			continue
		}
		if sk, ok := scanFor[k]; ok {
			s.Key(sk.scan, sk.ext, true)
		}
	}
	return nil
}

func (a *app) Draw(screen *ebiten.Image) {
	screen.Fill(color.RGBA{16, 18, 22, 255})
	if a.img != nil {
		k := min(float64(a.sw)/float64(a.iw), float64(a.sh)/float64(a.ih))
		a.vw, a.vh = float64(a.iw)*k, float64(a.ih)*k
		a.vx, a.vy = (float64(a.sw)-a.vw)/2, (float64(a.sh)-a.vh)/2
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Scale(k, k)
		op.GeoM.Translate(a.vx, a.vy)
		screen.DrawImage(a.img, op)
	}
	a.mu.Lock()
	msg, live := a.msg, a.live && !a.again
	a.mu.Unlock()
	if msg != "" && (a.img == nil || !live) {
		if a.img != nil { // over the last picture
			vector.DrawFilledRect(screen, 8, 8, float32(len(msg)*6+16), 32, color.RGBA{16, 18, 22, 235}, false)
		}
		ebitenutil.DebugPrintAt(screen, msg, 16, 16)
	}
}

func (a *app) Layout(w, h int) (int, int) {
	scale := ebiten.Monitor().DeviceScaleFactor()
	a.sw, a.sh = int(float64(w)*scale), int(float64(h)*scale)
	return a.sw, a.sh
}

func clipboardLink() string {
	out, err := exec.Command("pbpaste").Output()
	if err != nil {
		return ""
	}
	if t := strings.TrimSpace(string(out)); strings.HasPrefix(t, "helm://") {
		return t
	}
	return ""
}

func main() {
	raw := ""
	for _, x := range os.Args[1:] {
		if strings.HasPrefix(x, "helm://") {
			raw = x
		}
	}
	if raw == "" {
		raw = clipboardLink()
	}
	a := &app{}
	ebiten.SetWindowSize(1280, 720)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetWindowTitle("Helm Viewer")
	ebiten.SetRunnableOnUnfocused(true)
	if raw == "" {
		a.setMsg("Helm Viewer "+version+"\n\nOpen a PC's remote screen from the Helm console and choose Helm Viewer,\nor copy its helm:// link and start this app again.", false)
	} else if l, err := viewer.ParseLink(raw); err != nil {
		a.setMsg("This link cannot be opened: "+err.Error(), true)
	} else {
		a.link = l
		a.setMsg("Connecting to "+l.Name+"…", false)
		if l.Name != "" {
			ebiten.SetWindowTitle(l.Name + " — Helm Viewer")
		}
		go a.connect()
	}
	err := ebiten.RunGame(a)
	if s := a.session(); s != nil {
		s.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// route names the way the picture takes, for the title bar.
func route(way string) string {
	if way != "" {
		return way + " · "
	}
	return ""
}
