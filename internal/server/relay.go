package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

const signedOutMsg = "This session has ended because you were signed out."

const pcGoneMsg = "The PC ended the session. Someone may have clicked the red banner on it, or the PC restarted, went to sleep or lost its connection."

var activeSessions sync.Map // deviceID+kind -> struct{}

func sendStatus(c *ws.Conn, t, msg string) {
	b, _ := json.Marshal(map[string]string{"t": t, "msg": msg})
	_ = c.WriteMessage(ws.OpText, b)
}

// handleUIChannel pairs a browser WebSocket with an agent data channel
// (remote screen or terminal).
func (s *Server) handleUIChannel(w http.ResponseWriter, r *http.Request) {
	sess := s.sessionFor(r)
	q := r.URL.Query()
	if sess == nil {
		if q.Get("resume") != "" && r.Header.Get("Origin") != "" && sameOrigin(r) {
			s.carryOn(w, r, q.Get("resume"), nil, false) // tells the page why it cannot go on
			return
		}
		writeErr(w, 401, "not signed in")
		return
	}
	if sess.Role == "viewer" {
		writeErr(w, 403, "your account is read-only")
		return
	}
	if r.Header.Get("Origin") == "" || !sameOrigin(r) || !ctEq(q.Get("csrf"), sess.CSRF) {
		writeErr(w, 403, "bad origin or CSRF token")
		return
	}
	if name := q.Get("resume"); name != "" { // a session that was allowed before and broke off: no new code
		s.carryOn(w, r, name, sess, false)
		return
	}
	if !s.needStepUp(w, sess) {
		return
	}
	kind, device := q.Get("kind"), q.Get("device")
	if kind != proto.KindScreen && kind != proto.KindTerminal {
		writeErr(w, 400, "bad kind")
		return
	}
	if _, ok := s.st.device(device); !ok {
		writeErr(w, 404, "no such device")
		return
	}
	if a := s.hub.online(device); a == nil || !a.approved.Load() {
		writeErr(w, 409, "device is offline or not approved")
		return
	}
	s.serveChannel(w, withActor(r, sess.User), sess, kind, device, q.Get("viewOnly") == "1", q.Get("shell"), nil, nil)
}

// howEnded is what ended one stretch of a session.
type howEnded int

const (
	operatorLeft howEnded = iota // closed on purpose by the administrator
	operatorLost                 // their connection broke
	operatorOut                  // signed out
	movedOn                      // the administrator came back with a new connection, which takes over
	pcEnded                      // the person at the PC, or the PC itself, ended it
	pcLost                       // the PC's connection broke, or it asks to be opened again
)

