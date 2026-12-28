package agent

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"helm/internal/proto"
)

// chatLine is one message in the conversation with whoever supports this PC. The agent keeps the conversation for
// 30 days, as the console does (see chatstore.go).
type chatLine struct {
	ID   string          `json:"id"`
	From string          `json:"from"` // "admin" or "user"
	Text string          `json:"text"`
	At   time.Time       `json:"at"`
	Read bool            `json:"read,omitempty"` // a message from this PC that support has opened
	File *proto.ChatFile `json:"file,omitempty"`
	Key  []byte          `json:"key,omitempty"`  // opens the file; only in the stored conversation
	Wait bool            `json:"wait,omitempty"` // written before support had a key; not sent yet
}

//go:embed trayicons/app.png
var appIcon []byte

const chatKeepLines = 300

func randToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func cleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 32 && r != 127 {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

func (a *Agent) chatAppend(l chatLine) {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatLoad()
	a.chat = append(a.chat, l)
	a.chatTrim()
	a.chatSave()
}

func (a *Agent) chatHas(id string) bool {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatLoad()
	for _, l := range a.chat {
		if l.ID == id && id != "" {
			return true
		}
	}
	return false
}

// chatIncoming opens a message from support, records it and lets the tray know. The server repeats a message when it is
// not sure that it arrived, so one that is already here is passed over.
func (a *Agent) chatIncoming(id string, p proto.ChatPush) {
	l := chatLine{From: "admin", At: time.Now().UTC()}
	b, err := a.chatOpen(p.Seal)
	switch {
	case err != nil:
		// not sealed, or for a key that is not in use any more; the server's ID keeps a repeat from showing twice
		log.Printf("chat: a message from the portal could not be opened: %v", err)
		l.ID, l.Text = "x"+cleanText(id, 40), chatUnreadable
	default:
		l.ID, l.Text = b.ID, cleanText(b.Text, 2000)
		if f := b.File; f != nil && reChatFile.MatchString(p.File) && f.Size > 0 {
			l.File, l.Key = &proto.ChatFile{ID: p.File, Name: proto.CleanFileName(f.Name), Size: f.Size, W: f.W, H: f.H}, f.Key
			switch f.Image {
			case "png", "jpeg", "gif", "webp":
				l.File.Image = f.Image
			}
		}
	}
	if l.Text == "" && l.File == nil || a.chatHas(l.ID) {
		return
	}
	a.chatMu.Lock()
	a.chatTyping = time.Time{}
	a.chatMu.Unlock()
	a.chatAppend(l)
	a.stMu.Lock()
	a.tray.ChatSeq++
	a.tray.ChatUnread++
	a.stMu.Unlock()
	a.writeStatus()
	text := l.Text
	if text == "" {
		text = l.File.Name
	}
	if !a.chatQuiet {
		go a.chatNotifyUser(text)
	}
}

const chatUnreadable = "A message from support could not be opened, because it was not encrypted for this computer. Please ask them to send it again."

// chatRoutes serves the chat window's page and API on the loopback listener. Every path contains a random token
// that only the tray (through the status file) knows, the Host header must be the loopback address (this stops
// DNS rebinding), and writes need a custom header (this stops other web pages from posting).
func (a *Agent) chatRoutes(mux *http.ServeMux, host string) {
	guard := func(h http.HandlerFunc, write bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			a.stMu.Lock()
			tok := a.tray.ChatToken
			a.stMu.Unlock()
			if r.Host != host || subtle.ConstantTimeCompare([]byte(r.PathValue("tok")), []byte(tok)) != 1 || tok == "" {
				http.NotFound(w, r)
				return
			}
			if write && r.Header.Get("X-Helm-Chat") != "1" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			h(w, r)
		}
	}
	// The status panel opened by clicking the tray or menu-bar icon.
	mux.HandleFunc("GET /panel/{tok}/{$}", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self'; font-src 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = w.Write([]byte(festivePage(panelPage)))
	}, false))
	mux.HandleFunc("GET /panel/{tok}/logo", guard(func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		logo := a.logoPNG
		a.stMu.Unlock()
		if len(logo) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(logo)
	}, false))
	mux.HandleFunc("GET /panel/{tok}/s", guard(func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		t := a.tray
		a.stMu.Unlock()
		head, sub := panelHeadline(t.State, t.Problem)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"state": t.State, "headline": head, "sub": sub, "org": t.Org, "computer": t.Computer,
			"server": t.Server, "version": t.Version, "supportText": t.SupportText, "allowSupport": t.AllowSupport, "accent": t.Accent,
			"logo": t.HasLogo, "unread": t.ChatUnread, "chatUrl": "/chat/" + t.ChatToken + "/"})
	}, false))
	mux.HandleFunc("POST /panel/{tok}/support", guard(func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		ok := a.tray.State == "connected" && a.tray.AllowSupport
		host := a.tray.Computer
		a.stMu.Unlock()
		if !ok {
			http.Error(w, "this PC is not connected to the portal right now", http.StatusServiceUnavailable)
			return
		}
		a.supportMu.Lock()
		recent := time.Since(a.supportLast) < time.Minute
		if !recent {
			a.supportLast = time.Now()
		}
		a.supportMu.Unlock()
		if recent {
			http.Error(w, "a request was sent a moment ago", http.StatusTooManyRequests)
			return
		}
		a.sendFrame(proto.Frame{T: proto.TSupport, Msg: "Support requested from the status window on " + host})
		w.WriteHeader(http.StatusNoContent)
	}, true))
	mux.HandleFunc("GET /chat/{tok}/{$}", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = w.Write([]byte(festivePage(chatPage)))
	}, false))
	mux.HandleFunc("GET /chat/{tok}/logo", guard(func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		logo := a.logoPNG
		a.stMu.Unlock()
		if len(logo) == 0 {
			logo = appIcon // Helm's own
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(logo)
	}, false))
	mux.HandleFunc("GET /chat/{tok}/m", guard(func(w http.ResponseWriter, r *http.Request) {
		peek := r.URL.Query().Get("peek") != "" // the window is in the background: nobody has read anything yet
		a.chatMu.Lock()
		a.chatLoad()
		a.chatTrim()
		msgs := append([]chatLine{}, a.chat...)
		for i := range msgs {
			msgs[i].Key = nil
		}
		note := a.chatNote()
		typing, typer := time.Since(a.chatTyping) < proto.ChatTypingFor, a.chatTyper
		a.chatMu.Unlock()
		a.stMu.Lock()
		unread, online := a.tray.ChatUnread, a.tray.State == "connected"
		sup, title, accent, hasLogo := a.tray.AllowSupport, a.tray.Org, a.tray.Accent, a.tray.HasLogo
		maxFile := a.tray.ChatFileMax
		if peek {
			unread = 0
		}
		if unread != 0 {
			a.tray.ChatUnread = 0
		}
		a.stMu.Unlock()
		if unread != 0 {
			a.writeStatus()
			a.sendFrame(proto.Frame{T: proto.TChat, ID: proto.ChatSeen}) // lets the console show "seen"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": msgs, "typing": typing && online, "typer": typer, "online": online, "enabled": sup, "org": title, "accent": accent, "logo": hasLogo, "maxFile": maxFile, "note": note})
	}, false))
	mux.HandleFunc("POST /chat/{tok}/typing", guard(func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		ok := a.tray.State == "connected" && a.tray.AllowSupport
		a.stMu.Unlock()
		a.chatMu.Lock()
		ok = ok && time.Since(a.chatTold) > 2*time.Second
		if ok {
			a.chatTold = time.Now()
		}
		a.chatMu.Unlock()
		if ok {
			a.sendFrame(proto.Frame{T: proto.TTyping})
		}
		w.WriteHeader(http.StatusNoContent)
	}, true))
	mux.HandleFunc("GET /chat/{tok}/file/{id}", guard(a.chatFileGet, false))
	mux.HandleFunc("POST /chat/{tok}/file", guard(a.chatFileSend, true))
	mux.HandleFunc("POST /chat/{tok}/send", guard(func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		ok := a.tray.State == "connected" && a.tray.AllowSupport
		a.stMu.Unlock()
		if !ok {
			http.Error(w, "this PC is not connected right now", http.StatusServiceUnavailable)
			return
		}
		var req struct{ Text string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		text := cleanText(req.Text, 2000)
		if text == "" {
			http.Error(w, "empty message", http.StatusBadRequest)
			return
		}
		a.chatMu.Lock()
		tooFast := time.Since(a.chatLast) < 700*time.Millisecond
		if !tooFast {
			a.chatLast = time.Now()
		}
		a.chatMu.Unlock()
		if tooFast {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		l := chatLine{ID: randToken(), From: "user", Text: text, At: time.Now().UTC()}
		seal, err := a.chatSeal(proto.ChatBody{ID: l.ID, Text: text})
		if err != nil {
			http.Error(w, "the message could not be encrypted", http.StatusInternalServerError)
			return
		}
		l.Wait = seal == nil
		a.chatAppend(l)
		if l.Wait { // only that somebody is waiting; the text goes out once it can be sealed
			a.sendFrame(proto.Frame{T: proto.TChat, ID: proto.ChatWaiting})
			a.chatSendWaiting() // the key may have come in between
		} else {
			a.sendFrame(proto.Frame{T: proto.TChat, Data: mustJSON(seal)})
		}
		w.WriteHeader(http.StatusNoContent)
	}, true))
}

// panelHeadline is the one-line state shown in the status window, in plain words.
func panelHeadline(state, problem string) (string, string) {
	switch state {
	case "connected":
		return "Connected and protected", "Your administrator can see this computer."
	case "pending":
		return "Waiting for approval", "Your administrator needs to approve this computer in Helm."
	case "connecting", "starting":
		return "Connecting…", awayText(problem)
	}
	if t := awayText(problem); t != "" {
		return "Offline", t
	}
	return "Offline", "It will reconnect by itself."
}
