package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"helm/internal/ws"
)

// realScreen runs a real helper loop against this machine's own screen for a few seconds and reports what a viewer on
// the same machine gets. The platform files call it when HELM_REAL_SCREEN is set (see .github/workflows/screen-check.yml).
func realScreen(t *testing.T, run func(ctx context.Context, c *ws.Conn, in chan InputMsg)) {
	conns := make(chan *ws.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := ws.Upgrade(w, r, nil); err == nil {
			conns <- c
			<-c.Done()
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hc, err := ws.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), ws.DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	vc := <-conns
	vc.SetReadLimit(64 << 20)
	in := make(chan InputMsg, 256)
	go func() {
		defer cancel()
		for {
			_, d, err := hc.ReadMessage()
			if err != nil {
				return
			}
			var m InputMsg
			if json.Unmarshal(d, &m) == nil {
				in <- m
			}
		}
	}()
	v := &drawingViewer{t: t}
	var frames, bytes, grab, enc, perfs atomic.Int64
	go func() {
		for {
			op, d, err := vc.ReadMessage()
			if err != nil {
				return
			}
			if op == ws.OpBinary {
				bytes.Add(int64(len(d)))
				_ = v.WriteMessage(op, d)
				continue
			}
			var m struct {
				T         string
				N         int
				Msg       string
				Grab, Enc int64
			}
			_ = json.Unmarshal(d, &m)
			switch m.T {
			case "screen":
				t.Logf("screen: %s", d)
				_ = v.WriteMessage(op, d)
				_ = vc.WriteText(`{"t":"q","q":60,"fps":60,"scale":1,"cp":true}`)
			case "fr":
				frames.Add(1)
				b, _ := json.Marshal(map[string]any{"t": "ack", "n": m.N})
				_ = vc.WriteMessage(ws.OpText, b)
			case "perf":
				perfs.Add(1)
				grab.Add(m.Grab)
				enc.Add(m.Enc)
				t.Logf("%s", d)
			case "error":
				t.Errorf("the helper reported: %s", m.Msg)
			}
		}
	}()
	done := make(chan struct{})
	go func() { defer close(done); run(ctx, hc, in) }()
	const secs = 8
	time.Sleep(secs * time.Second)
	v.mu.Lock()
	drawn := false
	if v.fb != nil {
		for i := 0; i < len(v.fb.Pix); i += 4 {
			drawn = drawn || v.fb.Pix[i]|v.fb.Pix[i+1]|v.fb.Pix[i+2] != 0
		}
	}
	copies := v.copies
	v.mu.Unlock()
	n := max(1, perfs.Load())
	t.Logf("%d pictures a second, %d KB/s, %d copies, capture %d ms, encode %d ms", frames.Load()/secs, bytes.Load()/1024/secs, copies, grab.Load()/n, enc.Load()/n)
	if !drawn {
		t.Error("the viewer's picture is empty")
	}
	vc.Close(ws.CloseNormal, "")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("the helper did not stop when the viewer left")
	}
}
