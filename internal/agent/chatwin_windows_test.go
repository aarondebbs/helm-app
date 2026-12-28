package agent

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"helm/internal/proto"
)

func pump(d time.Duration) {
	var m msg
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for {
			r, _, _ := user32t.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
			if r == 0 {
				break
			}
			if handled, _, _ := pIsDialogMessage.Call(cw.wnd, uintptr(unsafe.Pointer(&m))); handled == 0 {
				pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
				pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
			}
		}
	}
}

func shotOf(t *testing.T, name string) *image.RGBA {
	t.Helper()
	pump(400 * time.Millisecond)
	w, h := cw.client()
	dc, _, _ := pGetDC.Call(cw.wnd)
	im := grab(dc, 0, 0, w, h)
	pReleaseDC.Call(cw.wnd, dc)
	if dir := os.Getenv("HELM_SHOTS"); dir != "" && im != nil {
		var b bytes.Buffer
		_ = png.Encode(&b, im)
		_ = os.WriteFile(filepath.Join(dir, name+".png"), b.Bytes(), 0o644)
	}
	return im
}

// The chat window against the agent's own endpoints: it shows the conversation, sends a message, takes a picture of the
// screen and a file, and keeps "unread" until somebody looks.
func TestChatWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fSetDpi.Call()
	t.Setenv("HELM_PUBLIC_DIR", t.TempDir())
	var got []string
	var a *Agent
	support, _ := ecdh.P256().GenerateKey(rand.Reader)
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // the server's side of a file
		s, err := proto.ReadChatSeal(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		m, err := proto.OpenChat(proto.SealToSupport, support, a.chatPublicKey(), s)
		if err != nil || m.File == nil {
			t.Errorf("%v %+v", err, m)
			return
		}
		got = append(got, m.File.Name+"|"+m.Text)
		_, _ = w.Write(mustJSON(map[string]string{"id": strings.Repeat("ab", 11) + string("0123456789"[len(got)]) + "0"}))
	}))
	defer portal.Close()
	a = &Agent{chatQuiet: true, cfg: Config{DataDir: t.TempDir(), Server: portal.URL}, cr: &creds{DeviceID: "d", Secret: "s"}}
	a.tray.State, a.tray.ChatToken = "connected", "tok"
	a.tray.AllowSupport, a.tray.ChatFileMax, a.tray.Org = true, 25<<20, "Harbour Dental"
	a.chatSetSupport(support.PublicKey().Bytes())
	mux := http.NewServeMux()
	srv := httptest.NewUnstartedServer(mux)
	a.tray.Control = srv.Listener.Addr().String()
	a.chatRoutes(mux, a.tray.Control)
	srv.Start()
	defer srv.Close()
	a.writeStatus()

	pic := image.NewRGBA(image.Rect(0, 0, 800, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 800; x++ {
			pic.Set(x, y, color.RGBA{uint8(40 + x/8), uint8(90 + y/5), 150, 255})
		}
	}
	var pb bytes.Buffer
	_ = png.Encode(&pb, pic)
	picID := strings.Repeat("0f", 12)
	_ = os.MkdirAll(a.chatDir(), 0o700)
	_ = os.WriteFile(filepath.Join(a.chatDir(), picID), pb.Bytes(), 0o600)
	now := time.Now()
	add := func(from, text string, ago time.Duration, f *proto.ChatFile) {
		a.chatAppend(chatLine{ID: randToken()[:8], From: from, Text: text, At: now.Add(-ago), File: f, Read: ago > 10*time.Minute})
	}
	add("user", "Hello, the printer at the front desk stopped printing this morning.", 26*time.Hour, nil)
	add("admin", "Good morning! I can see it is out of paper according to its status page. Could you check tray 2?", 25*time.Hour, nil)
	add("user", "That was it, thank you", 25*time.Hour-time.Minute, nil)
	add("admin", "Here is the new price list you asked for.", 30*time.Minute, &proto.ChatFile{ID: strings.Repeat("1f", 12), Name: "Price list January 2027.pdf", Size: 482133})
	add("user", "", 6*time.Minute, &proto.ChatFile{ID: picID, Name: "Screen.png", Size: int64(pb.Len()), Image: "png", W: 800, H: 500})
	add("user", "This message appears when I open it. What does it mean?\nIt says: error 0x80070005 😀", 5*time.Minute, nil)

	tray.wnd = 0
	cw.st = a.tray
	showChatWindow()
	if cw.wnd == 0 {
		t.Skip("this session cannot show windows")
	}
	defer func() { pDestroyWindow.Call(cw.wnd); pump(50 * time.Millisecond) }()
	pump(1500 * time.Millisecond)
	if !cw.canSend() || len(cw.items) < 8 {
		t.Fatalf("the conversation is not there: %d items, %+v", len(cw.items), cw.shown)
	}
	a.chatMu.Lock()
	a.chatTyping, a.chatTyper = time.Now().Add(time.Hour), "Anna Vella"
	a.chatMu.Unlock()
	pump(2500 * time.Millisecond)
	if last := cw.items[len(cw.items)-1]; last.typing != "Anna Vella is typing…" {
		t.Errorf("the window does not say who is typing: %+v", last)
	}
	shotOf(t, "chat-1")
	a.chatMu.Lock()
	a.chatTyping = time.Time{}
	a.chatMu.Unlock()
	pump(2500 * time.Millisecond)
	if last := cw.items[len(cw.items)-1]; last.typing != "" {
		t.Error("still typing")
	}
	cw.scrollBy(-cw.total) // the note about the encryption is on top
	pump(200 * time.Millisecond)
	shotOf(t, "chat-top")
	cw.scrollBy(cw.total)

	// a message, typed and sent with Enter
	for _, r := range "Yes, now it works" {
		pSendMessage.Call(cw.input, wmChar, uintptr(r), 0)
	}
	pSendMessage.Call(cw.input, wmKeyDown, 0x0D, 0)
	pump(1500 * time.Millisecond)
	if l := a.chat[len(a.chat)-1]; l.Text != "Yes, now it works" || l.From != "user" {
		t.Fatalf("not sent: %+v (note %q)", l, cw.note)
	}
	if s := cw.typed(); s != "" {
		t.Errorf("the box still holds %q", s)
	}

	// a picture of the screen waits for Send; then it goes out with the text
	pSendMessage.Call(cw.wnd, wmCommand, idCamera, 0)
	pump(3 * time.Second)
	if len(cw.files) != 1 || cw.files[0].thumb == nil {
		t.Fatalf("no picture of the screen is waiting (note %q)", cw.note)
	}
	f := filepath.Join(t.TempDir(), "report.csv")
	_ = os.WriteFile(f, []byte("a,b\n1,2\n"), 0o600)
	cw.addPaths([]string{f})
	pump(500 * time.Millisecond)
	pSendMessage.Call(cw.input, emReplaceSel, 0, uintptr(unsafe.Pointer(wstr("Two files for you,\r\nas you asked."))))
	if cw.lines != 2 {
		t.Errorf("the box did not grow: %d lines", cw.lines)
	}
	shotOf(t, "chat-2")
	n := len(a.chat)
	pSendMessage.Call(cw.wnd, wmCommand, idSendBtn, 0)
	pump(4 * time.Second)
	if len(a.chat) != n+2 || len(cw.files) != 0 {
		t.Fatalf("files not sent: %d messages more, %d waiting (note %q)", len(a.chat)-n, len(cw.files), cw.note)
	}
	if len(got) != 2 || !strings.HasPrefix(got[0], "Screen ") || got[1] != "report.csv|Two files for you,\nas you asked." {
		t.Errorf("the server got %q", got)
	}
	shotOf(t, "chat-3")

	// the connection goes away
	a.stMu.Lock()
	a.tray.State = "offline"
	a.stMu.Unlock()
	pump(2500 * time.Millisecond)
	if cw.canSend() {
		t.Error("still offers to send while offline")
	}
	pSendMessage.Call(cw.wnd, wmWheel, 120*8<<16, 0)
	shotOf(t, "chat-4")
}
