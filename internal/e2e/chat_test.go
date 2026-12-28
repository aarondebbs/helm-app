package e2e

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"helm/internal/agent"
	"helm/internal/proto"
)

type chatView struct {
	Messages []struct {
		ID, From, Text string
		Read, Sent     bool
		File           *struct {
			ID, Name, Image string
			Size            int64
			W, H            int
			Gone            bool
		}
	}
	Online, Enabled bool
}

func rawPost(t *testing.T, c *http.Client, url string, hdr map[string]string, body []byte) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, bytes.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// chatAdmin is the console's half of the encryption, as web/seal.js does it.
type chatAdmin struct {
	e    *env
	dev  string
	key  *ecdh.PrivateKey
	code string
}

func newChatAdmin(t *testing.T, e *env, dev string) *chatAdmin {
	t.Helper()
	k, _ := ecdh.P256().GenerateKey(rand.Reader)
	c := &chatAdmin{e: e, dev: dev, key: k, code: "7K2MQ9XRT4VW0HBN3CDE8FGJ5PSY1AZ6"}
	salt := make([]byte, 32)
	_, _ = rand.Read(salt)
	w, _ := hkdf.Key(sha256.New, []byte(c.code), salt, "helm chat key 1", 44)
	b, _ := aes.NewCipher(w[:32])
	g, _ := cipher.NewGCM(b)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	req := map[string]any{"pub": k.PublicKey().Bytes(), "salt": salt, "box": g.Seal(nil, w[32:], der, nil)}
	if st, b := e.do("PUT", "/api/chat/key", req); st != 200 {
		t.Fatalf("chat key: %d %s", st, b)
	}
	if st, _ := e.do("PUT", "/api/chat/key", req); st != 409 {
		t.Fatalf("a second first key: %d", st)
	}
	return c
}

func (c *chatAdmin) pcKey() []byte {
	var v struct{ PCKey []byte }
	_, b := c.e.do("GET", "/api/devices/"+c.dev+"/chat", nil)
	_ = json.Unmarshal(b, &v)
	return v.PCKey
}

func (c *chatAdmin) seal(b proto.ChatBody) *proto.ChatSeal {
	b.ID = strconv.FormatInt(time.Now().UnixNano(), 36)
	s, _ := proto.SealChat(proto.SealToPC, c.key, c.pcKey(), b)
	return s
}

func (c *chatAdmin) send(text string) int {
	st, _ := c.e.do("POST", "/api/devices/"+c.dev+"/chat", map[string]any{"seal": c.seal(proto.ChatBody{Text: text})})
	return st
}

func (c *chatAdmin) sendFile(t *testing.T, name, text, image string, w, h int, content []byte) (int, string) {
	sealed, key, _ := proto.SealFile(content)
	body := proto.FrameChatFile(c.seal(proto.ChatBody{Text: text, File: &proto.ChatBodyFile{Name: name, Size: int64(len(content)), Image: image, W: w, H: h, Key: key}}), sealed)
	return rawPost(t, c.e.client, c.e.ts.URL+"/api/devices/"+c.dev+"/chat/file", map[string]string{"X-CSRF-Token": c.e.csrf}, body)
}

type opened struct {
	From, File string
	Read, Sent bool
	Body       *proto.ChatBody
}

func (c *chatAdmin) read(t *testing.T) (l []opened) {
	t.Helper()
	var v struct {
		Messages []struct {
			From, Text string
			Read, Sent bool
			Seal       *proto.ChatSeal
			File       *struct{ ID, Name string }
		}
	}
	_, b := c.e.do("GET", "/api/devices/"+c.dev+"/chat", nil)
	_ = json.Unmarshal(b, &v)
	for _, m := range v.Messages {
		o := opened{From: m.From, Read: m.Read, Sent: m.Sent}
		if m.File != nil {
			if o.File = m.File.ID; m.File.Name != "" {
				t.Fatalf("the server knows the name of a file: %+v", m.File)
			}
		}
		dir := proto.SealToSupport
		if m.From == "admin" {
			dir = proto.SealToPC
		}
		var err error
		if m.Text != "" || m.Seal == nil {
			t.Fatalf("not sealed: %+v", m)
		}
		if o.Body, err = openEither(dir, c.key, m.Seal); err != nil {
			t.Fatal(err)
		}
		l = append(l, o)
	}
	return
}

