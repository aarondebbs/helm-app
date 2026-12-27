package server

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// The native viewer (the Helm Viewer app) cannot use the console's cookie, so the console hands it a one-time ticket:
// created by a signed-in administrator who has passed the step-up check, valid for 30 seconds, usable once, and good for
// exactly one screen session on one PC.

type viewerTicket struct {
	sess     *session // the sign-in it was made from
	device   string
	viewOnly bool
	exp      time.Time
}

var viewerTickets sync.Map // ticket -> viewerTicket

const viewerTicketTTL = 30 * time.Second

func (s *Server) handleViewerTicket(w http.ResponseWriter, r *http.Request, sess *session) {
	if sess.Role == "viewer" {
		writeErr(w, 403, "your account is read-only")
		return
	}
	if !s.needStepUp(w, sess) {
		return
	}
	var req struct {
		Device   string `json:"device"`
		ViewOnly bool   `json:"viewOnly"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if _, ok := s.st.device(req.Device); !ok {
		writeErr(w, 404, "no such device")
		return
	}
	// forget expired tickets so the map cannot grow
	now := time.Now()
	viewerTickets.Range(func(k, v any) bool {
		if now.After(v.(viewerTicket).exp) {
			viewerTickets.Delete(k)
		}
		return true
	})
	t := randHex(16)
	viewerTickets.Store(t, viewerTicket{sess: sess, device: req.Device, viewOnly: req.ViewOnly, exp: now.Add(viewerTicketTTL)})
	s.record(r, "viewer_ticket", req.Device, "")
	writeJSON(w, 200, map[string]any{"ticket": t, "expires": int(viewerTicketTTL.Seconds())})
}

// handleViewerWS is the WebSocket the native viewer connects to with its ticket.
func (s *Server) handleViewerWS(w http.ResponseWriter, r *http.Request) {
	t := strings.TrimSpace(r.URL.Query().Get("ticket"))
	v, ok := viewerTickets.LoadAndDelete(t)
	if !ok || t == "" {
		writeErr(w, 401, "the ticket is not valid; open the viewer again from the console")
		return
	}
	vt := v.(viewerTicket)
	if time.Now().After(vt.exp) {
		writeErr(w, 401, "the ticket has expired; open the viewer again from the console")
		return
	}
	if !s.sess.valid(vt.sess) {
		writeErr(w, 401, "you have signed out of the console; sign in and open the viewer again")
		return
	}
	if a := s.hub.online(vt.device); a == nil || !a.approved.Load() {
		writeErr(w, 409, "device is offline or not approved")
		return
	}
	s.serveChannel(w, withActor(r, vt.sess.User), vt.sess, proto.KindScreen, vt.device, vt.viewOnly, "")
}