// serveChannel pairs an operator's WebSocket (the browser, or the native viewer after a ticket check) with an agent data
// channel and relays between them until either side ends. A remote screen goes on after a break, see carryon.go; k is the
// session to go on with, or nil for a new one.
func (s *Server) serveChannel(w http.ResponseWriter, r *http.Request, sess *session, kind, device string, viewOnly bool, shell string, tk *viewerTicket, k *keptScreen) {
	key := device + "/" + kind
	if _, busy := activeSessions.LoadOrStore(key, struct{}{}); busy {
		if k == nil {
			tk.note("refused", "Another "+kind+" session is open on this PC. Close it first.", false)
		}
		writeErr(w, 409, "a "+kind+" session is already open for this device")
		return
	}
	resumed := k != nil
	var stop chan struct{} // the administrator came back over another connection
	if resumed {
		var done chan struct{}
		stop, done = k.run()
		defer func() { close(done) }() // the last thing that happens here
	} else if kind == proto.KindScreen {
		k = &keptScreen{name: randHex(16), pc: randHex(16), sess: sess, device: device, viewOnly: viewOnly, tk: tk}
		var done chan struct{}
		stop, done = k.run()
		defer func() { close(done) }()
	}
	defer activeSessions.Delete(key)

	c, err := ws.Upgrade(w, r, nil)
	if err != nil {
		if resumed {
			s.broke(k)
		}
		return
	}
	c.SetReadLimit(256 << 10)
	c.SetIdleTimeout(3 * time.Minute)
	c.KeepAlive(25 * time.Second)
	if kind == proto.KindScreen { // a dead connection is noticed soon, by both sides
		c.SetIdleTimeout(45 * time.Second)
		c.KeepAlive(5 * time.Second)
		if tk == nil { // a page does not see pings
			go func() {
				t := time.NewTicker(5 * time.Second)
				defer t.Stop()
				for {
					select {
					case <-c.Done():
						return
					case <-t.C:
						_ = c.WriteText(`{"t":"alive"}`)
					}
				}
			}()
		}
	}
	defer c.Close(ws.CloseNormal, "")

	// signing out, or losing the account, ends what is open
	out := make(chan struct{})
	detach, ok := s.sess.attach(sess, func() { close(out) })
	if !ok {
		sendStatus(c, "error", signedOutMsg)
		return
	}
	defer detach()

	args := proto.OpenArgs{ViewOnly: viewOnly}
	if kind == proto.KindTerminal {
		args.Shell = shell
	}
	if k != nil {
		args.Keep = k.pc
		var leave func()
		args.ICE, leave = s.short.admit()
		defer leave()
		if len(args.ICE) > 0 {
			b, _ := json.Marshal(map[string]any{"t": "ice", "ice": args.ICE})
			_ = c.WriteMessage(ws.OpText, b)
		}
	}
	// The operator's side is read from the start, so that a closed tab or window ends the wait as well.
	in := make(chan []byte, 64) // what arrives before the PC has answered waits here
	left := make(chan struct{})
	onPurpose := false          // set before left is closed: they closed it, it did not break
	gone := make(chan struct{}) // the operator closed the session, or was signed out
	over := make(chan struct{}) // this function has returned
	var away atomic.Bool        // the PC is being opened again: what is typed meanwhile must not arrive later
	defer close(over)
	go func() {
		defer close(left)
		for {
			op, d, err := c.ReadMessage()
			if err != nil {
				var ce *ws.CloseError
				onPurpose = errors.As(err, &ce)
				return
			}
			if op != ws.OpText {
				continue
			}
			if string(d) == `{"t":"now"}` { // Connect now, pressed in Helm Viewer
				if _, err := s.connectNow(r, sess, device); errors.Is(err, errNeedCode) {
					tk.needCode()
					_ = c.WriteMessage(ws.OpText, []byte(`{"t":"needcode"}`))
				}
				continue
			}
			if away.Load() {
				continue
			}
			select {
			case in <- d:
			case <-over:
				return
			}
		}
	}()
	go func() {
		defer close(gone)
		select {
		case <-left:
		case <-out:
		case <-stop:
		case <-over:
		}
	}()

	unasked := ""
	open := func(again bool) (*ws.Conn, error) {
		wt := &waiting{sess: sess, now: make(chan struct{})}
		defer func() {
			waitingFor.CompareAndDelete(device, wt)
			if wt.used.Load() {
				unasked = " connected without waiting for an answer"
			}
		}()
		op := opener{gaveUp: gone, now: wt.now, asking: func(mayskip bool) {
			wt.mayskip.Store(mayskip)
			waitingFor.Store(device, wt)
			tk.note("asking", "", mayskip)
			sendStatus(c, "status", "Asking the person at the PC to allow this…")
			b, _ := json.Marshal(map[string]any{"t": "asking", "now": mayskip})
			_ = c.WriteMessage(ws.OpText, b)
		}}
		if again {
			return s.openAgain(k, op, args.ICE)
		}
		return s.hub.openChannelWith(device, kind, args, 95*time.Second, op)
	}
	// how the operator's side ended, when it is known that it did
	operator := func() howEnded {
		select {
		case <-out:
			return operatorOut
		default:
		}
		select {
		case <-stop:
			return movedOn
		default:
		}
		select {
		case <-left:
			if onPurpose {
				return operatorLeft
			}
		default:
		}
		return operatorLost
	}

	var ac *ws.Conn
	if resumed {
		away.Store(true)
		sendAgain(c, "Reconnecting…")
		ac, err = open(true)
		away.Store(false)
	} else {
		tk.note("opening", "", false)
		sendStatus(c, "status", "Contacting the PC…")
		ac, err = open(false)
	}
	if err != nil && !resumed {
		switch {
		case !errors.Is(err, errGaveUp):
			tk.note("refused", err.Error(), false)
			sendStatus(c, "error", err.Error())
		case operator() == operatorOut:
			sendStatus(c, "error", signedOutMsg)
			tk.note("ended", signedOutMsg, false)
		default:
			tk.note("ended", "", false)
		}
		s.record(r, kind+"_refused", device, err.Error())
		s.sessionRefused(r, device, kind, err.Error())
		return
	}
	if err == nil {
		select {
		case <-out: // signed out while the PC was being contacted
			ac.Close(proto.CloseOver, "signed out")
			if !resumed {
				sendStatus(c, "error", signedOutMsg)
				return
			}
			err = errGaveUp
		default:
		}
	}
	started, recID := time.Now(), ""
	if resumed {
		started, recID = k.started, k.rec
		s.sessionGoesOn(recID)
		s.record(r, kind+"_resumed", device, "")
	} else {
		s.record(r, kind+"_start", device, fmt.Sprintf("viewOnly=%v", viewOnly)+unasked)
		recID = s.sessionStart(r, device, kind, viewOnly)
	}
	if k != nil {
		k.started, k.rec = started, recID
		keptScreens.Store(device, k)
	}

	// one stretch after the other, until it is over
	how, why := pcLost, ""
	breaks := 0
	var often tooOften
	if err != nil { // it did not go on
		if how = pcEnded; errors.Is(err, errGaveUp) {
			how = operator()
		} else {
			why = err.Error()
		}
	}
	for err == nil {
		tk.note("connected", "", false)
		if k != nil {
			b, _ := json.Marshal(map[string]string{"t": "keep", "k": k.name})
			_ = c.WriteMessage(ws.OpText, b)
		}
		sendStatus(c, "status", "connected")
		how, why = s.relay(c, ac, kind, viewOnly, in, left, out, stop, operator)
		if how == pcLost && k == nil {
			why = pcGoneMsg
		}
		if how != pcLost || k == nil {
			break
		}
		if often.add() {
			why = "The picture broke off again and again. " + why
			break
		}
		s.log.Printf("remote screen of %s broke off (%s), opening it again", device, why)
		breaks++
		away.Store(true)
		for drained := false; !drained; { // what was typed into the break
			select {
			case <-in:
			default:
				drained = true
			}
		}
		tk.note("reconnecting", "", false)
		sendAgain(c, "The PC\u2019s connection broke off. Reconnecting…")
		if ac, err = open(true); err != nil {
			if errors.Is(err, errGaveUp) {
				how = operator()
			} else {
				why = "The session ended because the PC\u2019s connection broke off: " + err.Error() + "."
			}
			break
		}
		away.Store(false)
	}

	if k != nil && how == movedOn {
		c.Drop()
		return // the new connection has the word from here on
	}
	note := breakNote(breaks)
	if how == operatorOut {
		note, why = "signed out", signedOutMsg
	}
	if k != nil && how == operatorLost {
		note = "the connection to the administrator was lost"
	}
	s.record(r, kind+"_end", device, time.Since(started).Round(time.Second).String())
	s.sessionEnd(recID, "ended", note)
	if k != nil && how == operatorLost {
		s.broke(k)
		return
	}
	if k != nil {
		keptScreens.CompareAndDelete(device, k)
	}
	tk.note("ended", why, false)
	// Tell the person why it ended when the PC's side did; otherwise the viewer only sees a bare "closed (1000)".
	if why != "" {
		sendStatus(c, "error", why)
	}
	c.Close(proto.CloseOver, "")
}

