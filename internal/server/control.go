package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"helm/internal/proto"
)

// USB and app control. The plan says what happens to USB drives and which programs may not run; drives approved here and a
// timed unlock are the exceptions. The agent does the blocking and keeps the rules, so they also hold while it is offline.

// PlanControl is the USB and app control section of a plan.
type PlanControl struct {
	USB  string   `json:"usb"`  // allow | read | block
	Apps []string `json:"apps"` // programs that may not run, by name
}

// ApprovedDrive is a USB drive that works although the plan blocks drives.
type ApprovedDrive struct {
	ID     string    `json:"id"` // proto.DriveID
	Name   string    `json:"name"`
	Device string    `json:"device,omitempty"` // only on this PC; empty: on every PC
	At     time.Time `json:"at"`
}

const (
	maxBlockedApps    = 100
	maxApprovedDrives = 500
)

func (c *PlanControl) clean() string {
	switch c.USB {
	case "":
		c.USB = proto.USBAllow
	case proto.USBAllow, proto.USBRead, proto.USBBlock:
	default:
		return "USB drives can be allowed, read only or blocked"
	}
	seen := map[string]bool{}
	apps := []string{}
	for _, a := range c.Apps {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if len([]rune(a)) > 80 || a != printable(a) || strings.ContainsAny(a, `/\*?"<>|:`) || proto.AppKey(a) == "" {
			return "enter the program's name only, such as steam.exe or Steam, without a folder"
		}
		if proto.NeverBlock(a) {
			return a + " cannot be blocked, because the PC or Helm needs it"
		}
		if k := proto.AppKey(a); !seen[k] {
			seen[k] = true
			apps = append(apps, a)
		}
	}
	if len(apps) > maxBlockedApps {
		return "a plan can block 100 programs at most"
	}
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i]) < strings.ToLower(apps[j]) })
	c.Apps = apps
	return ""
}

func (s *Server) approvedDrives(device string) []ApprovedDrive {
	out := []ApprovedDrive{}
	s.db.view(func(d *dbData) {
		for _, x := range d.Drives {
			if x.Device == "" || x.Device == device {
				out = append(out, x)
			}
		}
	})
	return out
}

func (s *Server) usbUnlock(device string) time.Time {
	var t time.Time
	s.db.view(func(d *dbData) { t = d.USBUnlock[device] })
	if !t.After(time.Now()) {
		return time.Time{}
	}
	return t
}

// controlFrame is always sent, also when nothing is blocked: that is what lifts earlier rules.
func (s *Server) controlFrame(d Device) proto.Frame {
	pol := proto.ControlPolicy{USB: proto.USBAllow}
	if d.Approved {
		e := s.effective(d)
		if c := e.Settings.Control; c.USB != "" {
			pol.USB = c.USB
		}
		pol.Apps = append([]string{}, e.Settings.Control.Apps...)
		pol.Contact = e.Settings.PC.SupportText
		if pol.USB != proto.USBAllow {
			for _, x := range s.approvedDrives(d.ID) {
				pol.Drives = append(pol.Drives, x.ID)
			}
			if t := s.usbUnlock(d.ID); !t.IsZero() {
				pol.Unlock = t.Unix()
			}
		}
	}
	b, _ := json.Marshal(pol)
	return proto.Frame{T: proto.TControl, Data: b}
}

// sendControl brings one PC up to date, or every connected PC when id is empty.
func (s *Server) sendControl(id string) {
	for _, d := range s.st.devices() {
		if id != "" && d.ID != id {
			continue
		}
		if a := s.hub.online(d.ID); a != nil {
			_ = a.send(s.controlFrame(d))
		}
	}
}