// openEither opens a message as support, whichever way it went: both sides derive the same key.
func openEither(dir string, k *ecdh.PrivateKey, s *proto.ChatSeal) (*proto.ChatBody, error) {
	if dir == proto.SealToSupport {
		return proto.OpenChat(dir, k, s.PC, s)
	}
	p, _ := ecdh.P256().NewPublicKey(s.PC)
	shared, _ := k.ECDH(p)
	b64 := base64.StdEncoding.EncodeToString
	m, _ := hkdf.Key(sha256.New, shared, s.Salt, "helm chat 1|"+dir+"|"+b64(s.Support)+"|"+b64(s.PC), 44)
	c, _ := aes.NewCipher(m[:32])
	g, _ := cipher.NewGCM(c)
	b, err := g.Open(nil, m[32:], s.Box, nil)
	var body proto.ChatBody
	if err == nil {
		err = json.Unmarshal(b, &body)
	}
	return &body, err
}

// nothingLeaks looks for words that only the two ends may know in everything the server has stored.
func nothingLeaks(t *testing.T, dir string, words ...string) {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		n++
		for _, w := range words {
			if bytes.Contains(b, []byte(w)) {
				t.Errorf("%q is readable in %s", w, p)
			}
		}
		return nil
	})
	if n == 0 {
		t.Error("nothing stored in " + dir)
	}
}

