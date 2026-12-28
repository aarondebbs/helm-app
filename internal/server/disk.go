package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"helm/internal/proto"
)

// Disk encryption: the state of every PC's system drive, turning it on, and handing out recovery keys. The keys are in
// the vault (diskvault.go); what is here is only the state, which each PC reports again at any time.

// DiskRec is what a PC last said about its system drive.
type DiskRec struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	State   string    `json:"state"`
	Volume  string    `json:"volume,omitempty"`
	Percent int       `json:"percent,omitempty"`
	CanTurn bool      `json:"canTurn,omitempty"`
	Why     string    `json:"why,omitempty"`
	Failed  bool      `json:"failed,omitempty"`
}

const (
	diskEvery   = 24 * time.Hour   // how often a PC is asked when nothing is going on
	diskBusy    = 5 * time.Minute  // and while encryption is starting or running
	diskRetry   = 24 * time.Hour   // a step that failed is tried again after this
	rotateAfter = 24 * time.Hour   // a key that was looked at is replaced after this, or when the PC has connected again
	checkWait   = 20 * time.Second // for a typed key
)

func (s *Server) diskRec(id string) (DiskRec, bool) {
	var r DiskRec
	var ok bool
	s.db.view(func(d *dbData) {
		if x := d.Disk[id]; x != nil {
			r, ok = *x, true
		}
	})
	return r, ok
}

func (r DiskRec) moving() bool {
	switch r.State {
	case proto.DiskEncrypting, proto.DiskDecrypting, proto.DiskRestart, proto.DiskWaiting:
		return true
	}
	return false
}

func diskDue(r DiskRec, known bool, now time.Time) bool {
	if !known {
		return true
	}
	if r.moving() {
		return now.Sub(r.At) >= diskBusy
	}
	return now.Sub(r.At) >= diskEvery
}

func askDisk(a *Agent) error {
	return a.send(proto.Frame{T: proto.TDisk, Name: proto.DiskAsk})
}

// diskConnected asks a PC that has just come online, when its last answer may be out of date.
func (s *Server) diskConnected(a *Agent) {
	r, ok := s.diskRec(a.ID)
	if a.approved.Load() && (r.moving() || diskDue(r, ok, time.Now())) {
		_ = askDisk(a)
	}
}

// diskFrame handles what an approved PC sends about its disk.
func (s *Server) diskFrame(a *Agent, f proto.Frame) {
	switch f.Name {
	case proto.DiskChecked:
		if ch, ok := s.diskChecks.Load(a.ID + "|" + f.ID); ok {
			select {
			case ch.(chan string) <- f.Msg:
			default:
			}
		}
	case proto.DiskReportT:
		err := s.storeDisk(a.ID, f.Data)
		if err != nil {
			s.log.Printf("recovery keys of %s: %v", a.ID, err)
		}
		if f.ID != "" {
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			_ = a.send(proto.Frame{T: proto.TDisk, Name: proto.DiskStored, ID: f.ID, Err: msg})
		}
	}
}

// storeDisk keeps a report. An error means that not every key in it is safely stored, and the PC must not go on.
func (s *Server) storeDisk(id string, raw json.RawMessage) error {
	var r proto.DiskReport
	if json.Unmarshal(raw, &r) != nil {
		return errors.New("the server could not read the report")
	}
	d, ok := s.st.device(id)
	if !ok {
		return errors.New("no such device")
	}
	if len(r.Keys) > 10 {
		return errors.New("too many recovery keys")
	}
	switch r.Kind {
	case proto.DiskBitLocker, proto.DiskFileVault, proto.DiskLUKS, "":
	default:
		return errors.New("unknown kind of encryption")
	}
	keys := make([]proto.DiskKey, 0, len(r.Keys))
	for _, k := range r.Keys {
		c, ok := proto.CleanDiskKey(r.Kind, k)
		if !ok {
			return errors.New("the PC sent something that is not a recovery key")
		}
		keys = append(keys, c)
	}
	if len(keys) > 0 || r.All {
		n, err := s.vault.store(id, d.Name, r.Kind, keys, r.All, false, false)
		if err != nil {
			return errors.New("the server could not save the recovery key: " + err.Error())
		}
		if n > 0 {
			s.audit.add(AuditEntry{IP: "server", Action: "disk_key_stored", Device: id})
		}
	}
	rec := &DiskRec{At: time.Now().UTC(), Kind: r.Kind, State: clip(r.State, 20), Volume: clip(r.Volume, 20), Percent: min(max(r.Percent, 0), 100),
		CanTurn: r.CanTurn, Why: clip(r.Why, 500), Failed: r.Failed}
	s.db.update(func(x *dbData) {
		if x.Disk == nil {
			x.Disk = map[string]*DiskRec{}
		}
		x.Disk[id] = rec
	})
	return nil
}