// relay passes messages between the operator and the PC until one side ends, and closes the PC's channel.
func (s *Server) relay(c, ac *ws.Conn, kind string, viewOnly bool, in <-chan []byte, left, out, stop <-chan struct{}, operator func() howEnded) (howEnded, string) {
	ac.SetIdleTimeout(2 * time.Minute)
	if kind == proto.KindScreen {
		ac.SetIdleTimeout(20 * time.Second) // it answers every one of these pings
		ac.KeepAlive(5 * time.Second)
		_ = ac.Ping()
	}
	// A burst of screen change (dragging windows around) makes one very large frame; the 1 MB default
	// dropped the whole session on those, so allow what the agent is allowed to send.
	ac.SetReadLimit(32 << 20)
	type end struct {
		how howEnded
		why string
	}
	done := make(chan end, 3)
	go func() { // a sign-out must end it at once, also while one side is blocked in a write
		select {
		case <-out:
			done <- end{operatorOut, ""}
		case <-stop:
			done <- end{movedOn, ""}
		case <-left:
			done <- end{operator(), ""}
		case <-ac.Done():
		}
	}()
	go func() { // agent -> browser
		for {
			op, d, err := ac.ReadMessage()
			if err != nil {
				var ce *ws.CloseError
				switch {
				case errors.As(err, &ce) && ce.Code == proto.CloseOver:
					done <- end{pcEnded, ce.Reason}
				case errors.As(err, &ce) && ce.Code == ws.CloseNormal: // agents before 2.1.8 do not say more
					done <- end{pcEnded, pcGoneMsg}
				case errors.As(err, &ce):
					done <- end{pcLost, ce.Reason}
				default:
					done <- end{pcLost, err.Error()}
				}
				return
			}
			if c.WriteMessage(op, d) != nil {
				select { // the operator's reader knows whether they left or were lost
				case <-left:
				case <-time.After(2 * time.Second):
				}
				done <- end{operator(), ""}
				return
			}
		}
	}()
	quit := make(chan struct{})
	defer close(quit)
	go func() { // browser -> agent
		for {
			var d []byte
			select {
			case d = <-in:
			case <-quit:
				return
			}
			if kind == proto.KindScreen && viewOnly && !viewOnlyAllowed(d) {
				continue
			}
			if ac.WriteMessage(ws.OpText, d) != nil {
				return // the reader above says why
			}
		}
	}()
	e := <-done
	// first, so nothing more reaches the PC however slow the operator's side is
	if e.how == operatorLeft || e.how == operatorOut {
		ac.Close(proto.CloseOver, "closed by the administrator")
	} else {
		ac.Close(ws.CloseNormal, "")
	}
	return e.how, e.why
}

