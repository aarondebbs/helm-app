package server

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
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

	mu    sync.Mutex
	state string // "" until the viewer app used it, then opening, asking, connected, reconnecting, refused or ended
	msg   string
	now   bool // asking: the operator may connect without waiting
	code  bool // asking: Connect now was pressed in the viewer app and needs a fresh code, which only the console can take
}

// note keeps what became of the session, for the console page that opened the viewer. A session without a ticket has none.
func (t *viewerTicket) note(state, msg string, now bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if state == "ended" && (t.state == "refused" || t.state == "ended") { // the first word on why it is over stays
		return
	}
	t.state, t.msg, t.now, t.code = state, msg, now, false
}

func (t *viewerTicket) needCode() {
	if t != nil {
		t.mu.Lock()
		t.code = true
		t.mu.Unlock()
	}
}

// waiting is a session whose PC is asking the person there.
type waiting struct {
	sess    *session
	mayskip atomic.Bool
	used    atomic.Bool
	now     chan struct{}
}

var waitingFor sync.Map // device ID -> *waiting

var viewerTickets sync.Map // ticket -> *viewerTicket, until it is used or expires
var openedViewers sync.Map // ticket -> *viewerTicket, used ones, for the page that asks what became of them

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
		if now.After(v.(*viewerTicket).exp) {
			viewerTickets.Delete(k)
		}
		return true
	})
	openedViewers.Range(func(k, v any) bool {
		if now.After(v.(*viewerTicket).exp.Add(12 * time.Hour)) {
			openedViewers.Delete(k)
		}
		return true
	})
	t := randHex(16)
	viewerTickets.Store(t, &viewerTicket{sess: sess, device: req.Device, viewOnly: req.ViewOnly, exp: now.Add(viewerTicketTTL)})
	s.record(r, "viewer_ticket", req.Device, "")
	writeJSON(w, 200, map[string]any{"ticket": t, "expires": int(viewerTicketTTL.Seconds())})
}

// handleViewerState tells the page that opened Helm Viewer whether the app has arrived and how the session is doing.
func (s *Server) handleViewerState(w http.ResponseWriter, r *http.Request, sess *session) {
	v, ok := openedViewers.Load(r.PathValue("ticket"))
	if !ok {
		writeJSON(w, 200, map[string]any{"state": ""}) // not used yet, or not known
		return
	}
	t := v.(*viewerTicket)
	if t.sess != sess {
		writeErr(w, 404, "no such ticket")
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	writeJSON(w, 200, map[string]any{"state": t.state, "msg": t.msg, "now": t.now, "code": t.code})
}

func viewerFile(name string) bool {
	return name == "Helm-Viewer-Setup.msi" || name == "Helm-Viewer.exe"
}

// handleViewerUpdate tells Helm Viewer about a newer version of itself. It needs no sign-in: the files are public, and the
// viewer checks their signature. A version ahead of this server waits until the server has been updated.
func (s *Server) handleViewerUpdate(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("file")
	if !viewerFile(name) {
		writeErr(w, 400, "no such file")
		return
	}
	f, ok := s.readDistSig(name)
	v, known := s.readDistVersion(name)
	if !ok || !known || !semverNewer(v, r.URL.Query().Get("cur")) || semverNewer(v, s.cfg.Version) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, proto.UpdateInfo{Version: v, URL: "/dl/" + name, SHA256: f.SHA256, Sig: f.Sig})
}

var errNeedCode = errors.New("stepup_required")

// connectNow starts a remote screen without waiting for the person at the PC to answer. It asks for a code entered a moment
// ago, and works only for the administrator who is waiting. A PC set up to always ask refuses it itself as well.
func (s *Server) connectNow(r *http.Request, sess *session, id string) (status int, err error) {
	v, ok := waitingFor.Load(id)
	if !ok || v.(*waiting).sess != sess {
		return 409, errors.New("this PC is not asking anyone at the moment")
	}
	wt := v.(*waiting)
	if !wt.mayskip.Load() {
		return 403, errors.New("this PC is set to always ask the person there")
	}
	if !s.sess.stepUpFresh(sess) {
		return http.StatusPreconditionRequired, errNeedCode
	}
	if !wt.used.Swap(true) {
		s.record(r, "screen_without_answer", id, "")
		close(wt.now)
	}
	return 200, nil
}

func (s *Server) handleConnectNow(w http.ResponseWriter, r *http.Request, sess *session) {
	if sess.Role == "viewer" {
		writeErr(w, 403, "your account is read-only")
		return
	}
	if st, err := s.connectNow(r, sess, r.PathValue("id")); err != nil {
		writeErr(w, st, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleViewerWS is the WebSocket the native viewer connects to with its ticket.
func (s *Server) handleViewerWS(w http.ResponseWriter, r *http.Request) {
	if name := r.URL.Query().Get("resume"); name != "" {
		s.carryOn(w, r, name, nil, true)
		return
	}
	t := strings.TrimSpace(r.URL.Query().Get("ticket"))
	v, ok := viewerTickets.LoadAndDelete(t)
	if !ok || t == "" {
		writeErr(w, 401, "the ticket is not valid; open the viewer again from the console")
		return
	}
	vt := v.(*viewerTicket)
	if time.Now().After(vt.exp) {
		writeErr(w, 401, "the ticket has expired; open the viewer again from the console")
		return
	}
	if !s.sess.valid(vt.sess) {
		writeErr(w, 401, "you have signed out of the console; sign in and open the viewer again")
		return
	}
	openedViewers.Store(t, vt)
	if a := s.hub.online(vt.device); a == nil || !a.approved.Load() {
		vt.note("refused", "The PC is offline or not approved.", false)
		writeErr(w, 409, "device is offline or not approved")
		return
	}
	s.serveChannel(w, withActor(r, vt.sess.User), vt.sess, proto.KindScreen, vt.device, vt.viewOnly, "", vt, nil)
}
