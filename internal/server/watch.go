package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"helm/internal/netscan"
)

// Watched devices: routers, printers, storage boxes and web pages that have no Helm agent. A PC on the same network (or
// the Helm server) checks every few minutes whether they answer.

// Watch is one watched device.
type Watch struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Host     string    `json:"host"`
	Kind     string    `json:"kind"` // any | port | web
	Port     int       `json:"port,omitempty"`
	URL      string    `json:"url,omitempty"`
	Source   string    `json:"source"` // "server" or a device id
	EveryMin int       `json:"everyMin"`
	Severity string    `json:"severity"`
	Enabled  bool      `json:"enabled"`
	Created  time.Time `json:"created"`

	State   string    `json:"state"` // "" (not checked yet) | up | down | unknown (the PC that checks it is away)
	Since   time.Time `json:"since,omitzero"`
	Checked time.Time `json:"checked,omitzero"`
	Ms      int       `json:"ms"`
	Fails   int       `json:"fails"`
	Err     string    `json:"err,omitempty"`
}

const (
	maxWatches = 100
	watchFails = 2 // one lost answer is no outage
)

func (w *Watch) where() string {
	switch w.Kind {
	case "web":
		return w.URL
	case "port":
		return fmt.Sprintf("%s, port %d", w.Host, w.Port)
	}
	return w.Host
}

func (w *Watch) target() netscan.Target {
	return netscan.Target{ID: w.ID, Host: w.Host, Kind: w.Kind, Port: w.Port, URL: w.URL}
}

// note takes the result of one check and reports whether the state changed.
func (w *Watch) note(r netscan.CheckResult, now time.Time) bool {
	w.Checked, w.Ms, w.Err = now, r.Ms, clip(cleanLine(r.Err), 200)
	next := "up"
	if r.Up {
		w.Fails = 0
	} else {
		w.Fails++
		if next = "down"; w.Fails < watchFails {
			return false // look again before saying so
		}
	}
	if w.State == next {
		return false
	}
	w.State, w.Since = next, now
	return true
}

func (w *Watch) lost(now time.Time) bool {
	if w.State == "unknown" {
		return false
	}
	w.State, w.Since, w.Fails, w.Err = "unknown", now, 0, ""
	return true
}

// runWatches checks everything that is due. It runs every 30 seconds.
func (s *Server) runWatches() {
	s.checkWatches(func(w *Watch, now time.Time) bool {
		every := time.Duration(w.EveryMin) * time.Minute
		if w.Fails > 0 && w.State != "down" { // it just missed one: do not wait minutes to be sure
			every = 30 * time.Second
		}
		return now.Sub(w.Checked) >= every-5*time.Second
	})
}

func (s *Server) checkWatches(due func(w *Watch, now time.Time) bool) {
	if !s.watchMu.TryLock() {
		return // the last round is still waiting for an answer
	}
	defer s.watchMu.Unlock()
	now := time.Now().UTC()
	by := map[string][]netscan.Target{}
	s.db.view(func(d *dbData) {
		for _, w := range d.Watches {
			if w.Enabled && due(w, now) {
				by[w.Source] = append(by[w.Source], w.target())
			}
		}
	})
	if len(by) == 0 {
		return
	}
	done := make(chan struct{}, len(by))
	for src, ts := range by {
		go func() {
			defer func() { done <- struct{}{} }()
			res, ok := s.checkFrom(src, ts)
			s.storeChecks(src, ts, res, ok)
		}()
	}
	for range by {
		<-done
	}
}

// checkFrom runs the checks on a PC or on the server. It returns false when the PC could not do it.
func (s *Server) checkFrom(src string, ts []netscan.Target) ([]netscan.CheckResult, bool) {
	if src == "server" {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		return netscan.Check(ctx, ts), true
	}
	args, _ := json.Marshal(map[string]any{"targets": ts})
	j, err := s.hub.dispatch(src, "net.check", args, "watch")
	if err != nil {
		return nil, false
	}
	id := j.ID
	j = s.hub.wait(id, 50*time.Second)
	s.hub.forget(id)
	if j == nil || j.Status != "ok" {
		return nil, false
	}
	var out []netscan.CheckResult
	if json.Unmarshal(j.Data, &out) != nil {
		return nil, false
	}
	return out, true
}

func (s *Server) storeChecks(src string, ts []netscan.Target, res []netscan.CheckResult, ok bool) {
	asked, got := map[string]netscan.Target{}, map[string]netscan.CheckResult{}
	for _, t := range ts {
		asked[t.ID] = t
	}
	for _, r := range res {
		got[r.ID] = r
	}
	now := time.Now().UTC()
	changed := false
	apply := func(d *dbData) {
		for _, w := range d.Watches {
			if t, was := asked[w.ID]; !was || t != w.target() || w.Source != src {
				continue // edited meanwhile
			}
			if r, has := got[w.ID]; ok && has {
				changed = w.note(r, now) || changed
			} else {
				changed = w.lost(now) || changed
			}
		}
	}
	s.db.later(apply)
	if changed {
		s.db.update(func(*dbData) {})
	}
}

