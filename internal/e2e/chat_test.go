package e2e

import (
	"bytes"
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
	Online, Files, Enabled bool
	MaxFile                int64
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
	console := func() (v chatView) {
		_, b := e.do("GET", "/api/devices/"+dev.ID+"/chat", nil)
		_ = json.Unmarshal(b, &v)
		return
	}
	wait("the console offers files", func() bool { return console().Files })

	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 64, 40)))
	up := e.ts.URL + "/api/devices/" + dev.ID + "/chat/file?name="
	csrf := map[string]string{"X-CSRF-Token": e.csrf}

	if st, b := rawPost(t, e.client, up+"plan.png&text=Look+here", csrf, pic.Bytes()); st != 200 {
		t.Fatalf("picture: %d %s", st, b)
	}
	if st, _ := rawPost(t, e.client, up+"x.png", nil, pic.Bytes()); st != 403 {
		t.Fatalf("without the CSRF token: %d", st)
	}
	doc := []byte("<script>alert(1)</script>")
	if st, b := rawPost(t, e.client, up+"..%2F..%2Fnotes.html", csrf, doc); st != 200 {
		t.Fatalf("document: %d %s", st, b)
	}
	if st, _ := rawPost(t, e.client, up+"empty", csrf, nil); st != 400 {
		t.Fatalf("empty file: %d", st)
	}
	if st, _ := rawPost(t, e.client, up+"big", csrf, make([]byte, 25<<20+1)); st != 413 {
		t.Fatalf("too large: %d", st)
	}
	wait("both on the PC", func() bool { return len(pcSide("?peek=1").Messages) == 2 })
	l := pcSide("?peek=1").Messages
	if f := l[0].File; l[0].Text != "Look here" || f == nil || f.Image != "png" || f.W != 64 || f.H != 40 {
		t.Fatalf("picture on the PC: %+v", l[0])
	}
	if f := l[1].File; f == nil || f.Name != "notes.html" || f.Image != "" {
		t.Fatalf("document on the PC: %+v", l[1].File)
	}
	for i, want := range [][]byte{pic.Bytes(), doc} {
		resp, err := http.Get(local + "/file/" + l[i].File.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !bytes.Equal(got, want) {
			t.Fatalf("file %d on the PC: %d, %d bytes", i, resp.StatusCode, len(got))
		}
		if i == 1 && (resp.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment")) {
			t.Fatalf("a document must not open as a page: %v", resp.Header)
		}
	}

	// looking without the window in front leaves the messages unseen
	time.Sleep(300 * time.Millisecond)
	if m := console().Messages; m[0].Read || !m[0].Sent {
		t.Fatalf("seen too early: %+v", m[0])
	}
	pcSide("")
	wait("seen in the console", func() bool { return console().Messages[1].Read })

	// the PC sends
	hdr := map[string]string{"X-Helm-Chat": "1"}
	if st, _ := rawPost(t, http.DefaultClient, local+"/file?name=a.png", nil, pic.Bytes()); st != 403 {
		t.Fatalf("a web page could post a file: %d", st)
	}
	if st, b := rawPost(t, http.DefaultClient, local+"/file?name=Screen.png&text=See+this", hdr, pic.Bytes()); st != 204 {
		t.Fatalf("from the PC: %d %s", st, b)
	}
	if st, b := rawPost(t, http.DefaultClient, local+"/file?name=page.html", hdr, doc); st != 204 {
		t.Fatalf("from the PC: %d %s", st, b)
	}
	if v := pcSide("?peek=1").Messages; len(v) != 4 || v[2].Read || v[3].File == nil {
		t.Fatalf("own messages on the PC: %+v", v)
	}
	m := console().Messages
	if len(m) != 4 || m[2].From != "user" || m[2].Text != "See this" || m[2].File.Image != "png" || m[3].File.Name != "page.html" {
		t.Fatalf("in the console: %+v", m)
	}
	wait("the PC shows that support has read it", func() bool { return pcSide("?peek=1").Messages[3].Read })
	for i, kind := range map[int]string{2: "image/png", 3: "application/octet-stream"} {
		resp, err := e.client.Get(e.ts.URL + "/api/devices/" + dev.ID + "/chat/file/" + m[i].File.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != kind || int64(len(got)) != m[i].File.Size || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("download %d: %d %v", i, resp.StatusCode, resp.Header)
		}
	}

	// nobody gets a file through another PC, without signing in, or through a made-up name
	for _, u := range []string{"/api/devices/other/chat/file/" + m[2].File.ID, "/api/devices/" + dev.ID + "/chat/file/..%2Fstate.json", "/api/devices/" + dev.ID + "/chat/file/" + strings.Repeat("0", 24)} {
		if st, _ := e.do("GET", u, nil); st != 404 {
			t.Errorf("%s: %d", u, st)
		}
	}
	for _, u := range []string{"/api/devices/" + dev.ID + "/chat/file/" + m[2].File.ID, "/api/agent/chat/file/" + m[2].File.ID} {
		resp, _ := http.Get(e.ts.URL + u)
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("signed out, %s: %d", u, resp.StatusCode)
		}
	}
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
	console := func() (v struct{ Typing bool }) { e.json("GET", id+"/chat", nil, &v); return }
	pc := func() (v struct{ Typing bool }) {
		if r, err := http.Get(local + "/m"); err == nil {
			_ = json.NewDecoder(r.Body).Decode(&v)
			r.Body.Close()
		}
		return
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
	e.do("POST", id+"/chat", map[string]string{"text": "Hi"})
	until("PC after the message", false, pc)
}

// Not a test. HELM_PREVIEW_CHAT=<seconds> starts a console and one PC with a conversation. The console's address and cookie
// are in /tmp/preview.txt; the chat window finds the agent through HELM_PUBLIC_DIR. HELM_PREVIEW_PIC is a picture to send.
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
	say := func(from, text string) {
		if from == "pc" {
			rawPost(t, http.DefaultClient, local+"/send", hdr, []byte(`{"text":`+strconv.Quote(text)+`}`))
		} else {
			e.do("POST", id+"/chat", map[string]string{"text": text})
		}
		time.Sleep(900 * time.Millisecond)
	}
	say("pc", "Good morning! The booking program shows a message I don't understand.")
	if pic, err := os.ReadFile(os.Getenv("HELM_PREVIEW_PIC")); err == nil {
		rawPost(t, http.DefaultClient, local+"/file?name=Screen.png&text=This+one", hdr, pic)
	}
	say("admin", "Thanks for the picture. The program lost its connection to the server. Please click Retry.")
	rawPost(t, e.client, e.ts.URL+id+"/chat/file?name=Booking+quick+guide.pdf&text=And+here+is+the+short+guide+you+asked+for.", map[string]string{"X-CSRF-Token": e.csrf}, make([]byte, 312_400))
	time.Sleep(time.Second)
	say("pc", "That worked, thank you!")
	_ = os.WriteFile("/tmp/preview.txt", []byte(e.ts.URL+"\n"+e.cookie+"\n"+dev.ID+"\n"), 0o600)
	d, _ := time.ParseDuration(secs + "s")
	time.Sleep(d)
}