// The chat with files, all the way: console to server to agent to the window on the PC, and back.
func TestChatFiles(t *testing.T) {
	pub := t.TempDir()
	t.Setenv("HELM_PUBLIC_DIR", pub)
	e := newEnv(t)
	e.login()
	_, b := e.do("POST", "/api/tokens", map[string]any{"label": "chat", "hours": 1, "maxUses": 1})
	var tk struct{ Token string }
	_ = json.Unmarshal(b, &tk)
	e.startAgent(t, tk.Token)
	dev := e.waitDevice(func(d devView) bool { return d.Online })
	e.do("POST", "/api/devices/"+dev.ID+"/approve", nil)

	local := "" // where the window on the PC finds the agent
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(60 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatal("timed out: " + what)
	}
	wait("agent connected", func() bool {
		var s agent.TrayStatus
		raw, _ := os.ReadFile(filepath.Join(pub, "status.json"))
		if json.Unmarshal(raw, &s) != nil || s.State != "connected" || s.ChatFileMax == 0 {
			return false
		}
		local = "http://" + s.Control + "/chat/" + s.ChatToken
		return true
	})
	pcSide := func(q string) (v chatView) {
		resp, err := http.Get(local + "/m" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_ = json.NewDecoder(resp.Body).Decode(&v)
		return
	}
	hdr := map[string]string{"X-Helm-Chat": "1"}
	type note struct{ Note string }
	noteOf := func() (v note) {
		resp, err := http.Get(local + "/m?peek=1")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_ = json.NewDecoder(resp.Body).Decode(&v)
		return
	}

	// somebody writes before support has a key: the PC keeps the message, and files have to wait
	if st, b := rawPost(t, http.DefaultClient, local+"/send", hdr, []byte(`{"text":"Printer on fire"}`)); st != 204 {
		t.Fatalf("first message: %d %s", st, b)
	}
	if st, _ := rawPost(t, http.DefaultClient, local+"/file?name=a.txt", hdr, []byte("abc")); st != 409 {
		t.Fatalf("file without a key: %d", st)
	}
	time.Sleep(300 * time.Millisecond)
	if _, b := e.do("GET", "/api/devices/"+dev.ID+"/chat", nil); !strings.Contains(string(b), `"messages":[]`) {
		t.Fatalf("sent without a key: %s", b)
	}
	if n := noteOf().Note; !strings.Contains(n, "as soon as support") {
		t.Fatalf("note: %q", n)
	}
	c := newChatAdmin(t, e, dev.ID)
	wait("the message that waited", func() bool { l := c.read(t); return len(l) == 1 && l[0].Body.Text == "Printer on fire" })
	if n := noteOf().Note; !strings.Contains(n, proto.SafetyCode(c.key.PublicKey().Bytes(), c.pcKey())) {
		t.Fatalf("the PC shows another safety code: %q", n)
	}

	// plain text and messages for other keys are turned away
	if st, _ := e.do("POST", "/api/devices/"+dev.ID+"/chat", map[string]string{"text": "plain"}); st != 409 {
		t.Fatalf("plain text: %d", st)
	}
	other, _ := ecdh.P256().GenerateKey(rand.Reader)
	odd, _ := proto.SealChat(proto.SealToPC, other, c.pcKey(), proto.ChatBody{ID: "1", Text: "not from support"})
	if st, _ := e.do("POST", "/api/devices/"+dev.ID+"/chat", map[string]any{"seal": odd}); st != 409 {
		t.Fatalf("another key: %d", st)
	}

	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 64, 40)))
	doc := []byte("<script>alert('secret-content')</script>")
	if st, b := c.sendFile(t, "plan.png", "Look here", "png", 64, 40, pic.Bytes()); st != 200 {
		t.Fatalf("picture: %d %s", st, b)
	}
	if st, b := c.sendFile(t, "../../notes.html", "", "", 0, 0, doc); st != 200 {
		t.Fatalf("document: %d %s", st, b)
	}
	up := e.ts.URL + "/api/devices/" + dev.ID + "/chat/file"
	csrf := map[string]string{"X-CSRF-Token": e.csrf}
	for body, want := range map[string]int{"": 400, "\x00\x00\x00\x02{}": 400, "\xff\xff\xff\xffabc": 400, "\x00\x00\x00\x02{}" + strings.Repeat("x", 40): 409} {
		if st, _ := rawPost(t, e.client, up, csrf, []byte(body)); st != want {
			t.Errorf("body %.8q: %d, want %d", body, st, want)
		}
	}
	if st, _ := rawPost(t, e.client, up, nil, []byte("x")); st != 403 {
		t.Fatalf("without the CSRF token: %d", st)
	}
	if st, _ := c.sendFile(t, "big", "", "", 0, 0, make([]byte, 25<<20+1)); st != 413 {
		t.Fatalf("too large: %d", st)
	}
	if st, b := c.sendFile(t, "full.bin", "", "", 0, 0, make([]byte, 25<<20)); st != 200 {
		t.Fatalf("exactly the limit: %d %s", st, b)
	}
	wait("all on the PC", func() bool { return len(pcSide("?peek=1").Messages) == 4 })
	l := pcSide("?peek=1").Messages
	if f := l[1].File; l[1].Text != "Look here" || f == nil || f.Image != "png" || f.W != 64 || f.H != 40 {
		t.Fatalf("picture on the PC: %+v", l[1])
	}
	if f := l[2].File; f == nil || f.Name != "notes.html" || f.Image != "" {
		t.Fatalf("document on the PC: %+v", l[2].File)
	}
	for i, want := range map[int][]byte{1: pic.Bytes(), 2: doc, 3: make([]byte, 25<<20)} {
		resp, err := http.Get(local + "/file/" + l[i].File.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !bytes.Equal(got, want) {
			t.Fatalf("file %d on the PC: %d, %d bytes", i, resp.StatusCode, len(got))
		}
		if i == 2 && (resp.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment")) {
			t.Fatalf("a document must not open as a page: %v", resp.Header)
		}
	}

	// looking without the window in front leaves the messages unseen
	time.Sleep(300 * time.Millisecond)
	if m := c.read(t); m[1].Read || !m[1].Sent {
		t.Fatalf("seen too early: %+v", m[1])
	}
	pcSide("")
	wait("seen in the console", func() bool { return c.read(t)[2].Read })

	// the PC sends
	if st, _ := rawPost(t, http.DefaultClient, local+"/file?name=a.png", nil, pic.Bytes()); st != 403 {
		t.Fatalf("a web page could post a file: %d", st)
	}
	if st, b := rawPost(t, http.DefaultClient, local+"/file?name=Screen.png&text=See+this", hdr, pic.Bytes()); st != 204 {
		t.Fatalf("from the PC: %d %s", st, b)
	}
	if st, b := rawPost(t, http.DefaultClient, local+"/file?name=page.html", hdr, doc); st != 204 {
		t.Fatalf("from the PC: %d %s", st, b)
	}
	if v := pcSide("?peek=1").Messages; len(v) != 6 || v[4].Read || v[5].File == nil {
		t.Fatalf("own messages on the PC: %+v", v)
	}
	m := c.read(t)
	if len(m) != 6 || m[4].From != "user" || m[4].Body.Text != "See this" || m[4].Body.File.Image != "png" || m[4].Body.File.W != 64 || m[5].Body.File.Name != "page.html" {
		t.Fatalf("in the console: %+v", m)
	}
	wait("the PC shows that support has read it", func() bool { return pcSide("?peek=1").Messages[5].Read })
	for i, want := range map[int][]byte{4: pic.Bytes(), 5: doc} {
		resp, err := e.client.Get(e.ts.URL + "/api/devices/" + dev.ID + "/chat/file/" + m[i].File)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/octet-stream" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("download %d: %d %v", i, resp.StatusCode, resp.Header)
		}
		if plain, err := proto.OpenFile(got, m[i].Body.File.Key); err != nil || !bytes.Equal(plain, want) {
			t.Fatalf("download %d: %v, %d bytes", i, err, len(plain))
		}
	}
	nothingLeaks(t, e.dataDir, "Printer on fire", "Look here", "See this", "plan.png", "notes.html", "page.html", "secret-content", c.code)

	// nobody gets a file through another PC, without signing in, or through a made-up name
	for _, u := range []string{"/api/devices/other/chat/file/" + m[4].File, "/api/devices/" + dev.ID + "/chat/file/..%2Fstate.json", "/api/devices/" + dev.ID + "/chat/file/" + strings.Repeat("0", 24)} {
		if st, _ := e.do("GET", u, nil); st != 404 {
			t.Errorf("%s: %d", u, st)
		}
	}
	for _, u := range []string{"/api/devices/" + dev.ID + "/chat/file/" + m[4].File, "/api/agent/chat/file/" + m[4].File, "/api/chat/key"} {
		resp, _ := http.Get(e.ts.URL + u)
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("signed out, %s: %d", u, resp.StatusCode)
		}
	}

	// support makes a new key: the PC takes it, says so, and the chat goes on
	old := c.key.PublicKey().Bytes()
	c.key, _ = ecdh.P256().GenerateKey(rand.Reader)
	if st, b := e.do("PUT", "/api/chat/key", map[string]any{"old": old, "pub": c.key.PublicKey().Bytes(), "salt": make([]byte, 32), "box": make([]byte, 100)}); st != 200 {
		t.Fatalf("new key: %d %s", st, b)
	}
	wait("the PC says that the key is new", func() bool {
		n := noteOf().Note
		return strings.Contains(n, "new key since") && strings.Contains(n, proto.SafetyCode(c.key.PublicKey().Bytes(), c.pcKey()))
	})
	if st := c.send("With the new key"); st != 200 {
		t.Fatal(st)
	}
	wait("a message with the new key", func() bool { v := pcSide("?peek=1").Messages; return v[len(v)-1].Text == "With the new key" })
}

