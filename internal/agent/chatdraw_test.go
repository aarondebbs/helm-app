package agent

import (
	"crypto/ecdh"
	"crypto/rand"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

func TestChatArrange(t *testing.T) {
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.Local)
	pic := &proto.ChatFile{ID: strings.Repeat("a", 24), Name: "s.png", Image: "png", W: 4000, H: 1000}
	msgs := []chatLine{
		{From: "admin", Text: "hello", At: now.Add(-25 * time.Hour)},
		{From: "user", Text: strings.Repeat("long text ", 60), At: now.Add(-2 * time.Hour), Read: true},
		{From: "user", At: now.Add(-2*time.Hour + time.Minute), File: pic},
		{From: "user", Text: "see", At: now, File: &proto.ChatFile{Name: "a.pdf", Size: 10}},
	}
	measure := func(s string, _, w int) (int, int) { // 7 by 16 per letter
		all := len(s) * 7
		return min(all, w), (all/w + 1) * 16
	}
	for _, width := range []int{340, 440, 1200} {
		for _, s := range []float64{1, 1.5, 2} {
			w := int(float64(width) * s)
			items, total := arrange("End-to-end encrypted.\nSafety code", "Aaron is typing…", msgs, w, s, now, measure)
			if n := items[0]; n.note == "" || n.metaR.Dx() >= w || n.metaR.Max.Y > items[1].metaR.Min.Y {
				t.Fatalf("note: %+v", n)
			}
			who := items[len(items)-1]
			if who.typing == "" || who.metaR.Max.Y > total || who.metaR.Min.Y < items[len(items)-2].metaR.Max.Y {
				t.Fatalf("typing: %+v", who)
			}
			items = items[1 : len(items)-1]
			if len(items) != 6 || items[0].day != "Yesterday" || items[2].day != "Today" {
				t.Fatalf("days: %+v", items)
			}
			y := 0
			for _, it := range items {
				if it.day != "" || it.note != "" {
					continue
				}
				if it.bubble.Min.Y < y || it.bubble.Min.X < 0 || it.bubble.Max.X > w || it.bubble.Max.Y > total {
					t.Errorf("width %d, scale %v: bubble %v overlaps or sticks out", width, s, it.bubble)
				}
				for _, r := range []image.Rectangle{it.text, it.pic, it.file} {
					if !r.Empty() && !r.In(it.bubble) {
						t.Errorf("width %d, scale %v: %v outside its bubble %v", width, s, r, it.bubble)
					}
				}
				y = it.bubble.Max.Y
			}
			if items[3].meta != "" || items[4].meta == "" { // two within a minute share one time
				t.Error("times are not grouped")
			}
		}
	}
	if chatMeta(msgs[1]) != "13:00 · Seen" || !strings.HasSuffix(chatMeta(msgs[3]), "Sent") {
		t.Error("state of the own messages")
	}
}

