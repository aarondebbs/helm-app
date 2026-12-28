package agent

import (
	"crypto/ecdh"
	"crypto/rand"
	"helm/internal/proto"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func chatTestAgent(t *testing.T) (*Agent, http.Handler, string) {
	t.Helper()
	t.Setenv("HELM_PUBLIC_DIR", t.TempDir())
	a := &Agent{chatQuiet: true}
	a.tray.State, a.tray.ChatToken = "connected", "tok123"
	a.tray.AllowSupport = true
	mux := http.NewServeMux()
	a.chatRoutes(mux, "127.0.0.1:5555")
	return a, mux, "/chat/tok123"
}

func do(h http.Handler, method, path, host, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestChatGuards(t *testing.T) {
	_, h, base := chatTestAgent(t)
	const host = "127.0.0.1:5555"
	if w := do(h, "GET", base+"/", host, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "Chat with support") {
		t.Fatalf("page: %d", w.Code)
	}
	if w := do(h, "GET", "/chat/wrong/m", host, "", nil); w.Code != 404 {
		t.Fatalf("wrong token must 404, got %d", w.Code)
	}
	if w := do(h, "GET", base+"/m", "evil.example:5555", "", nil); w.Code != 404 {
		t.Fatalf("wrong Host must 404, got %d", w.Code)
	}
	if w := do(h, "POST", base+"/send", host, `{"text":"hi"}`, nil); w.Code != 403 {
		t.Fatalf("a post without the custom header must be refused, got %d", w.Code)
	}
}

func TestChatRoundTrip(t *testing.T) {
	a, h, base := chatTestAgent(t)
	const host = "127.0.0.1:5555"
	support, _ := ecdh.P256().GenerateKey(rand.Reader)
	send := func(id, bodyID, text string) {
		m, err := proto.SealChat(proto.SealToPC, support, a.chatPublicKey(), proto.ChatBody{ID: bodyID, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		a.chatIncoming(id, proto.ChatPush{Seal: m})
	}
	a.chatSetSupport(support.PublicKey().Bytes())
	send("m1", "b1", "  hello\x00 there ")
	send("m2", "b1", "the same message again") // handed over a second time
	if a.tray.ChatSeq != 1 || a.tray.ChatUnread != 1 {
		t.Fatalf("tray not told: %+v", a.tray)
	}
	w := do(h, "GET", base+"/m", host, "", nil)
	if !strings.Contains(w.Body.String(), "hello there") || a.tray.ChatUnread != 0 {
		t.Fatalf("messages not served or unread not cleared: %s", w.Body.String())
	}
	hdr := map[string]string{"X-Helm-Chat": "1"}
	if w := do(h, "POST", base+"/send", host, `{"text":"thanks"}`, hdr); w.Code != 204 {
		t.Fatalf("send: %d", w.Code)
	}
	if w := do(h, "POST", base+"/send", host, `{"text":"again"}`, hdr); w.Code != 429 {
		t.Fatalf("a second message within a moment must be throttled, got %d", w.Code)
	}
	if w := do(h, "POST", base+"/send", host, `{"text":"   "}`, hdr); w.Code == 204 {
		t.Fatal("an empty message was accepted")
	}
	if len(a.chat) != 2 || a.chat[1].From != "user" {
		t.Fatalf("conversation: %+v", a.chat)
	}
	a.stMu.Lock()
	a.tray.State = "offline"
	a.stMu.Unlock()
	a.chatLast = a.chatLast.Add(-5e9)
	if w := do(h, "POST", base+"/send", host, `{"text":"x"}`, hdr); w.Code != 503 {
		t.Fatalf("offline PC must refuse, got %d", w.Code)
	}
}

// The page once named a colour like the file button, which stopped it wherever no brand colour was set.
func TestChatPageNames(t *testing.T) {
	head := regexp.MustCompile(`var base=[^\n]*`).FindString(chatPage)
	draw := chatPage[strings.Index(chatPage, "function draw("):strings.Index(chatPage, "function send(")]
	for _, m := range regexp.MustCompile(`[ ,](\w+)=`).FindAllStringSubmatch(head, -1) {
		if regexp.MustCompile(`(var |,)` + m[1] + `=[^=]`).MatchString(regexp.MustCompile(`'[^']*'`).ReplaceAllString(draw, "''")) {
			t.Errorf("draw() hides %q", m[1])
		}
	}
}

// Only what support has sealed for this PC is shown, and the key of support is remembered.
func TestChatSealed(t *testing.T) {
	a, _, _ := chatTestAgent(t)
	a.cfg.DataDir, a.cfg.Server = t.TempDir(), "https://one"
	key := func() *ecdh.PrivateKey { k, _ := ecdh.P256().GenerateKey(rand.Reader); return k }
	support, stranger := key(), key()
	own := a.chatPublicKey()
	a.chatSetSupport(support.PublicKey().Bytes())
	a.chatSetSupport(nil) // a portal that suddenly has no key changes nothing
	bad := func(s *proto.ChatSeal) {
		t.Helper()
		if b, err := a.chatOpen(s); err == nil {
			t.Errorf("opened: %+v", b)
		}
	}
	bad(nil)
	m, _ := proto.SealChat(proto.SealToPC, stranger, own, proto.ChatBody{ID: "1", Text: "x"})
	bad(m)
	m.Support = support.PublicKey().Bytes() // claims to be support
	bad(m)
	m, _ = proto.SealChat(proto.SealToPC, support, stranger.PublicKey().Bytes(), proto.ChatBody{ID: "1", Text: "x"})
	bad(m)
	mine, _ := a.chatSeal(proto.ChatBody{ID: "1", Text: "x"})
	bad(mine) // its own message handed back
	m, _ = proto.SealChat(proto.SealToPC, support, own, proto.ChatBody{ID: "1", Text: "x"})
	m.Box[3] ^= 1
	bad(m)
	a.chatIncoming("s1", proto.ChatPush{})
	a.chatIncoming("s1", proto.ChatPush{})
	if len(a.chat) != 1 || a.chat[0].Text != chatUnreadable {
		t.Fatalf("plain message: %+v", a.chat)
	}

	b := &Agent{chatQuiet: true} // after a restart
	b.cfg = a.cfg
	if string(b.chatPublicKey()) != string(own) || string(b.chatKeys.Support) != string(support.PublicKey().Bytes()) || !b.chatKeys.Changed.IsZero() {
		t.Fatal("the keys did not survive a restart")
	}
	if fi, err := os.Stat(b.chatKeyPath()); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", fi, err)
	}
	c := &Agent{chatQuiet: true} // moved to another portal
	c.cfg = a.cfg
	c.cfg.Server = "https://two"
	if string(c.chatPublicKey()) == string(own) || c.chatKeys.Support != nil {
		t.Fatal("the keys went along to another portal")
	}
}
