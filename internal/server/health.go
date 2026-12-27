package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// Early warnings about failing hardware. Twice a day every PC reports what its disks and batteries say about
// themselves (see proto.Health); here it is decided what that means and which of it raises an alert.

const (
	healthEvery   = 12 * time.Hour
	healthRetry   = 3 * time.Hour // after a check that failed, for example on an agent that does not know it yet
	wearLimit     = 90            // percent of an SSD's rated life
	growthLimit   = 10            // more bad sectors within growthWindow: the disk is getting worse quickly
	growthWindow  = 30 * 24 * time.Hour
	unreadableBad = 50 // sectors that cannot be read any more
	batteryMargin = 3  // a battery alert closes this many percent above its limit, because the reading moves up and down
	batteryNever  = -1 // Settings.BatteryPct: no alert (0 means "not set yet")
)

// NVMe critical warning bits.
const (
	nvmeSpareLow   = 1 << 0
	nvmeUnreliable = 1 << 2
	nvmeReadOnly   = 1 << 3
)

// HealthRec is the newest report of a PC.
type HealthRec struct {
	At   time.Time             `json:"at"`
	Data proto.Health          `json:"data"`
	Bad  map[string][]BadCount `json:"bad,omitempty"` // disk id -> how its number of bad sectors changed
}

// BadCount is the number of bad sectors of a disk from a moment on.
type BadCount struct {
	At time.Time `json:"at"`
	N  uint64    `json:"n"`
}

