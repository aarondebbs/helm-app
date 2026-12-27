package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

// "Why is it offline?" The server knows a little about a PC that left: whether its agent said goodbye, whether it was
// shut down from here, whether others on the same connection left too, and whether something is trying to sign in with a
// wrong identity. When the PC is back, its agent tells what it ran into meanwhile.

// AwayRec is what is known about how a PC left and about its last absence.
type AwayRec struct {
	Left     time.Time `json:"left"`
	How      string    `json:"how"`              // stopped | lost
	Power    string    `json:"power,omitempty"`  // the power action sent from here shortly before
	PowerAt  time.Time `json:"powerAt,omitzero"` // when
	Denied   time.Time `json:"denied,omitzero"`  // an agent tried to connect as this PC with a wrong secret
	DeniedIP string    `json:"deniedIp,omitempty"`
	From     time.Time `json:"from,omitzero"` // the last absence, as the agent reported it
	To       time.Time `json:"to,omitzero"`
	Reason   string    `json:"reason,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

// awayReasons are the causes an agent can report, in plain words.
var awayReasons = map[string]string{
	proto.AwayDNS:       "it could not look up the server's name (DNS)",
	proto.AwayNoNet:     "it had no internet",
	proto.AwayNoLink:    "it was not connected to any network",
	proto.AwayServer:    "it had internet but could not reach the Helm server",
	proto.AwayServerErr: "the way to the Helm server answered with an error",
	proto.AwayTLS:       "the secure connection to the Helm server failed",
	proto.AwayClock:     "its clock was wrong, so secure connections failed",
	proto.AwayIdentity:  "the server refused its identity",
	proto.AwayAsleep:    "it was asleep",
	proto.AwayRestart:   "it was switched off or restarting",
	proto.AwayLost:      "the connection was cut",
}

func (s *Server) editAway(id string, fn func(a *AwayRec)) {
	s.db.update(func(d *dbData) {
		if d.Away == nil {
			d.Away = map[string]*AwayRec{}
		}
		n := AwayRec{}
		if a := d.Away[id]; a != nil {
			n = *a
		}
		fn(&n)
		d.Away[id] = &n
	})
}

// noteLeft records how a connection ended. err is what the read loop got.
func (s *Server) noteLeft(id string, err error) {
	how := "lost"
	var ce *ws.CloseError
	if errors.As(err, &ce) && ce.Code == ws.CloseGoingAway {
		how = "stopped"
	}
	s.editAway(id, func(a *AwayRec) { a.Left, a.How = time.Now().UTC(), how })
}

// notePower remembers a shutdown, restart or sleep sent from the console.
func (s *Server) notePower(j Job) {
	if j.Name != "power" || j.Status != "ok" {
		return
	}
	var a proto.PowerArgs
	if json.Unmarshal(j.Args, &a) != nil {
		return
	}
	switch a.Action {
	case "shutdown", "restart", "sleep", "hibernate":
		at := time.Now().UTC().Add(time.Duration(a.Delay) * time.Second)
		s.editAway(j.DeviceID, func(x *AwayRec) { x.Power, x.PowerAt = a.Action, at })
	case "cancel":
		s.editAway(j.DeviceID, func(x *AwayRec) { x.Power, x.PowerAt = "", time.Time{} })
	}
}

// noteDenied records a refused sign-in for a PC that exists, at most every 10 minutes.
func (s *Server) noteDenied(id, ip string) {
	if _, ok := s.st.device(id); !ok {
		return
	}
	recent := false
	s.db.view(func(d *dbData) { a := d.Away[id]; recent = a != nil && time.Since(a.Denied) < 10*time.Minute })
	if !recent {
		s.editAway(id, func(a *AwayRec) { a.Denied, a.DeniedIP = time.Now().UTC(), ip })
	}
}

// storeAway takes an agent's own report about its last absence.
func (s *Server) storeAway(id string, raw json.RawMessage) {
	var r proto.AwayReport
	if json.Unmarshal(raw, &r) != nil || awayReasons[r.Reason] == "" {
		return
	}
	now := time.Now().UTC()
	from, to := time.Unix(r.From, 0).UTC(), time.Unix(r.To, 0).UTC()
	if from.After(to) || to.After(now.Add(5*time.Minute)) || now.Sub(from) > 366*24*time.Hour { // its clock is off: use what we know
		from, to = time.Time{}, now
		s.db.view(func(d *dbData) {
			if a := d.Away[id]; a != nil {
				from = a.Left
			}
		})
		if from.IsZero() {
			return
		}
	}
	if r.Reason == proto.AwayRestart && to.Sub(from) < 2*time.Minute {
		return // only the agent itself was restarted
	}
	if up, _ := s.upSince.Load().(time.Time); !up.IsZero() && now.Sub(up) < 10*time.Minute {
		switch r.Reason {
		case proto.AwayServer, proto.AwayServerErr, proto.AwayLost:
			return // this server was restarting; that says nothing about the PC
		}
	}
	s.editAway(id, func(a *AwayRec) {
		a.From, a.To, a.Reason, a.Detail = from, to, r.Reason, clip(cleanLine(r.Detail), 300)
	})
}

func cleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// awayView explains an absence to the owner.
type awayView struct {
	Now  string    `json:"now,omitempty"`  // offline: the most likely cause
	Tips []string  `json:"tips,omitempty"` // offline: what to do
	Last string    `json:"last,omitempty"` // the reason of the last absence
	From time.Time `json:"from,omitzero"`
	To   time.Time `json:"to,omitzero"`
	Note string    `json:"note,omitempty"` // technical detail
}

func (s *Server) whyAway(d Device, online map[string]*Agent) *awayView {
	var a AwayRec
	s.db.view(func(x *dbData) {
		if p := x.Away[d.ID]; p != nil {
			a = *p
		}
	})
	v := &awayView{}
	if a.Reason != "" {
		v.Last, v.From, v.To, v.Note = awayReasons[a.Reason], a.From, a.To, a.Detail
	}
	if online[d.ID] != nil || !d.Approved {
		if v.Last == "" {
			return nil
		}
		return v
	}
	left := d.LastSeen
	if a.Left.After(left) {
		left = a.Left
	}
	if left.Sub(a.Left) > 2*time.Minute { // it left while this server was restarting: the note is about an earlier time
		a.How = ""
	}
	same, near := 0, 0 // PCs behind the same address: still online, and gone at about the same moment
	if d.LastIP != "" {
		for _, o := range s.st.devices() {
			if o.ID == d.ID || !o.Approved || o.LastIP != d.LastIP {
				continue
			}
			if online[o.ID] != nil {
				same++
			} else if gap := o.LastSeen.Sub(left); gap < 3*time.Minute && gap > -3*time.Minute {
				near++
			}
		}
	}
	check := "On the PC, run \"helm-agent check\" in a terminal: it names what is wrong."
	switch {
	case a.Denied.After(left):
		v.Now = "The PC is reachable, but the server refuses its Helm identity (last try " + humanAgo(time.Since(a.Denied)) + " ago)."
		v.Tips = []string{"Install the Helm agent on it again with a new installer from Add PC, then remove this old entry."}
	case a.Power != "" && a.PowerAt.Before(left.Add(5*time.Minute)) && left.Sub(a.PowerAt) < 10*time.Minute:
		done := map[string]string{"shutdown": "shut down", "restart": "restarted", "sleep": "put to sleep", "hibernate": "put into hibernation"}[a.Power]
		v.Now = "It was " + done + " from Helm just before it left."
		if a.Power == "restart" {
			v.Tips = []string{"It should be back within a few minutes. If not, it may be waiting at a start-up screen, for example for a disk password."}
		} else {
			v.Tips = []string{"Switch it on, or use Wake if it is set up for that."}
		}
	case near > 0 && same == 0:
		v.Now = fmt.Sprintf("%s on the same connection left at the same moment, so the power or internet there is the likely cause.", plural(near, "other PC"))
		v.Tips = []string{"Check the router and the power at that place."}
	case a.How == "stopped":
		v.Now = "Its Helm agent stopped in an orderly way. That happens when the PC is shut down or the Helm service is stopped."
		v.Tips = []string{"Switch the PC on. If it is on, start the Helm service or restart the PC."}
	default:
		v.Now = "The connection ended without a goodbye. The PC lost its power or network, or went to sleep."
		if same > 0 {
			v.Now += fmt.Sprintf(" %s on the same connection still online, so the internet there works.", map[bool]string{true: "Another PC is", false: "Other PCs are"}[same == 1])
		}
		v.Tips = []string{"Check that it is switched on, awake and connected.", check}
	}
	return v
}
