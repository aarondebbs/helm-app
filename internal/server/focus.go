package server

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// The status bar on a PC's page names the app in use there. The console asks every few seconds while the page is open, and the
// PC looks only while it is asked. The answer goes to the page and is kept nowhere. The activity log says who looked.

// focusLookGap is how long a page must have been closed before opening it counts as a new look.
const focusLookGap = 10 * time.Minute

// focusLooks remembers who is looking at which PC.
type focusLooks struct {
	mu sync.Mutex
	m  map[string]time.Time
}

// fresh notes a question and says whether it starts a new look.
func (f *focusLooks) fresh(user, device string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]time.Time{}
	}
	for k, t := range f.m {
		if now.Sub(t) > focusLookGap {
			delete(f.m, k)
		}
	}
	k := user + "\x00" + device
	_, on := f.m[k]
	f.m[k] = now
	return !on
}

func (s *Server) handleFocus(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	j, err := s.hub.dispatch(id, "focus.get", nil, sess.User)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	jid := j.ID
	j = s.hub.wait(jid, commands["focus.get"].Timeout+time.Second)
	s.hub.forget(jid)
	if j == nil || j.Status != "ok" {
		msg := "the PC did not answer"
		if j != nil && j.Err != "" {
			msg = clip(j.Err, 200)
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	var f struct {
		App    string `json:"app"`
		Secure bool   `json:"secure"`
	}
	if json.Unmarshal(j.Data, &f) != nil {
		writeErr(w, http.StatusBadGateway, "the PC sent something unreadable")
		return
	}
	f.App = clip(f.App, 400)
	if s.looks.fresh(sess.User, id, time.Now()) {
		s.record(r, "app_in_use", id, "")
	}
	writeJSON(w, 200, f)
}
