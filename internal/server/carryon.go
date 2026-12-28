package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

// A remote screen goes on after a break. There are two kinds of break:
//
// The PC's side breaks (its connection, a restart, another Windows session on the screen). The administrator's connection
// stays, is told {"t":"again"}, and this server opens the screen of the PC again as soon as it can.
//
// The administrator's side breaks. When the session started their browser or Helm Viewer was given a secret name for it
// ({"t":"keep","k":…}), and connects again with that. Whatever is left of the old connection is then ended.
//
// The PC gets a secret name too, and carries on without asking the person there when it hears that name again shortly after.
// When someone ends the session on purpose it is over, whoever knows a name.

// holdFor is how long the server waits for a PC that went away: long enough for a restart.
const holdFor = 5 * time.Minute

// keptScreen is a remote screen that is open, or may go on.
type keptScreen struct {
	name     string // what the administrator's side shows to go on
	pc       string // what the PC knows it by
	sess     *session
	device   string
	viewOnly bool
	tk       *viewerTicket
	rec      string // its line in the list of sessions
	started  time.Time

	mu    sync.Mutex
	stop  chan struct{} // closed to end the connection that carries it now
	done  chan struct{} // closed once that has ended
	until time.Time     // the connection broke; going on is possible until then
}

var keptScreens sync.Map // device ID -> *keptScreen

func (k *keptScreen) run() (stop, done chan struct{}) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.stop, k.done, k.until = make(chan struct{}), make(chan struct{}), time.Time{}
	return k.stop, k.done
}

// findScreen returns the session with this name, if it may still go on.
func findScreen(name string) (k *keptScreen) {
	if name == "" {
		return nil
	}
	keptScreens.Range(func(_, v any) bool {
		if subtle.ConstantTimeCompare([]byte(v.(*keptScreen).name), []byte(name)) == 1 {
			k = v.(*keptScreen)
		}
		return k == nil
	})
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.until.IsZero() && time.Now().After(k.until) {
		return nil
	}
	return k
}

// screenMayGoOn is true while a remote screen has broken off and its administrator may come back.
func screenMayGoOn() (yes bool) {
	keptScreens.Range(func(_, v any) bool {
		k := v.(*keptScreen)
		k.mu.Lock()
		yes = !k.until.IsZero() && time.Now().Before(k.until)
		k.mu.Unlock()
		return !yes
	})
	return
}

// broke notes that the administrator's connection is gone. If they do not come back in time the session is over.
func (s *Server) broke(k *keptScreen) {
	k.mu.Lock()
	k.until = time.Now().Add(proto.CarryOnFor)
	until := k.until
	k.mu.Unlock()
	k.tk.note("reconnecting", "", false)
	time.AfterFunc(proto.CarryOnFor, func() {
		k.mu.Lock()
		still := k.until.Equal(until)
		k.mu.Unlock()
		if still {
			keptScreens.CompareAndDelete(k.device, k)
			k.tk.note("ended", "The connection was lost.", false)
		}
	})
}

// carryOn is where the administrator's side comes back to with the name of its session. sess is nil when the name alone has to
// do, as it does for Helm Viewer.
func (s *Server) carryOn(w http.ResponseWriter, r *http.Request, name string, sess *session, viewer bool) {
	k := findScreen(name)
	why := ""
	switch {
	case !viewer && sess == nil:
		why = signedOutMsg
	case k == nil || !viewer && k.sess != sess:
		why = "The session could not go on. Open the remote screen again."
	case !s.sess.valid(k.sess):
		why = signedOutMsg
	}
	if why != "" { // said over the connection, because a browser does not show a page why a connection was refused
		c, err := ws.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		sendStatus(c, "error", why)
		c.Close(proto.CloseOver, "")
		return
	}
	k.mu.Lock()
	stop, done := k.stop, k.done
	k.stop = nil
	k.mu.Unlock()
	if stop != nil {
		close(stop) // the old connection may not have noticed yet that it is dead
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		writeErr(w, 409, "the old connection has not ended yet")
		return
	}
	s.serveChannel(w, withActor(r, k.sess.User), k.sess, proto.KindScreen, k.device, k.viewOnly, "", k.tk, k)
}

// openAgain opens the screen of a PC whose session broke, as soon as the PC is there.
func (s *Server) openAgain(k *keptScreen, op opener, ice []proto.ICE) (*ws.Conn, error) {
	asked := false
	ask := op.asking
	op.asking = func(mayskip bool) { asked = true; ask(mayskip) }
	op.quick = 20 * time.Second // a connection that looks alive may not be
	var last error
	refused := 0
	for end := time.Now().Add(holdFor); time.Now().Before(end); {
		ac, err := s.hub.openChannelWith(k.device, proto.KindScreen, proto.OpenArgs{ViewOnly: k.viewOnly, Keep: k.pc, ICE: ice}, 95*time.Second, op)
		switch {
		case err == nil:
			return ac, nil
		case asked || errors.Is(err, errGaveUp) || errors.Is(err, errPending) || errors.Is(err, errModule):
			return nil, err
		case errors.Is(err, errOffline):
			last = errors.New("the PC did not come back")
		default:
			if last = err; !errors.Is(err, errNoAnswer) {
				refused++
			}
			if refused >= 5 {
				return nil, err
			}
		}
		select {
		case <-op.gaveUp:
			return nil, errGaveUp
		case <-time.After(time.Duration(1+refused) * time.Second):
		}
	}
	return nil, last
}

func sendAgain(c *ws.Conn, msg string) {
	b, _ := json.Marshal(map[string]string{"t": "again", "msg": msg})
	_ = c.WriteMessage(ws.OpText, b)
}

// tooOften ends the going on when a session breaks again and again.
type tooOften []time.Time

func (t *tooOften) add() bool {
	now := time.Now()
	*t = append(*t, now)
	n := 0
	for _, x := range *t {
		if now.Sub(x) < 2*time.Minute {
			n++
		}
	}
	return n > 6
}

func breakNote(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "carried on after 1 break"
	}
	return fmt.Sprintf("carried on after %d breaks", n)
}
