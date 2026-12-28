package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

const (
	chatKeep    = 30 * 24 * time.Hour
	chatMaxText = 2000
	chatMaxMsgs = 500
)

// ChatMsg is one line of the conversation with the person at a PC.
type ChatMsg struct {
	ID   string          `json:"id"`
	At   time.Time       `json:"at"`
	From string          `json:"from"`           // "admin" or "user"
	Text string          `json:"text,omitempty"` // only from before the chats were encrypted
	Seal *proto.ChatSeal `json:"seal,omitempty"` // what was written; the server cannot open it
	Read bool            `json:"read,omitempty"` // a message from the user that an administrator has opened
	Sent bool            `json:"sent,omitempty"` // an administrator's message that reached the PC
	File *ChatFile       `json:"file,omitempty"`
}

var (
	chatTyping sync.Map // device id -> time.Time the person at the PC was last seen writing
	chatRate   sync.Map // device id -> []time.Time of recent messages from the PC
	chatRateMu sync.Mutex
)

func cleanChat(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 32 && r != 127 {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > chatMaxText {
		s = string(r[:chatMaxText])
	}
	return s
}

func (s *Server) chatPut(devID string, m ChatMsg) ChatMsg {
	if m.From == "user" {
		chatTyping.Delete(devID)
	}
	m.ID, m.At = randHex(8), time.Now().UTC()
	s.db.update(func(d *dbData) {
		if d.Chat == nil {
			d.Chat = map[string][]ChatMsg{}
		}
		l := append(d.Chat[devID], m)
		if len(l) > chatMaxMsgs {
			l = l[len(l)-chatMaxMsgs:]
		}
		d.Chat[devID] = l
	})
	return m
}

// chatFromUser stores a message from a PC and tells the administrator. A PC may send at most 10 a minute. Agents from
// before the encryption send plain text; the console marks that.
func (s *Server) chatFromUser(dev Device, f proto.Frame) {
	m := ChatMsg{From: "user"}
	if len(f.Data) > 0 {
		var seal proto.ChatSeal
		if len(f.Data) > proto.ChatSealMax || json.Unmarshal(f.Data, &seal) != nil || !chatSealFromPC(&seal) {
			return
		}
		m.Seal = &seal
	} else if m.Text = cleanChat(f.Msg); m.Text == "" {
		return
	}
	if !chatAllowed(dev.ID) {
		return
	}
	s.chatPut(dev.ID, m)
	s.chatAlert(dev.Name + " sent a chat message")
}

// chatWaiting tells the administrator that somebody has written, but that the PC cannot send it before there is a key.
func (s *Server) chatWaiting(dev Device) {
	if s.chatKey() == nil && chatAllowed(dev.ID+" waiting") { // counted apart, so that the messages still fit
		s.chatAlert(dev.Name + " wants to chat. Open the Inbox once to set up the chat key; the message arrives right after.")
	}
}

// chatAlert never carries what was written: alerts leave Helm by Telegram, e-mail and push.
func (s *Server) chatAlert(what string) {
	if s.db.settings().Rules[RuleChat] {
		s.notify("💬 " + what)
	}
}

// chatAllowed counts one message from a PC and says whether it is within the limit.
func chatAllowed(devID string) bool {
	chatRateMu.Lock()
	defer chatRateMu.Unlock()
	now := time.Now()
	var recent []time.Time
	if v, ok := chatRate.Load(devID); ok {
		for _, t := range v.([]time.Time) {
			if now.Sub(t) < time.Minute {
				recent = append(recent, t)
			}
		}
	}
	if len(recent) >= 10 {
		return false
	}
	chatRate.Store(devID, append(recent, now))
	return true
}

// chatFlush delivers administrator messages to PCs that are online and approved.
func (s *Server) chatFlush() {
	type pending struct {
		dev string
		f   proto.Frame
	}
	var todo []pending
	s.db.view(func(d *dbData) {
		for dev, l := range d.Chat {
			for _, m := range l {
				if m.From == "admin" && !m.Sent {
					f := proto.Frame{T: proto.TChat, ID: m.ID}
					switch {
					case m.Seal == nil: // still waiting from before the encryption
						f.Msg = m.Text
						if m.File != nil {
							f.Data, _ = json.Marshal(m.File.ChatFile)
						}
					case m.File != nil:
						f.Data, _ = json.Marshal(proto.ChatPush{Seal: m.Seal, File: m.File.ID})
					default:
						f.Data, _ = json.Marshal(proto.ChatPush{Seal: m.Seal})
					}
					todo = append(todo, pending{dev, f})
				}
			}
		}
	})
	if len(todo) == 0 {
		return
	}
	online := s.hub.onlineIDs()
	var done = map[string]bool{}
	for _, p := range todo {
		a := online[p.dev]
		if a == nil || !a.approved.Load() {
			continue
		}
		if a.send(p.f) == nil {
			done[p.f.ID] = true
		}
	}
	if len(done) == 0 {
		return
	}
	s.db.update(func(d *dbData) {
		for dev, l := range d.Chat {
			for i := range l {
				if done[l[i].ID] {
					d.Chat[dev][i].Sent = true
				}
			}
		}
	})
}

func (s *Server) chatPurge() {
	cut := time.Now().Add(-chatKeep)
	s.db.change(func(d *dbData) (changed bool) {
		for dev, l := range d.Chat {
			keep := l[:0:0]
			for _, m := range l {
				if m.At.After(cut) {
					keep = append(keep, m)
				}
			}
			changed = changed || len(keep) != len(l)
			if len(keep) == 0 {
				delete(d.Chat, dev)
			} else {
				d.Chat[dev] = keep
			}
		}
		return changed
	})
	s.chatSweepFiles()
}

type chatConv struct {
	DeviceID string   `json:"deviceId"`
	Name     string   `json:"name"`
	Online   bool     `json:"online"`
	Last     *ChatMsg `json:"last,omitempty"`
	Unread   int      `json:"unread"`
}

func (s *Server) handleChatInbox(w http.ResponseWriter, r *http.Request, sess *session) {
	online := s.hub.onlineIDs()
	out := []chatConv{}
	total := 0
	s.db.view(func(d *dbData) {
		for _, dev := range s.st.devices() {
			l := d.Chat[dev.ID]
			if len(l) == 0 {
				continue
			}
			c := chatConv{DeviceID: dev.ID, Name: dev.Name, Online: online[dev.ID] != nil}
			last := l[len(l)-1]
			c.Last = &last
			for _, m := range l {
				if m.From == "user" && !m.Read {
					c.Unread++
				}
			}
			total += c.Unread
			out = append(out, c)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Last.At.After(out[j].Last.At) })
	writeJSON(w, 200, map[string]any{"conversations": out, "unread": total})
}

func (s *Server) handleChatGet(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	dev, ok := s.st.device(id)
	if !ok {
		writeErr(w, 404, "no such device")
		return
	}
	var msgs []ChatMsg
	news := false
	s.db.change(func(d *dbData) (changed bool) {
		l := d.Chat[id]
		for i := range l {
			if l[i].From == "user" && !l[i].Read {
				l[i].Read, changed = true, true
			}
		}
		news = changed
		msgs = append(msgs, l...)
		return changed
	})
	if msgs == nil {
		msgs = []ChatMsg{}
	}
	var pcKey, supKey []byte
	if dev.Hello != nil {
		pcKey = dev.Hello.ChatKey
	}
	if k := s.chatKey(); k != nil {
		supKey = k.Pub
	}
	a := s.hub.online(id)
	if news && a != nil { // the window on the PC shows "Seen"
		_ = a.send(proto.Frame{T: proto.TChat, ID: proto.ChatSeen})
	}
	writeJSON(w, 200, map[string]any{"messages": msgs, "online": a != nil, "typing": a != nil && chatIsTyping(id), "maxFile": int64(chatMaxFile), "pcKey": pcKey, "supportKey": supKey})
}

// chatName is how somebody at the console appears to the person at a PC: the full name from My account, else the user
// name, unless that is only the usual "admin".
func (s *Server) chatName(user string) string {
	if a := s.st.account(user); a != nil && a.FullName != "" {
		return a.FullName
	}
	if strings.EqualFold(user, "admin") {
		return ""
	}
	return user
}

func chatIsTyping(id string) bool {
	t, ok := chatTyping.Load(id)
	return ok && time.Since(t.(time.Time)) < proto.ChatTypingFor
}

// handleChatTyping tells the PC who of support is writing. It carries nothing of the text, and nothing is stored.
func (s *Server) handleChatTyping(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	if dev, ok := s.st.device(id); !ok || !dev.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	if a := s.hub.online(id); a != nil {
		_ = a.send(proto.Frame{T: proto.TTyping, Msg: s.chatName(sess.User)})
	}
	writeJSON(w, 200, map[string]any{})
}

func (s *Server) handleChatSend(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	dev, ok := s.st.device(id)
	if !ok || !dev.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	var req struct{ Seal *proto.ChatSeal }
	if !readJSON(w, r, &req) {
		return
	}
	if e := s.chatSealOK(dev, req.Seal); e != "" {
		writeErr(w, 409, e)
		return
	}
	m := s.chatPut(id, ChatMsg{From: "admin", Seal: req.Seal})
	s.record(r, "chat_sent", id, "")
	go s.chatFlush()
	writeJSON(w, 200, m)
}

// chatSeen records that the person at the PC has opened the conversation: delivered administrator messages show as seen.
func (s *Server) chatSeen(id string) {
	s.db.change(func(d *dbData) (changed bool) {
		l := d.Chat[id]
		for i := range l {
			if l[i].From == "admin" && l[i].Sent && !l[i].Read {
				l[i].Read, changed = true, true
			}
		}
		return changed
	})
}