// viewOnlyAllowed permits only display-tuning messages in view-only mode, and the search for a direct route ("rtc"): on that
// route the agent applies the same rule.
func viewOnlyAllowed(msg []byte) bool {
	var m struct {
		T string `json:"t"`
	}
	if json.Unmarshal(msg, &m) != nil {
		return false
	}
	return m.T == "q" || m.T == "refresh" || m.T == "mon" || m.T == "ack" || m.T == "rtc"
}

// ---- file transfer ----

func contentDisposition(name string) string {
	name = strings.NewReplacer("\\", "/").Replace(name)
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		name = "download"
	}
	return "attachment; filename*=UTF-8''" + url.PathEscape(name)
}

func readCtl(c *ws.Conn) (proto.Frame, []byte, int, error) {
	op, d, err := c.ReadMessage()
	if err != nil {
		return proto.Frame{}, nil, 0, err
	}
	var f proto.Frame
	if op == ws.OpText {
		_ = json.Unmarshal(d, &f)
	}
	return f, d, op, nil
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	id, path := r.PathValue("id"), r.URL.Query().Get("path")
	if path == "" {
		writeErr(w, 400, "path required")
		return
	}
	ac, err := s.hub.openChannel(id, proto.KindDownload, proto.OpenArgs{Path: path}, 30*time.Second)
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	defer ac.Close(ws.CloseNormal, "")
	detach, ok := s.sess.attach(sess, func() { ac.Close(ws.CloseNormal, "") })
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	defer detach()
	ac.SetIdleTimeout(2 * time.Minute)
	ac.SetReadLimit(8 << 20)
	f, _, _, err := readCtl(ac)
	if err != nil {
		writeErr(w, 502, "PC closed the connection")
		return
	}
	if f.T == "err" {
		writeErr(w, 404, f.Msg)
		return
	}
	if f.T != "meta" {
		writeErr(w, 502, "protocol error")
		return
	}
	var meta struct {
		Size int64  `json:"size"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(f.Data, &meta)
	s.record(r, "file_download", id, path)
	fileRec := s.sessionStart(r, id, "file", false)
	defer s.sessionEnd(fileRec, "ended", "download "+path)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", contentDisposition(meta.Name))
	w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	var sent int64
	for {
		op, d, err := ac.ReadMessage()
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if op == ws.OpBinary {
			n, werr := w.Write(d)
			sent += int64(n)
			if werr != nil {
				return
			}
			continue
		}
		var cf proto.Frame
		_ = json.Unmarshal(d, &cf)
		if cf.T == "end" && sent == meta.Size {
			return
		}
		panic(http.ErrAbortHandler) // error mid-stream or size mismatch
	}
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	id, q := r.PathValue("id"), r.URL.Query()
	path := q.Get("path")
	if path == "" {
		writeErr(w, 400, "path required")
		return
	}
	if r.ContentLength < 0 {
		writeErr(w, http.StatusLengthRequired, "Content-Length required")
		return
	}
	if r.ContentLength > 4<<30 {
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	ac, err := s.hub.openChannel(id, proto.KindUpload,
		proto.OpenArgs{Path: path, Size: r.ContentLength, Overwrite: q.Get("overwrite") == "1"}, 30*time.Second)
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	defer ac.Close(ws.CloseNormal, "")
	detach, ok := s.sess.attach(sess, func() { ac.Close(ws.CloseNormal, "") })
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	defer detach()
	ac.SetIdleTimeout(2 * time.Minute)
	f, _, _, err := readCtl(ac)
	if err != nil {
		writeErr(w, 502, "PC closed the connection")
		return
	}
	if f.T == "err" {
		writeErr(w, 400, f.Msg)
		return
	}
	fileRec := s.sessionStart(r, id, "file", false)
	defer s.sessionEnd(fileRec, "ended", "upload "+path)
	buf := make([]byte, 256<<10)
	var total int64
	for {
		n, rerr := r.Body.Read(buf)
		if n > 0 {
			if ac.WriteMessage(ws.OpBinary, buf[:n]) != nil {
				writeErr(w, 502, "PC closed the connection")
				return
			}
			total += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			writeErr(w, 400, "upload interrupted")
			return
		}
	}
	_ = ac.WriteText(`{"t":"end"}`)
	f, _, _, err = readCtl(ac)
	if err != nil || f.T != "done" {
		msg := "upload failed"
		if f.Msg != "" {
			msg = f.Msg
		}
		writeErr(w, 502, msg)
		return
	}
	s.record(r, "file_upload", id, fmt.Sprintf("%s (%d bytes)", path, total))
	writeJSON(w, 200, map[string]any{"ok": true, "size": total})
}

// ---- RDP tunnels ----

type tunnel struct {
	ID       string    `json:"id"`
	DeviceID string    `json:"deviceId"`
	Bind     string    `json:"bind"`
	Port     int       `json:"port"`
	Expires  time.Time `json:"expires"`

	ln    net.Listener
	busy  atomic.Bool
	timer *time.Timer
	owner string // the console user who opened it
	free  func() // detaches it from their sign-in
	cmu   sync.Mutex
	conn  net.Conn
}

type tunnelMgr struct {
	s  *Server
	mu sync.Mutex
	m  map[string]*tunnel
}

func newTunnelMgr(s *Server) *tunnelMgr { return &tunnelMgr{s: s, m: map[string]*tunnel{}} }

const (
	tunnelPortLo = 33890
	tunnelPortHi = 33899
)

func (m *tunnelMgr) open(sess *session, deviceID string, ttl time.Duration) (*tunnel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.m {
		if t.DeviceID == deviceID {
			return nil, errors.New("a tunnel for this device is already open")
		}
	}
	var ln net.Listener
	var port int
	for p := tunnelPortLo; p <= tunnelPortHi; p++ {
		l, err := net.Listen("tcp", net.JoinHostPort(m.s.cfg.RDPBind, strconv.Itoa(p)))
		if err == nil {
			ln, port = l, p
			break
		}
	}
	if ln == nil {
		return nil, errors.New("no free tunnel port")
	}
	t := &tunnel{ID: randHex(6), DeviceID: deviceID, Bind: m.s.cfg.RDPBind, Port: port, Expires: time.Now().Add(ttl), ln: ln, owner: sess.User}
	detach, ok := m.s.sess.attach(sess, func() { m.close(t.ID) })
	if !ok {
		_ = ln.Close()
		return nil, errors.New("not signed in")
	}
	t.free = detach
	t.timer = time.AfterFunc(ttl, func() { m.close(t.ID) })
	m.m[t.ID] = t
	go m.serve(t)
	return t, nil
}

func (m *tunnelMgr) close(id string) bool {
	m.mu.Lock()
	t := m.m[id]
	delete(m.m, id)
	m.mu.Unlock()
	if t == nil {
		return false
	}
	t.timer.Stop()
	t.free()
	_ = t.ln.Close()
	t.cmu.Lock()
	if t.conn != nil {
		_ = t.conn.Close()
	}
	t.cmu.Unlock()
	return true
}

type tunnelView struct {
	ID       string    `json:"id"`
	DeviceID string    `json:"deviceId"`
	Bind     string    `json:"bind"`
	Port     int       `json:"port"`
	Expires  time.Time `json:"expires"`
	Active   bool      `json:"active"`
}

func (m *tunnelMgr) list() []tunnelView {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []tunnelView{}
	for _, t := range m.m {
		out = append(out, tunnelView{t.ID, t.DeviceID, t.Bind, t.Port, t.Expires, t.busy.Load()})
	}
	return out
}

func (m *tunnelMgr) serve(t *tunnel) {
	for {
		c, err := t.ln.Accept()
		if err != nil {
			return
		}
		if !t.busy.CompareAndSwap(false, true) {
			c.Close()
			continue
		}
		t.cmu.Lock()
		t.conn = c
		t.cmu.Unlock()
		go func() {
			defer t.busy.Store(false)
			defer c.Close()
			ac, err := m.s.hub.openChannel(t.DeviceID, proto.KindTCP, proto.OpenArgs{}, 20*time.Second)
			if err != nil {
				m.s.audit.add(AuditEntry{User: t.owner, Action: "rdp_tunnel_failed", Device: t.DeviceID, Detail: err.Error()})
				return
			}
			defer ac.Close(ws.CloseNormal, "")
			ac.SetIdleTimeout(10 * time.Minute)
			m.s.audit.add(AuditEntry{User: t.owner, Action: "rdp_tunnel_connection", Device: t.DeviceID, Detail: c.RemoteAddr().String()})
			done := make(chan struct{}, 2)
			go func() {
				defer func() { done <- struct{}{} }()
				for {
					op, d, err := ac.ReadMessage()
					if err != nil {
						return
					}
					if op == ws.OpBinary {
						if _, err := c.Write(d); err != nil {
							return
						}
					}
				}
			}()
			go func() {
				defer func() { done <- struct{}{} }()
				buf := make([]byte, 32<<10)
				for {
					n, err := c.Read(buf)
					if n > 0 && ac.WriteMessage(ws.OpBinary, buf[:n]) != nil {
						return
					}
					if err != nil {
						return
					}
				}
			}()
			<-done
		}()
	}
}

func (s *Server) handleRDPOpen(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	id := r.PathValue("id")
	var req struct{ Minutes int }
	if !readJSON(w, r, &req) {
		return
	}
	if req.Minutes <= 0 || req.Minutes > 240 {
		req.Minutes = 30
	}
	if a := s.hub.online(id); a == nil || !a.approved.Load() {
		writeErr(w, 409, "device is offline or not approved")
		return
	}
	t, err := s.tunnels.open(sess, id, time.Duration(req.Minutes)*time.Minute)
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	s.record(r, "rdp_tunnel_open", id, fmt.Sprintf("%s:%d for %dm", t.Bind, t.Port, req.Minutes))
	rid := s.sessionStart(r, id, "rdp", false)
	s.sessionEnd(rid, "ended", fmt.Sprintf("tunnel %s:%d opened for %d minutes", t.Bind, t.Port, req.Minutes))
	writeJSON(w, 200, t)
}

func (s *Server) handleTunnels(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.tunnels.list())
}

func (s *Server) handleTunnelClose(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.tunnels.close(r.PathValue("id")) {
		writeErr(w, 404, "no such tunnel")
		return
	}
	s.record(r, "rdp_tunnel_close", "", r.PathValue("id"))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