// isServerPC reports whether a machine is a server. A server that stops at the recovery screen takes everyone who uses
// it along, so a plan never encrypts one; the button on its page still can.
func isServerPC(d Device) bool {
	return d.Hello != nil && (d.Hello.Chassis == "server" || strings.Contains(strings.ToLower(d.Hello.Edition+" "+d.Hello.OSVersion), "server"))
}

// tryOnce reports whether an automatic step may run now, and notes that it did.
func (s *Server) tryOnce(key string, every time.Duration) bool {
	ok := false
	s.db.change(func(x *dbData) bool {
		if time.Since(x.AutoTry[key]) < every {
			return false
		}
		if x.AutoTry == nil {
			x.AutoTry = map[string]time.Time{}
		}
		x.AutoTry[key], ok = time.Now(), true
		return true
	})
	return ok
}

// viewedKeys are the keys in use that someone looked at and that should now be replaced. It waits until the PC has
// connected again after that, because the person may still be typing the key at the PC, or until a day has passed.
func viewedKeys(keys []StoredKey, since, now time.Time) []string {
	var ids []string
	for _, k := range keys {
		if k.Kind == proto.DiskBitLocker && k.Gone.IsZero() && !k.Viewed.IsZero() && (since.After(k.Viewed) || now.Sub(k.Viewed) >= rotateAfter) {
			ids = append(ids, k.ID)
		}
	}
	return ids
}

// autoDisk asks for news, encrypts PCs whose plan says so and replaces keys that were looked at.
func (s *Server) autoDisk() {
	now := time.Now()
	online := s.hub.onlineIDs()
	for _, d := range s.st.devices() {
		a := online[d.ID]
		if a == nil || !d.Approved || !a.approved.Load() {
			continue
		}
		r, known := s.diskRec(d.ID)
		if diskDue(r, known, now) {
			_ = askDisk(a)
			continue // its answer is there the next time round
		}
		if !d.has("rmm") {
			continue
		}
		if r.State == proto.DiskOff && r.CanTurn && !r.Failed && !isServerPC(d) && s.effective(d).Settings.PC.Encrypt {
			if s.tryOnce(d.ID+"|disk-encrypt", diskRetry) {
				go s.diskStep(d, "disk.encrypt", nil, "auto_encrypt", "plan")
			}
		}
		_, keys := s.vault.list(d.ID)
		if ids := viewedKeys(keys, a.Since, now); len(ids) > 0 && r.State == proto.DiskOn && s.tryOnce(d.ID+"|disk-rotate", diskRetry) {
			go s.diskStep(d, "disk.rotate", map[string]any{"ids": ids}, "disk_key_replaced", "after a viewing")
		}
	}
}

func (s *Server) diskStep(d Device, cmd string, args any, action, note string) {
	b, _ := json.Marshal(args)
	if args == nil {
		b = nil
	}
	if _, err := s.callCmd(d.ID, cmd, b, "disk encryption"); err != nil {
		note = "failed: " + err.Error()
	}
	s.audit.add(AuditEntry{IP: "server", Action: action, Device: d.ID, Detail: note})
}

// ---- API ----

type diskView struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	OS       string      `json:"os"`
	Online   bool        `json:"online"`
	Removed  bool        `json:"removed,omitempty"` // no longer in Helm, but its keys are still here
	Known    bool        `json:"known"`
	Server   bool        `json:"server"`
	Allowed  bool        `json:"allowed"` // the PC's modules include what turning encryption on needs
	ByPlan   bool        `json:"byPlan"`
	Disk     DiskRec     `json:"disk"`
	Keys     []StoredKey `json:"keys"`
	KeyReady bool        `json:"keyReady"` // a key that opens the disk now is stored
}

func (s *Server) diskView(d Device, online bool) diskView {
	v := diskView{ID: d.ID, Name: d.Name, OS: deviceOS(d), Online: online, Server: isServerPC(d), Allowed: d.has("rmm")}
	v.Disk, v.Known = s.diskRec(d.ID)
	v.ByPlan = s.effective(d).Settings.PC.Encrypt
	_, v.Keys = s.vault.list(d.ID)
	v.fill()
	return v
}

