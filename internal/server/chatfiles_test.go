package server

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

func TestChatFileRoom(t *testing.T) {
	s := newTestServer(t)
	_ = os.MkdirAll(s.chatDir(), 0o700)
	add := func(dev, c string, age time.Duration) string {
		id := strings.Repeat(c, 24)
		p := filepath.Join(s.chatDir(), id)
		_ = os.WriteFile(p, make([]byte, 100), 0o600)
		_ = os.Chtimes(p, time.Now(), time.Now().Add(-age))
		s.chatPut(dev, ChatMsg{From: "user", File: &ChatFile{ChatFile: proto.ChatFile{ID: id, Size: 100}}})
		s.db.update(func(d *dbData) { l := d.Chat[dev]; l[len(l)-1].At = time.Now().Add(-age) })
		return id
	}
	there := func(id string) bool { _, err := os.Stat(filepath.Join(s.chatDir(), id)); return err == nil }
	a, b, c := add("d1", "a", 3*time.Hour), add("d1", "b", 2*time.Hour), add("d1", "c", time.Hour)
	o := add("d2", "d", 5*time.Hour)
	s.chatMakeRoom(250, 1000) // d1 has too much; d2 keeps its older file
	if there(a) || !there(b) || !there(c) || !there(o) {
		t.Fatal("the oldest file of the PC with too much must go, and only that")
	}
	s.db.view(func(d *dbData) {
		if !d.Chat["d1"][0].File.Gone || d.Chat["d1"][1].File.Gone {
			t.Error("the message does not say that its file is gone")
		}
	})
	s.chatMakeRoom(250, 250)
	if there(o) || !there(b) {
		t.Fatal("over all PCs the oldest goes first")
	}
	left := filepath.Join(s.chatDir(), "new-1")
	_ = os.WriteFile(left, []byte("x"), 0o600)
	s.db.update(func(d *dbData) { d.Chat["d1"][1].At = time.Now().Add(-31 * 24 * time.Hour) })
	s.chatPurge()
	if there(b) || !there(c) || !there("new-1") {
		t.Fatal("a file goes with its message; one that is just arriving stays")
	}
}

// A file needs a fresh check, and what is not sealed for the PC's own key goes nowhere.
func TestChatFileStepUp(t *testing.T) {
	s := newTestServer(t)
	key := func() *ecdh.PrivateKey { k, _ := ecdh.P256().GenerateKey(rand.Reader); return k }
	support, pc := key(), key()
	s.db.update(func(d *dbData) { d.ChatKey = &ChatKeyRec{Pub: support.PublicKey().Bytes()} })
	_ = s.st.update(func(d *data) error {
		d.Devices["d1"] = &Device{ID: "d1", Approved: true, Hello: &proto.Hello{ChatFiles: true, ChatKey: pc.PublicKey().Bytes()}}
		d.Devices["old"] = &Device{ID: "old", Approved: true, Hello: &proto.Hello{ChatFiles: true}}
		return nil
	})
	fresh := &session{User: "admin", StepUpUntil: time.Now().Add(time.Minute)}
	body := func(to *ecdh.PrivateKey) string {
		m, _ := proto.SealChat(proto.SealToPC, support, to.PublicKey().Bytes(), proto.ChatBody{ID: "1"})
		return string(proto.FrameChatFile(m, make([]byte, 50)))
	}
	for _, c := range []struct {
		dev, body string
		sess      *session
		want      int
	}{{"d1", body(pc), &session{}, 428}, {"d1", body(pc), fresh, 200}, {"d1", body(key()), fresh, 409}, {"d1", "MZprogram", fresh, 400}, {"old", body(pc), fresh, 409}, {"none", body(pc), fresh, 404}} {
		r := httptest.NewRequest("POST", "/x", strings.NewReader(c.body))
		r.SetPathValue("id", c.dev)
		w := httptest.NewRecorder()
		s.handleChatFileSend(w, r, c.sess)
		if w.Code != c.want {
			t.Errorf("%s: %d %s, want %d", c.dev, w.Code, w.Body, c.want)
		}
	}
	if l, _ := os.ReadDir(s.chatDir()); len(l) != 1 {
		t.Errorf("%d files kept, want the one that was sent", len(l))
	}
}

// Agents from before the encryption can still write; a new one never gets anything readable to an alert or the server.
func TestChatFromUser(t *testing.T) {
	s := newTestServer(t)
	dev := Device{ID: "d1", Name: "PC", Approved: true}
	s.chatFromUser(dev, proto.Frame{Msg: "from an old agent"})
	s.chatFromUser(dev, proto.Frame{Data: []byte(`{"v":1}`), Msg: "broken"})
	pc, _ := ecdh.P256().GenerateKey(rand.Reader)
	support, _ := ecdh.P256().GenerateKey(rand.Reader)
	m, _ := proto.SealChat(proto.SealToSupport, pc, support.PublicKey().Bytes(), proto.ChatBody{ID: "1", Text: "sealed"})
	b, _ := json.Marshal(m)
	s.chatFromUser(dev, proto.Frame{Data: b})
	s.db.view(func(d *dbData) {
		l := d.Chat["d1"]
		if len(l) != 2 || l[0].Text != "from an old agent" || l[1].Text != "" || l[1].Seal == nil {
			t.Fatalf("stored: %+v", l)
		}
	})
	for range 12 {
		s.chatWaiting(Device{ID: "d3"})
	}
	if !chatAllowed("d3") {
		t.Error("the messages that waited are turned away, because their notices used up the limit")
	}
}