func val[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// unreadable is the number of places a disk could not read. The two counters mostly count the same places.
func unreadable(d proto.DiskHealth) uint64 { return max(val(d.Pending), val(d.Uncorrect)) }

func badSectors(d proto.DiskHealth) uint64 { return val(d.Realloc) + unreadable(d) }

// growth is how many bad sectors were added within growthWindow. The first report counts as the starting point, because
// nobody knows how old the bad sectors are that it already has.
func growth(h []BadCount, now time.Time) uint64 {
	if len(h) < 2 {
		return 0
	}
	from := h[0].N
	for _, p := range h {
		if now.Sub(p.At) >= growthWindow {
			from = p.N
		}
	}
	if last := h[len(h)-1].N; last > from {
		return last - from
	}
	return 0
}

const (
	hwOK      = "ok"
	hwWarning = "warning"
	hwFailing = "critical"
	hwUnknown = "unknown" // the hardware does not report its condition
)

// judgeDisk says how a disk is doing, and why in plain words.
func judgeDisk(d proto.DiskHealth, grown uint64) (state string, why []string) {
	state = hwUnknown
	if d.Verdict == "ok" {
		state = hwOK
	}
	worse := func(s, text string) {
		if state != hwFailing {
			state = s
		}
		why = append(why, text)
	}
	if d.Verdict == "failing" {
		worse(hwFailing, "The disk itself reports that it is about to fail.")
	}
	if d.Critical&nvmeReadOnly != 0 {
		worse(hwFailing, "The disk has switched itself to read-only.")
	}
	if d.Critical&nvmeSpareLow != 0 {
		worse(hwFailing, "The disk has almost no reserve memory left.")
	}
	if d.Critical&nvmeUnreliable != 0 {
		worse(hwFailing, "The disk reports that it has become unreliable.")
	}
	if n := unreadable(d); n >= unreadableBad {
		worse(hwFailing, plural(int(min(n, 1<<31)), "read error")+" that could not be corrected.")
	} else if n > 0 {
		worse(hwWarning, plural(int(n), "read error")+" that could not be corrected.")
	}
	if n := val(d.Realloc); n > 0 {
		worse(hwWarning, plural(int(min(n, 1<<31)), "worn-out sector")+" replaced from the reserve.")
	}
	if grown >= growthLimit {
		worse(hwFailing, fmt.Sprintf("%d of them in the last 30 days: it is getting worse quickly.", grown))
	}
	if w := val(d.Wear); w >= wearLimit {
		worse(hwWarning, fmt.Sprintf("%d%% of the life it was built for is used up.", w))
	}
	if d.Verdict == "warning" && len(why) == 0 {
		worse(hwWarning, "The system reports a problem with this disk.")
	}
	return state, why
}

func judgeBattery(b proto.BatteryHealth, limit int) (state string, why []string) {
	state = hwUnknown
	if b.Capacity != nil {
		state = hwOK
		if *b.Capacity < limit {
			state = hwWarning
			why = append(why, fmt.Sprintf("It holds %d%% of what it held when new.", *b.Capacity))
		}
	}
	if b.Service {
		state = hwWarning
		why = append(why, "The system recommends having the battery serviced.")
	}
	return state, why
}

// ---- collecting ----

type healthTry struct {
	at      time.Time
	version string
}

var healthTries sync.Map // *Server + device id -> healthTry

type healthKey struct {
	s  *Server
	id string
}

func (s *Server) healthRec(id string) *HealthRec {
	var out *HealthRec
	s.db.view(func(d *dbData) {
		if r := d.Health[id]; r != nil {
			c := *r // the parts are replaced as a whole, never changed in place
			out = &c
		}
	})
	return out
}

// autoHealth asks the connected PCs for their hardware health when the last report is old.
func (s *Server) autoHealth() {
	online := s.hub.onlineIDs()
	now := time.Now()
	for _, d := range s.st.devices() {
		if !d.Approved || online[d.ID] == nil {
			continue
		}
		if r := s.healthRec(d.ID); r != nil && now.Sub(r.At) < healthEvery {
			continue
		}
		v := ""
		if d.Hello != nil {
			v = d.Hello.Version
		}
		k := healthKey{s, d.ID}
		if t, ok := healthTries.Load(k); ok && t.(healthTry).version == v && now.Sub(t.(healthTry).at) < healthRetry {
			continue
		}
		healthTries.Store(k, healthTry{now, v})
		_, _ = s.hub.dispatch(d.ID, "health.check", json.RawMessage(`{}`), "auto-health")
	}
}

// storeHealth keeps the newest report of each PC and how its number of bad sectors develops.
func (s *Server) storeHealth(j Job) {
	if j.Name != "health.check" && j.Name != "health.setup" {
		return
	}
	if j.Actor == "auto-health" {
		defer s.hub.forget(j.ID)
	}
	var h proto.Health
	if j.Status != "ok" || len(j.Data) > 256<<10 || json.Unmarshal(j.Data, &h) != nil {
		return
	}
	h = h.Sanitize()
	s.db.update(func(d *dbData) {
		rec := &HealthRec{At: j.Finished, Data: h, Bad: map[string][]BadCount{}}
		old := d.Health[j.DeviceID]
		for _, k := range h.Disks {
			var hist []BadCount
			if old != nil {
				hist = old.Bad[k.ID]
			}
			rec.Bad[k.ID] = addBadCount(hist, badSectors(k), j.Finished)
		}
		if d.Health == nil {
			d.Health = map[string]*HealthRec{}
		}
		d.Health[j.DeviceID] = rec
	})
}

const maxBadCounts = 60

func addBadCount(h []BadCount, n uint64, now time.Time) []BadCount {
	if len(h) > 0 && h[len(h)-1].N == n {
		return h
	}
	h = append(append([]BadCount(nil), h...), BadCount{now, n})
	if len(h) > maxBadCounts {
		h = h[len(h)-maxBadCounts:]
	}
	return h
}

// ---- alerts ----

func batteryLimit(set Settings) int {
	if set.BatteryPct == batteryNever {
		return 0
	}
	return set.BatteryPct
}

func diskName(d proto.DiskHealth) string {
	s := d.Model
	if s == "" {
		s = "Disk"
	}
	if d.Size > 0 {
		s += ", " + diskSize(d.Size)
	}
	if d.Serial != "" {
		s += ", serial number " + d.Serial
	}
	return s
}

// diskSize writes a size the way it is printed on the disk: in thousands.
func diskSize(n uint64) string {
	if n >= 999e9 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e12), ".0") + " TB"
	}
	return fmt.Sprintf("%.0f GB", float64(n)/1e9)
}