// Both sides see that the other one is writing; a message ends it.
func TestChatTyping(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HELM_PUBLIC_DIR", dir)
	e := newEnv(t)
	e.login()
	_, b := e.do("POST", "/api/tokens", map[string]any{"label": "typing", "hours": 1, "maxUses": 1})
	var tk struct{ Token string }
	_ = json.Unmarshal(b, &tk)
	e.startAgent(t, tk.Token)
	id := "/api/devices/" + e.waitDevice(func(d devView) bool { return d.Online }).ID
	e.do("POST", id+"/approve", nil)
	var s agent.TrayStatus
	for i := 0; i < 100 && (s.State != "connected" || !s.AllowSupport); i++ {
		time.Sleep(100 * time.Millisecond)
		raw, _ := os.ReadFile(filepath.Join(dir, "status.json"))
		_ = json.Unmarshal(raw, &s)
	}
	local, hdr := "http://"+s.Control+"/chat/"+s.ChatToken, map[string]string{"X-Helm-Chat": "1"}
	c := newChatAdmin(t, e, strings.TrimPrefix(id, "/api/devices/"))
	console := func() (v struct{ Typing bool }) { e.json("GET", id+"/chat", nil, &v); return }
	pc := func() (v struct{ Typing bool }) {
		if r, err := http.Get(local + "/m"); err == nil {
			_ = json.NewDecoder(r.Body).Decode(&v)
			r.Body.Close()
		}
		return
	}
	typer := func() string {
		var v struct{ Typer string }
		if r, err := http.Get(local + "/m"); err == nil {
			_ = json.NewDecoder(r.Body).Decode(&v)
			r.Body.Close()
		}
		return v.Typer
	}
	until := func(what string, want bool, got func() struct{ Typing bool }) {
		t.Helper()
		for i := 0; i < 50; i++ {
			if got().Typing == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s: typing is not %v", what, want)
	}
	until("console at the start", false, console)
	rawPost(t, http.DefaultClient, local+"/typing", hdr, nil)
	until("console", true, console)
	rawPost(t, http.DefaultClient, local+"/send", hdr, []byte(`{"text":"Hello"}`))
	until("console after the message", false, console)
	if st, _ := e.do("POST", id+"/chat/typing", nil); st != 200 {
		t.Fatal(st)
	}
	until("PC", true, pc)
	if n := typer(); n != "" { // the usual user name "admin" says nothing
		t.Fatalf("name: %q", n)
	}
	if st, b := e.do("PUT", "/api/account/profile", map[string]string{"fullName": "Anna Vella"}); st != 200 {
		t.Fatalf("%d %s", st, b)
	}
	e.do("POST", id+"/chat/typing", nil)
	for i := 0; i < 50 && typer() == ""; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if n := typer(); n != "Anna Vella" {
		t.Fatalf("name: %q", n)
	}
	if st := c.send("Hi"); st != 200 {
		t.Fatal(st)
	}
	until("PC after the message", false, pc)
}

// Not a test. HELM_PREVIEW_CHAT=<seconds> starts a console and one PC with a conversation. The console's address and cookie
// are in /tmp/preview.txt, with the PC's ID and the chat key; the chat window finds the agent through HELM_PUBLIC_DIR. HELM_PREVIEW_PIC is a picture to send, and
// HELM_PREVIEW_TYPING=1 keeps support typing.
func TestPreviewChat(t *testing.T) {
	secs, pub := os.Getenv("HELM_PREVIEW_CHAT"), os.Getenv("HELM_PUBLIC_DIR")
	if secs == "" || pub == "" {
		t.Skip("set HELM_PREVIEW_CHAT=<seconds> and HELM_PUBLIC_DIR to run")
	}
	e := newEnv(t)
	e.login()
	e.do("PUT", "/api/brand", map[string]any{"name": "Harbour Dental", "accent": ""})
	_, b := e.do("POST", "/api/tokens", map[string]any{"label": "chat", "hours": 1, "maxUses": 1})
	var tk struct{ Token string }
	_ = json.Unmarshal(b, &tk)
	e.startAgent(t, tk.Token)
	dev := e.waitDevice(func(d devView) bool { return d.Online })
	id := "/api/devices/" + dev.ID
	e.do("POST", id+"/approve", nil)
	e.do("POST", id+"/onboard", map[string]any{"planId": "everything", "name": "RECEPTION-01", "group": "Front office"})
	var s agent.TrayStatus
	for i := 0; i < 100 && (s.State != "connected" || s.ChatFileMax == 0); i++ {
		time.Sleep(100 * time.Millisecond)
		raw, _ := os.ReadFile(filepath.Join(pub, "status.json"))
		_ = json.Unmarshal(raw, &s)
	}
	local, hdr := "http://"+s.Control+"/chat/"+s.ChatToken, map[string]string{"X-Helm-Chat": "1"}
	c := newChatAdmin(t, e, dev.ID)
	say := func(from, text string) {
		if from == "pc" {
			rawPost(t, http.DefaultClient, local+"/send", hdr, []byte(`{"text":`+strconv.Quote(text)+`}`))
		} else {
			c.send(text)
		}
		time.Sleep(900 * time.Millisecond)
	}
	say("pc", "Good morning! The booking program shows a message I don't understand.")
	if pic, err := os.ReadFile(os.Getenv("HELM_PREVIEW_PIC")); err == nil {
		rawPost(t, http.DefaultClient, local+"/file?name=Screen.png&text=This+one", hdr, pic)
	}
	say("admin", "Thanks for the picture. The program lost its connection to the server. Please click Retry.")
	c.sendFile(t, "Booking quick guide.pdf", "And here is the short guide you asked for.", "", 0, 0, make([]byte, 312_400))
	time.Sleep(time.Second)
	say("pc", "That worked, thank you!")
	_ = os.WriteFile("/tmp/preview.txt", []byte(e.ts.URL+"\n"+e.cookie+"\n"+dev.ID+"\n"+c.code+"\n"), 0o600)
	d, _ := time.ParseDuration(secs + "s")
	start := time.Now()
	e.do("PUT", "/api/account/profile", map[string]string{"fullName": "Anna Vella"})
	for end := time.Now().Add(d); os.Getenv("HELM_PREVIEW_TYPING") != "" && time.Now().Before(end); time.Sleep(3 * time.Second) {
		e.do("POST", id+"/chat/typing", nil)
	}
	time.Sleep(time.Until(start.Add(d)))
}
