package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"os"
	"sync"
	"testing"
	"time"

	"helm/internal/ws"
)

// A locked PC, for real: the picture goes on, Ctrl+Alt+Del opens the sign-in fields, and it stays that way for longer than
// the display would. Runs as SYSTEM with HELM_LOCKED=1 on a machine that may be locked.
func TestLockedScreen(t *testing.T) {
	if os.Getenv("HELM_LOCKED") == "" {
		t.Skip("HELM_LOCKED is not set")
	}
	rv, err := newRendezvous()
	if err != nil {
		t.Fatal(err)
	}
	defer rv.close()
	stop, err := launchHelper(context.Background(), helperLaunch{Addr: rv.ln.Addr().String(), Token: rv.token, Consent: ConsentUnattended})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	var c *ws.Conn
	select {
	case c = <-rv.conn:
	case <-time.After(30 * time.Second):
		t.Fatal("the helper did not start")
	}
	var mu sync.Mutex
	var fb *image.RGBA
	desk, frames, perfs, ended := "", 0, 0, error(nil)
	go func() {
		for {
			op, d, err := c.ReadMessage()
			if err != nil {
				mu.Lock()
				ended = err
				mu.Unlock()
				return
			}
			mu.Lock()
			if op == ws.OpBinary {
				tiles, _ := DecodeTiles(d)
				for _, x := range tiles {
					if img, _, err := image.Decode(bytes.NewReader(x.JPEG)); err == nil && fb != nil {
						draw.Draw(fb, image.Rect(x.X, x.Y, x.X+x.W, x.Y+x.H), img, img.Bounds().Min, draw.Src)
					}
				}
				mu.Unlock()
				continue
			}
			var m struct {
				T, Desk string
				N, W, H int
			}
			_ = json.Unmarshal(d, &m)
			switch m.T {
			case "screen":
				fb = image.NewRGBA(image.Rect(0, 0, m.W, m.H))
			case "perf":
				desk, perfs = m.Desk, perfs+1
			case "fr":
				frames++
				_ = c.WriteText(fmt.Sprintf(`{"t":"ack","n":%d}`, m.N))
			}
			mu.Unlock()
		}
	}()
	_ = c.WriteText(`{"t":"start"}`)
	shots := map[string]*image.RGBA{}
	look := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		t.Logf("%s: desktop %q, %d pictures, %d reports, ended: %v", name, desk, frames, perfs, ended)
		if fb == nil {
			t.Fatal("no picture")
		}
		cp := image.NewRGBA(fb.Rect)
		copy(cp.Pix, fb.Pix)
		shots[name] = cp
		var b bytes.Buffer
		_ = jpeg.Encode(&b, cp, &jpeg.Options{Quality: 40})
		s := base64.StdEncoding.EncodeToString(b.Bytes())
		for n := 0; len(s) > 0; n++ {
			k := min(3000, len(s))
			fmt.Printf("SHOT %s %04d %s\n", name, n, s[:k])
			s = s[k:]
		}
	}
	changed := func(a, b string) float64 {
		x, y, n := shots[a], shots[b], 0
		if x.Rect != y.Rect {
			return 1
		}
		for i := 0; i < len(x.Pix); i += 4 {
			if d := int(x.Pix[i]) - int(y.Pix[i]); d > 24 || d < -24 {
				n++
			}
		}
		return float64(n) / float64(len(x.Pix)/4)
	}
	time.Sleep(4 * time.Second)
	look("desktop")
	sid, _ := consoleSessionID()
	if _, err := launchInSession(sid, `rundll32.exe user32.dll,LockWorkStation`, `winsta0\default`); err != nil {
		t.Fatal(err)
	}
	time.Sleep(8 * time.Second)
	look("locked")
	_, set := regDWORD(sasPolicyKey, sasPolicyName)
	t.Logf("policy set before: %v", set)
	if !set {
		procSendSAS.Call(0) // as 2.1.0 did it
		time.Sleep(4 * time.Second)
		look("ignored")
		t.Logf("changed without the policy: %.3f", changed("locked", "ignored"))
	} else {
		shots["ignored"] = shots["locked"]
	}
	if err := sendSAS(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Second)
	look("pressed")
	got := changed("ignored", "pressed")
	t.Logf("changed by Ctrl+Alt+Del: %.3f", got)
	if got < 0.02 {
		t.Error("Ctrl+Alt+Del changed nothing")
	}
	if _, now := regDWORD(sasPolicyKey, sasPolicyName); now != set {
		t.Error("the policy was left changed")
	}
	_ = c.WriteText(`{"t":"kd","code":"KeyA","key":"a"}`)
	_ = c.WriteText(`{"t":"ku","code":"KeyA","key":"a"}`)
	time.Sleep(2 * time.Second)
	look("typed")
	if got := changed("pressed", "typed"); got == 0 {
		t.Error("a key did not reach the password field")
	} else {
		t.Logf("changed by a key: %.4f", got)
	}
	mu.Lock()
	before := perfs
	mu.Unlock()
	time.Sleep(80 * time.Second)
	look("later")
	mu.Lock()
	defer mu.Unlock()
	if ended != nil || perfs < before+60 {
		t.Errorf("the capture stopped: %d reports in 80 seconds, %v", perfs-before, ended)
	}
}