func (s *Server) healthConditions(set Settings, now time.Time) []cond {
	var out []cond
	open := map[string]bool{}
	s.db.view(func(x *dbData) {
		for _, a := range x.Alerts {
			if a.Rule == RuleBattery && a.Resolved.IsZero() {
				open[a.Key] = true
			}
		}
	})
	for _, d := range s.st.devices() {
		if !d.Approved {
			continue
		}
		rec := s.healthRec(d.ID)
		if rec == nil {
			continue
		}
		for _, k := range rec.Data.Disks {
			state, why := judgeDisk(k, growth(rec.Bad[k.ID], now))
			// The state is part of the key: a disk that goes from "early signs" to "failing" is news and is sent again.
			key := "diskhealth:" + d.ID + ":" + k.ID + ":" + state
			detail := diskName(k) + ". " + strings.Join(why, " ")
			switch state {
			case hwFailing:
				out = append(out, cond{RuleDiskHealth, key, d.ID, d.Name, "critical", "A disk in " + d.Name + " is failing",
					detail + " Copy the important files now and replace the disk."})
			case hwWarning:
				title := "A disk in " + d.Name + " shows early signs of failure"
				if badSectors(k) == 0 && val(k.Wear) >= wearLimit {
					title = "The SSD in " + d.Name + " is nearly worn out"
				}
				out = append(out, cond{RuleDiskHealth, key, d.ID, d.Name, "warning", title, detail + " Check that there is a backup and plan a new disk."})
			}
		}
		for _, b := range rec.Data.Batteries {
			key := "battery:" + d.ID + ":" + b.ID
			limit := batteryLimit(set)
			if limit > 0 && open[key] {
				limit += batteryMargin
			}
			if state, why := judgeBattery(b, limit); state == hwWarning {
				out = append(out, cond{RuleBattery, key, d.ID, d.Name, "warning", "The battery of " + d.Name + " is worn", strings.Join(why, " ") + " Plan a new battery."})
			}
		}
	}
	return out
}

// tellPerson shows a message about a failing disk on the PC itself, when the PC's plan says so.
func (s *Server) tellPerson(id string) {
	if b := s.personMessage(id); b != nil {
		_, _ = s.hub.dispatch(id, "msg", b, "auto-health")
	}
}

func (s *Server) personMessage(id string) json.RawMessage {
	d, ok := s.st.device(id)
	if !ok {
		return nil
	}
	pc := s.effective(d).Settings.PC
	if !pc.TellFailing {
		return nil
	}
	who := "the person who looks after this computer"
	if pc.SupportText != "" {
		who = pc.SupportText
	}
	b, _ := json.Marshal(map[string]string{"title": "A disk in this computer is failing",
		"text": "It may stop working soon. Please save your work, copy important files to another place and contact " + who + "."})
	return b
}

// ---- what the console shows ----

type diskView struct {
	proto.DiskHealth
	State string   `json:"state"`
	Why   []string `json:"why"`
}

type batteryView struct {
	proto.BatteryHealth
	State string   `json:"state"`
	Why   []string `json:"why"`
}

type healthView struct {
	At        time.Time     `json:"at"`
	Disks     []diskView    `json:"disks"`
	Batteries []batteryView `json:"batteries"`
	NeedsTool bool          `json:"needsTool"`
}

func (s *Server) healthView(id string) *healthView {
	rec := s.healthRec(id)
	if rec == nil {
		return nil
	}
	v := &healthView{At: rec.At, Disks: []diskView{}, Batteries: []batteryView{}, NeedsTool: rec.Data.NeedsTool}
	for _, d := range rec.Data.Disks {
		st, why := judgeDisk(d, growth(rec.Bad[d.ID], time.Now()))
		v.Disks = append(v.Disks, diskView{d, st, why})
	}
	limit := batteryLimit(s.db.settings())
	for _, b := range rec.Data.Batteries {
		st, why := judgeBattery(b, limit)
		v.Batteries = append(v.Batteries, batteryView{b, st, why})
	}
	return v
}

// healthCells are the columns of the hardware CSV: the worst disk, and the weakest battery in percent.
func (s *Server) healthCells(id string) (disk, battery string) {
	v := s.healthView(id)
	if v == nil {
		return "", ""
	}
	rank := map[string]int{hwUnknown: 1, hwOK: 2, hwWarning: 3, hwFailing: 4}
	names := []string{"", "not reported", "good", "early signs of failure", "failing"}
	worst := 0
	for _, d := range v.Disks {
		worst = max(worst, rank[d.State])
	}
	low := 101
	for _, b := range v.Batteries {
		if b.Capacity != nil {
			low = min(low, *b.Capacity)
		}
	}
	if low <= 100 {
		battery = itoa(low)
	}
	return names[worst], battery
}
