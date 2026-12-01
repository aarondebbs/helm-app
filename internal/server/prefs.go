package server

import (
	"encoding/json"
	"net/http"
)

// Per-user console preferences (the dashboard layout, the chosen look). They live on the server so they follow a person
// to any browser. Only known keys are stored, and each value is capped, so this cannot be used as free storage.

var prefKeys = map[string]int{"dashboard": 8 << 10, "dashboards": 32 << 10, "look": 2 << 10}

func (s *Server) handlePrefsGet(w http.ResponseWriter, r *http.Request, sess *session) {
	out := map[string]json.RawMessage{}
	s.db.view(func(d *dbData) {
		for k, v := range d.Prefs[sess.User] {
			out[k] = v
		}
	})
	writeJSON(w, 200, out)
}

// handlePrefsPut merges the given keys into the user's preferences; a null value removes a key (back to the default).
func (s *Server) handlePrefsPut(w http.ResponseWriter, r *http.Request, sess *session) {
	var in map[string]json.RawMessage
	if !readJSON(w, r, &in) {
		return
	}
	for k, v := range in {
		limit, ok := prefKeys[k]
		if !ok {
			writeErr(w, 400, "unknown setting "+k)
			return
		}
		if len(v) > limit || !json.Valid(v) {
			writeErr(w, 400, "the "+k+" setting is too large or not valid")
			return
		}
	}
	s.db.update(func(d *dbData) {
		if d.Prefs == nil {
			d.Prefs = map[string]map[string]json.RawMessage{}
		}
		m := d.Prefs[sess.User]
		if m == nil {
			m = map[string]json.RawMessage{}
			d.Prefs[sess.User] = m
		}
		for k, v := range in {
			if string(v) == "null" {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
	})
	writeJSON(w, 200, map[string]bool{"ok": true})
}