func (s *Server) watchConditions(now time.Time) []cond {
	var out []cond
	s.db.view(func(d *dbData) {
		for _, w := range d.Watches {
			if w.Enabled && w.State == "down" {
				det := "No answer from " + w.where() + "."
				if w.Err != "" && w.Err != "no answer" {
					det = strings.ToUpper(w.Err[:1]) + w.Err[1:] + " (" + w.where() + ")."
				}
				out = append(out, cond{RuleWatch, "watch:" + w.ID, "", w.Name, w.Severity, w.Name + " does not answer", det})
			}
		}
	})
	return out
}

// keepUnknown lists open alerts about devices that cannot be checked right now: not knowing is no reason to call them solved.
func (d *dbData) keepUnknown() map[string]bool {
	out := map[string]bool{}
	for _, w := range d.Watches {
		if w.Enabled && w.State == "unknown" {
			out["watch:"+w.ID] = true
		}
	}
	return out
}

// ---- API ----

func (s *Server) handleWatches(w http.ResponseWriter, r *http.Request, sess *session) {
	out := []Watch{}
	s.db.view(func(d *dbData) {
		for _, x := range d.Watches {
			out = append(out, *x)
		}
	})
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	writeJSON(w, 200, map[string]any{"watches": out, "max": maxWatches})
}

func (s *Server) handleWatchSave(w http.ResponseWriter, r *http.Request, sess *session) {
	var req Watch
	if !readJSON(w, r, &req) {
		return
	}
	req.Name, req.Host, req.URL = strings.TrimSpace(req.Name), strings.TrimSpace(req.Host), strings.TrimSpace(req.URL)
	if req.Name == "" || len(req.Name) > 80 {
		writeErr(w, 400, "give it a name (up to 80 characters)")
		return
	}
	if req.Kind != "port" {
		req.Port = 0
	}
	if req.Kind == "web" {
		req.Host = ""
	} else {
		req.URL = ""
	}
	if err := netscan.ValidTarget(req.target()); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.EveryMin < 1 || req.EveryMin > 1440 {
		writeErr(w, 400, "check it every 1 to 1440 minutes")
		return
	}
	switch req.Severity {
	case "info", "warning", "critical":
	default:
		req.Severity = "warning"
	}
	if req.Source != "server" {
		if d, ok := s.st.device(req.Source); !ok || !d.Approved {
			writeErr(w, 400, "choose the PC that checks it")
			return
		}
	}
	id := r.PathValue("id")
	var saved Watch
	msg := "no such watched device"
	s.db.update(func(d *dbData) {
		if id == "" {
			if len(d.Watches) >= maxWatches {
				msg = fmt.Sprintf("the limit is %d watched devices", maxWatches)
				return
			}
			n := Watch{ID: randHex(6), Created: time.Now().UTC()}
			d.Watches = append(d.Watches, &n)
			id = n.ID
		}
		for i, x := range d.Watches {
			if x.ID != id {
				continue
			}
			n := *x
			n.Name, n.Host, n.Kind, n.Port, n.URL, n.Source, n.EveryMin, n.Severity, n.Enabled = req.Name, req.Host, req.Kind, req.Port, req.URL, req.Source, req.EveryMin, req.Severity, req.Enabled
			if n.target() != x.target() || n.Source != x.Source || !n.Enabled { // something else now: start over
				n.State, n.Since, n.Checked, n.Ms, n.Fails, n.Err = "", time.Time{}, time.Time{}, 0, 0, ""
			}
			d.Watches[i], saved = &n, n
		}
	})
	if saved.ID == "" {
		writeErr(w, 400, msg)
		return
	}
	s.record(r, "watch_saved", "", saved.Name)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.checkWatches(func(w *Watch, _ time.Time) bool { return w.ID == saved.ID })
	}()
	writeJSON(w, 200, saved)
}

func (s *Server) handleWatchDelete(w http.ResponseWriter, r *http.Request, sess *session) {
	id, name := r.PathValue("id"), ""
	s.db.update(func(d *dbData) {
		for i, x := range d.Watches {
			if x.ID == id {
				name = x.Name
				d.Watches = append(append([]*Watch{}, d.Watches[:i]...), d.Watches[i+1:]...)
				return
			}
		}
	})
	if name == "" {
		writeErr(w, 404, "no such watched device")
		return
	}
	s.record(r, "watch_deleted", "", name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleWatchCheck checks one device now and waits for the answer.
func (s *Server) handleWatchCheck(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	s.checkWatches(func(w *Watch, _ time.Time) bool { return w.ID == id })
	s.db.view(func(d *dbData) {
		for _, x := range d.Watches {
			if x.ID == id {
				writeJSON(w, 200, *x)
				return
			}
		}
		writeErr(w, 404, "no such watched device")
	})
}