func (s *Server) handleControlGet(w http.ResponseWriter, r *http.Request, sess *session) {
	d, ok := s.st.device(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "no such device")
		return
	}
	c := s.effective(d).Settings.Control
	if c.USB == "" {
		c.USB = proto.USBAllow
	}
	if c.Apps == nil {
		c.Apps = []string{}
	}
	out := map[string]any{"control": c, "drives": s.approvedDrives(d.ID), "supported": d.Hello != nil && d.Hello.Control}
	if t := s.usbUnlock(d.ID); !t.IsZero() {
		out["unlockUntil"] = t
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleUSBUnlock(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Hours int `json:"hours"` // 0 blocks again
	}
	if !readJSON(w, r, &req) {
		return
	}
	if _, ok := s.st.device(id); !ok {
		writeErr(w, 404, "no such device")
		return
	}
	if req.Hours < 0 || req.Hours > 24 {
		writeErr(w, 400, "unlock for 1 to 24 hours")
		return
	}
	now := time.Now().UTC()
	s.db.update(func(d *dbData) {
		if d.USBUnlock == nil {
			d.USBUnlock = map[string]time.Time{}
		}
		for k, t := range d.USBUnlock {
			if !t.After(now) {
				delete(d.USBUnlock, k)
			}
		}
		delete(d.USBUnlock, id)
		if req.Hours > 0 {
			d.USBUnlock[id] = now.Add(time.Duration(req.Hours) * time.Hour)
		}
	})
	s.sendControl(id)
	if req.Hours > 0 {
		s.record(r, "usb_unlock", id, now.Add(time.Duration(req.Hours)*time.Hour).Format(time.RFC3339))
	} else {
		s.record(r, "usb_lock", id, "")
	}
	s.handleControlGet(w, r, sess)
}

func (s *Server) handleDriveApprove(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Everyone bool   `json:"everywhere"` // on every PC, not only this one
	}
	if !readJSON(w, r, &req) {
		return
	}
	if _, ok := s.st.device(id); !ok {
		writeErr(w, 404, "no such device")
		return
	}
	if !proto.ValidDriveID(req.ID) {
		writeErr(w, 400, "that is not a USB drive Helm knows")
		return
	}
	x := ApprovedDrive{ID: req.ID, Name: clip(strings.TrimSpace(printable(req.Name)), 80), Device: id, At: time.Now().UTC()}
	if x.Name == "" {
		x.Name = "USB drive"
	}
	if req.Everyone {
		x.Device = ""
	}
	full := false
	s.db.update(func(d *dbData) {
		keep := d.Drives[:0:0]
		for _, y := range d.Drives {
			if y.ID == x.ID && (y.Device == x.Device || x.Device == "") {
				continue // approved again, or for every PC now
			}
			keep = append(keep, y)
		}
		if full = len(keep) >= maxApprovedDrives; full {
			return
		}
		d.Drives = append(keep, x)
	})
	if full {
		writeErr(w, 409, "500 drives are approved already: remove some first")
		return
	}
	if req.Everyone {
		s.sendControl("")
	} else {
		s.sendControl(id)
	}
	s.record(r, "usb_drive_approved", id, x.Name+" ("+x.ID+")"+map[bool]string{true: " on every PC"}[req.Everyone])
	s.handleControlGet(w, r, sess)
}

func (s *Server) handleDriveRevoke(w http.ResponseWriter, r *http.Request, sess *session) {
	id, drive := r.PathValue("id"), r.URL.Query().Get("drive")
	var gone *ApprovedDrive
	all := false
	s.db.update(func(d *dbData) {
		keep := d.Drives[:0:0]
		for _, y := range d.Drives {
			if y.ID == drive && (y.Device == id || y.Device == "") {
				all = all || y.Device == ""
				cp := y
				gone = &cp
				continue
			}
			keep = append(keep, y)
		}
		d.Drives = keep
	})
	if gone == nil {
		writeErr(w, 404, "that drive is not approved")
		return
	}
	if all {
		s.sendControl("")
	} else {
		s.sendControl(id)
	}
	s.record(r, "usb_drive_removed", id, gone.Name+" ("+gone.ID+")")
	s.handleControlGet(w, r, sess)
}

// forgetControl drops what is kept for a PC that was removed.
func forgetControl(d *dbData, id string) {
	delete(d.USBUnlock, id)
	keep := d.Drives[:0:0]
	for _, y := range d.Drives {
		if y.Device != id {
			keep = append(keep, y)
		}
	}
	d.Drives = keep
}
