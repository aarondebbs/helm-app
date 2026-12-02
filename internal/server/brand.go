package server

import (
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// Brand holds the console's brand colour. The name and logo fields are no longer used: the console is always Helm Cloud.
type Brand struct {
	Name string `json:"name,omitempty"`
	Logo string `json:"logo,omitempty"` // PNG as a data URL, at most 64 KB
	// Accent is the brand colour (#rrggbb) the agents wear; AccentKey is the console's matching accent name.
	// PCs inherit the name, logo and colour from here, so the console and the agents always match.
	Accent    string `json:"accent,omitempty"`
	AccentKey string `json:"accentKey,omitempty"`
}

var reAccentKey = regexp.MustCompile(`^[a-z]{0,20}$`)

// checkPNGLogo validates a PNG data URL; an empty string is fine (no logo).
func checkPNGLogo(logo string) error {
	if logo == "" {
		return nil
	}
	raw, ok := strings.CutPrefix(logo, logoPrefix)
	if !ok || len(logo) > 90000 {
		return errors.New("the logo must be a PNG of at most 64 KB")
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(b) < 8 || string(b[:8]) != "\x89PNG\r\n\x1a\n" {
		return errors.New("the logo must be a PNG of at most 64 KB")
	}
	return nil
}

func (s *Server) handleBrandPut(w http.ResponseWriter, r *http.Request, sess *session) {
	if sess.Role == "viewer" {
		writeErr(w, 403, "not allowed")
		return
	}
	var req Brand
	if !readJSON(w, r, &req) {
		return
	}
	// Only the colour can be set: the console is always Helm Cloud, with its own mark.
	req.Name, req.Logo = "", ""
	if (req.Accent != "" && !reAccent.MatchString(req.Accent)) || !reAccentKey.MatchString(req.AccentKey) {
		writeErr(w, 400, "the brand colour is not valid")
		return
	}
	s.db.update(func(d *dbData) { d.Settings.Brand = req })
	s.pushConfigs(r)
	writeJSON(w, 200, map[string]any{"accent": req.Accent, "accentKey": req.AccentKey})
}

var reMakerKey = regexp.MustCompile(`^[a-z0-9][a-z0-9 .+-]{0,29}$`)

// handleMakerLogos returns the logos you uploaded for PC makers (Dell, Lenovo, Raspberry Pi...) and systems (Windows...).
func (s *Server) handleMakerLogos(w http.ResponseWriter, r *http.Request, sess *session) {
	m := s.db.settings().MakerLogos
	if m == nil {
		m = map[string]string{}
	}
	writeJSON(w, 200, m)
}

// handleMakerLogoPut sets or (with an empty logo) removes one logo. Helm ships no third-party logos; these are yours.
func (s *Server) handleMakerLogoPut(w http.ResponseWriter, r *http.Request, sess *session) {
	if sess.Role == "viewer" {
		writeErr(w, 403, "not allowed")
		return
	}
	var req struct{ Key, Logo string }
	if !readJSON(w, r, &req) {
		return
	}
	req.Key = strings.ToLower(strings.TrimSpace(req.Key))
	if !reMakerKey.MatchString(req.Key) {
		writeErr(w, 400, "the name must be 1 to 30 letters, numbers or spaces")
		return
	}
	if err := checkPNGLogo(req.Logo); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	full := false
	s.db.update(func(d *dbData) {
		if d.Settings.MakerLogos == nil {
			d.Settings.MakerLogos = map[string]string{}
		}
		if req.Logo == "" {
			delete(d.Settings.MakerLogos, req.Key)
		} else if _, had := d.Settings.MakerLogos[req.Key]; had || len(d.Settings.MakerLogos) < 40 {
			d.Settings.MakerLogos[req.Key] = req.Logo
		} else {
			full = true
		}
	})
	if full {
		writeErr(w, 400, "up to 40 logos can be stored")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