func TestPictureName(t *testing.T) {
	for in, want := range map[string]string{"evil.exe": "evil.png", "a.b.bat": "a.b.png", ".hta": "picture.png", "photo.png": "photo.png"} {
		if got := pictureName(in, "png"); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

func TestCleanFileName(t *testing.T) {
	for in, want := range map[string]string{
		`..\..\Windows\x.dll`: "x.dll", "/etc/passwd": "passwd", "": "file", "..": "file", "a\x00b\n.txt": "ab.txt", "CON.txt": "_CON.txt", "com1": "_com1",
		"what?.pdf": "what_.pdf", "invoice\u202efdp.exe": "invoicefdp.exe", "x.pdf. . ": "x.pdf", "Größe 1.ods": "Größe 1.ods", "a:b": "a_b"} {
		if got := proto.CleanFileName(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
	if got := proto.CleanFileName(strings.Repeat("x", 400) + ".docx"); len(got) != 120 || !strings.HasSuffix(got, ".docx") {
		t.Errorf("long name: %d %q", len(got), got)
	}
}

// The conversation outlives a restart of the agent, for 30 days and one server only.
func TestChatHistory(t *testing.T) {
	t.Setenv("HELM_PUBLIC_DIR", t.TempDir())
	dir := t.TempDir()
	start := func(server string) *Agent {
		return &Agent{chatQuiet: true, cfg: Config{DataDir: dir, Server: server}}
	}
	id := strings.Repeat("a1", 12)
	a := start("https://one")
	_ = os.MkdirAll(a.chatDir(), 0o700)
	_ = os.WriteFile(filepath.Join(a.chatDir(), id), []byte("x"), 0o600)
	a.chatAppend(chatLine{ID: "old", From: "admin", Text: "too old", At: time.Now().Add(-31 * 24 * time.Hour), File: &proto.ChatFile{ID: id, Name: "x"}})
	support, _ := ecdh.P256().GenerateKey(rand.Reader)
	a.chatSetSupport(support.PublicKey().Bytes())
	push := func(b proto.ChatBody) (p proto.ChatPush) {
		p.Seal, _ = proto.SealChat(proto.SealToPC, support, a.chatPublicKey(), b)
		return
	}
	hello := push(proto.ChatBody{ID: "m1", Text: "hello"})
	a.chatIncoming("s1", hello)
	a.chatIncoming("s1", hello) // delivered twice
	a.chatAppend(chatLine{ID: "u1", From: "user", Text: "hi", At: time.Now()})
	a.chatMarkRead()
	bad := push(proto.ChatBody{ID: "bad", File: &proto.ChatBodyFile{Name: "x", Size: 1, Key: make([]byte, 32)}})
	bad.File = "../../x"
	a.chatIncoming("s2", bad)

	b := start("https://one")
	if !b.chatHas("m1") || b.chatHas("bad") {
		t.Fatalf("after a restart: %+v", b.chat)
	}
	b.chatTrim()
	if len(b.chat) != 2 || !b.chat[1].Read {
		t.Fatalf("after a restart: %+v", b.chat)
	}
	if _, err := os.Stat(filepath.Join(b.chatDir(), id)); err == nil {
		t.Error("the file of a deleted message is still there")
	}
	c := start("https://two")
	if c.chatHas("m1") {
		t.Error("the conversation moved along to another server")
	}
}

func TestChatRoom(t *testing.T) {
	dir := t.TempDir()
	for i, c := range []string{"1", "2", "3"} {
		p := filepath.Join(dir, strings.Repeat(c, 24))
		_ = os.WriteFile(p, make([]byte, 100), 0o600)
		_ = os.Chtimes(p, time.Now(), time.Now().Add(time.Duration(i-5)*time.Hour))
	}
	chatRoom(dir, 210)
	l, _ := os.ReadDir(dir)
	if len(l) != 2 || l[0].Name()[0] != '2' {
		t.Fatalf("kept %v", l)
	}
}

func TestShapes(t *testing.T) {
	p := pixels{make([]byte, 100*100*4), 100, 100}
	white, black := hexRGB(0xffffff), hexRGB(0)
	p.fill(image.Rect(-10, -10, 200, 200), white)
	p.round(image.Rect(10, 10, 60, 60), corners{20, 0, 20, 0}, black)
	at := func(x, y int) byte { return p.b[(y*100+x)*4] }
	if at(10, 10) != 255 || at(59, 10) != 0 || at(35, 35) != 0 || at(59, 59) != 255 || at(10, 59) != 0 || at(61, 30) != 255 {
		t.Error("rounded corners are in the wrong places")
	}
	for _, n := range []string{"clip", "camera", "send", "close", "save", "file", "helm"} { // partly outside: must not fail
		p.icon(n, image.Rect(-12, 80, 28, 120), black)
	}
	im := shrink(image.NewRGBA(image.Rect(0, 0, 3000, 10)), 100, 1)
	p.picture(im, image.Rect(-50, 99, 50, 100), corners{})
}