func (v *diskView) fill() {
	if v.Keys == nil {
		v.Keys = []StoredKey{}
	}
	for _, k := range v.Keys {
		v.KeyReady = v.KeyReady || k.Gone.IsZero()
	}
}

func (s *Server) handleDisk(w http.ResponseWriter, r *http.Request, sess *session) {
	d, ok := s.st.device(r.PathValue("id"))
	if !ok || !d.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	writeJSON(w, 200, s.diskView(d, s.hub.online(d.ID) != nil))
}

// handleDisks lists every PC, and the PCs that were removed from Helm but whose keys are kept: such a PC may well still
// be in use somewhere, and its key is nowhere else.
func (s *Server) handleDisks(w http.ResponseWriter, r *http.Request, sess *session) {
	online := s.hub.onlineIDs()
	out := []diskView{}
	here := map[string]bool{}
	for _, d := range s.st.devices() {
		here[d.ID] = true
		if d.Approved {
			out = append(out, s.diskView(d, online[d.ID] != nil))
		}
	}
	for _, id := range s.vault.devices() {
		if here[id] {
			continue
		}
		v := diskView{ID: id, Removed: true}
		v.Name, v.Keys = s.vault.list(id)
		v.fill()
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Removed != out[j].Removed {
			return !out[i].Removed
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	writeJSON(w, 200, out)
}

// handleDiskCheck asks the PC for its state now.
func (s *Server) handleDiskCheck(w http.ResponseWriter, r *http.Request, sess *session) {
	a := s.hub.online(r.PathValue("id"))
	if a == nil || !a.approved.Load() {
		writeErr(w, 409, errOffline.Error())
		return
	}
	if err := askDisk(a); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleDiskKey hands out one key. It asks for a code from the last five minutes, not just for a signed-in console.
func (s *Server) handleDiskKey(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Ref string `json:"ref"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !s.sess.stepUpFresh(sess) {
		writeErr(w, http.StatusPreconditionRequired, "stepup_required")
		return
	}
	k, plain, err := s.vault.open(id, req.Ref, sess.User)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	s.record(r, "disk_key_viewed", id, k.ID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": k.ID, "kind": k.Kind, "key": plain})
}

// handleDiskAdopt stores the recovery key of a Mac whose FileVault was already on: macOS never shows that key again, so
// the owner has to type it. The Mac is asked whether it is right.
func (s *Server) handleDiskAdopt(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	if !s.needStepUp(w, sess) {
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	d, ok := s.st.device(id)
	if !ok || !d.Approved || deviceOS(d) != "darwin" {
		writeErr(w, 404, "no such Mac")
		return
	}
	k, ok := proto.CleanDiskKey(proto.DiskFileVault, proto.DiskKey{Key: req.Key})
	if !ok {
		writeErr(w, 400, "a FileVault recovery key has six groups of four letters and digits, such as ABCD-1234-EFGH-5678-IJKL-9012")
		return
	}
	a := s.hub.online(id)
	if a == nil {
		writeErr(w, 409, "the Mac has to be online, so that it can check the key")
		return
	}
	res := s.checkOnMac(a, k.Key)
	if res == "false" {
		writeErr(w, 400, "the Mac says that this is not its recovery key")
		return
	}
	if _, err := s.vault.store(id, d.Name, proto.DiskFileVault, []proto.DiskKey{k}, res == "true", true, res == "true"); err != nil {
		writeErr(w, 500, "the key could not be saved: "+err.Error())
		return
	}
	s.record(r, "disk_key_typed", id, "")
	writeJSON(w, 200, map[string]any{"ok": true, "checked": res == "true"})
}

func (s *Server) checkOnMac(a *Agent, key string) string {
	id := randHex(8)
	ch := make(chan string, 1)
	s.diskChecks.Store(a.ID+"|"+id, ch)
	defer s.diskChecks.Delete(a.ID + "|" + id)
	if a.send(proto.Frame{T: proto.TDisk, Name: proto.DiskCheck, ID: id, Msg: key}) != nil {
		return "unknown"
	}
	select {
	case v := <-ch:
		return v
	case <-time.After(checkWait):
		return "unknown"
	}
}

// handleDiskForget deletes the keys of a PC that is no longer in Helm.
func (s *Server) handleDiskForget(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	if !s.needStepUp(w, sess) {
		return
	}
	if _, ok := s.st.device(id); ok {
		writeErr(w, 409, "this PC is still in Helm. Its keys are kept as long as it is")
		return
	}
	name, _ := s.vault.list(id)
	if err := s.vault.forget(id); err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	s.record(r, "disk_keys_deleted", id, name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
