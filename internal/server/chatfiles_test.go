package server

import (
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
		s.chatAddFile(dev, "user", "", &ChatFile{ChatFile: proto.ChatFile{ID: id, Name: "f", Size: 100}})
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

// A picture goes out at once; anything else needs a fresh check, and an old agent gets neither.
func TestChatFileStepUp(t *testing.T) {
	s := newTestServer(t)
	_ = s.st.update(func(d *data) error {
		d.Devices["d1"] = &Device{ID: "d1", Approved: true, Hello: &proto.Hello{ChatFiles: true}}
		d.Devices["old"] = &Device{ID: "old", Approved: true, Hello: &proto.Hello{}}
		return nil
	})
	fresh := &session{User: "admin", StepUpUntil: time.Now().Add(time.Minute)}
	const png = "\x89PNG\r\n\x1a\nrest"
	for _, c := range []struct {
		dev, body string
		sess      *session
		want      int
	}{{"d1", png, &session{}, 200}, {"d1", "MZprogram", &session{}, 428}, {"d1", "MZprogram", fresh, 200}, {"old", png, fresh, 409}, {"none", png, fresh, 404}} {
		r := httptest.NewRequest("POST", "/x?name=setup.exe", strings.NewReader(c.body))
		r.SetPathValue("id", c.dev)
		w := httptest.NewRecorder()
		s.handleChatFileSend(w, r, c.sess)
		if w.Code != c.want {
			t.Errorf("%s %.4q: %d %s, want %d", c.dev, c.body, w.Code, w.Body, c.want)
		}
	}
	if l, _ := os.ReadDir(s.chatDir()); len(l) != 2 {
		t.Errorf("%d files kept, want the two that were sent", len(l))
	}
}
