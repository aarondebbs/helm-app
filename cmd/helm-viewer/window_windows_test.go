package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"helm/internal/agent"
	"helm/internal/ws"
)

var pFindWin = user32.NewProc("FindWindowW")

// shoot prints a picture of the screen into the log, to look at.
func shoot(t *testing.T, name string) {
	p := filepath.Join(t.TempDir(), name+".jpg")
	ps := `Add-Type -AssemblyName System.Windows.Forms,System.Drawing; $b=[Windows.Forms.Screen]::PrimaryScreen.Bounds; $i=New-Object Drawing.Bitmap $b.Width,$b.Height; [Drawing.Graphics]::FromImage($i).CopyFromScreen(0,0,0,0,$i.Size); $i.Save('` + p + `',[Drawing.Imaging.ImageFormat]::Jpeg)`
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).CombinedOutput(); err != nil {
		t.Logf("screenshot: %v %s", err, out)
		return
	}
	printShot(p, name)
}

func printShot(p, name string) {
	b, _ := os.ReadFile(p)
	s := base64.StdEncoding.EncodeToString(b)
	for n := 0; len(s) > 0; n++ {
		k := min(len(s), 4000)
		fmt.Printf("SHOT %s %04d %s\n", name, n, s[:k])
		s = s[k:]
	}
}

// The real program against a small server: it asks, Connect now is clicked, the picture arrives, and the bar follows.
func TestWindow(t *testing.T) {
	exe := os.Getenv("VIEWER_EXE")
	if exe == "" {
		t.Skip("VIEWER_EXE is not set")
	}
	broke := make(chan bool)
	now, clicked, live := make(chan bool, 1), make(chan string, 64), make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := ws.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = c.WriteText(`{"t":"status","msg":"Asking the person at the PC to allow this…"}`)
		_ = c.WriteText(`{"t":"asking","now":true}`)
		go func() {
			for gone := range broke {
				if gone {
					_ = c.WriteText(`{"t":"again","msg":"The PC’s connection broke off. Reconnecting…"}`)
				} else {
					_ = c.WriteText(`{"t":"screen","w":1280,"h":720}`)
				}
			}
		}()
		for {
			_, d, err := c.ReadMessage()
			if err != nil {
				return
			}
			if string(d) == `{"t":"now"}` {
				now <- true
				_ = c.WriteText(`{"t":"screen","w":1280,"h":720}`)
				_ = c.WriteText(`{"t":"monitors","cur":0,"list":[{"primary":true,"w":1280,"h":720},{"w":1280,"h":720}]}`)
				m := image.NewRGBA(image.Rect(0, 0, 1280, 720))
				draw.Draw(m, m.Rect, image.NewUniform(color.RGBA{20, 120, 160, 255}), image.Point{}, draw.Src)
				draw.Draw(m, image.Rect(0, 0, 1280, 8), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
				draw.Draw(m, image.Rect(0, 712, 1280, 720), image.NewUniform(color.RGBA{255, 255, 0, 255}), image.Point{}, draw.Src)
				var b bytes.Buffer
				_ = jpeg.Encode(&b, m, nil)
				_ = c.WriteMessage(ws.OpBinary, agent.EncodeTiles([]agent.Tile{{W: 1280, H: 720, JPEG: b.Bytes()}}))
				_ = c.WriteText(`{"t":"fr","n":1}`)
				live <- true
			} else if strings.Contains(string(d), `"md"`) {
				clicked <- string(d)
			}
		}
	}))
	defer srv.Close()
	cmd := exec.Command(exe, "helm://viewer?server="+url.QueryEscape(srv.URL)+"&ticket=x&name="+url.QueryEscape("Dana's Mac mini")+"&accent=e3b04b&ink=1a1204")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	time.Sleep(4 * time.Second)
	h, _, _ := pFindWin.Call(uintptr(unsafe.Pointer(u16("HelmViewerWindow"))), 0)
	if h == 0 {
		t.Fatal("no window")
	}
	shoot(t, "asking")
	var r rect
	pGetClient.Call(h, uintptr(unsafe.Pointer(&r)))
	click := func(x, y int32) {
		lp := uintptr(uint32(x)&0xFFFF | uint32(y)<<16)
		pPostMessage.Call(h, wmMouseMove, 0, lp)
		pPostMessage.Call(h, wmLDown, 1, lp)
		pPostMessage.Call(h, wmLUp, 0, lp)
	}
	// Connect now sits in the middle, a little below the middle of the page
	for dy := int32(-20); dy <= 120 && len(now) == 0; dy += 14 {
		click(r.R/2, (r.B+44)/2+dy)
		time.Sleep(60 * time.Millisecond)
	}
	select {
	case <-now:
	case <-time.After(3 * time.Second):
		t.Fatal("Connect now did not reach the server")
	}
	<-live
	time.Sleep(1500 * time.Millisecond)
	for len(clicked) > 0 {
		<-clicked
	}
	click(r.R/2, 20) // on the bar: not for the PC
	click(r.R/2, (r.B+44)/2)
	select {
	case m := <-clicked:
		if !strings.Contains(m, `"x":0.5`) && !strings.Contains(m, `"x":0.49`) {
			t.Errorf("the click arrived elsewhere: %s", m)
		}
		t.Log(m)
	case <-time.After(3 * time.Second):
		t.Error("a click on the picture did not reach the server")
	}
	if len(clicked) > 1 {
		t.Error("a click on the bar went to the PC")
	}
	shoot(t, "live")
	broke <- true // the server says that the PC is gone
	time.Sleep(700 * time.Millisecond)
	shoot(t, "blink") // the picture stays for a moment
	click(r.R/2, (r.B+44)/2)
	time.Sleep(1800 * time.Millisecond)
	shoot(t, "again") // then the page
	if len(clicked) > 0 {
		t.Error("a click went to a PC that is not there")
	}
	broke <- false
	time.Sleep(700 * time.Millisecond)
	shoot(t, "back")
	click(r.R/2, (r.B+44)/2)
	select {
	case <-clicked:
	case <-time.After(3 * time.Second):
		t.Error("after the break a click did not reach the server")
	}
	lp := uintptr(uint32(r.R-150)&0xFFFF | 20<<16) // the View menu
	pPostMessage.Call(h, wmMouseMove, 0, lp)
	pPostMessage.Call(h, wmLDown, 1, lp)
	time.Sleep(900 * time.Millisecond)
	shoot(t, "menu")
}
